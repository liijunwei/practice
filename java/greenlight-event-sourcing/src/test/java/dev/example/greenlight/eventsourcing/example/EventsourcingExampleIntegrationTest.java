package dev.example.greenlight.eventsourcing.example;

import dev.example.greenlight.eventsourcing.EventStore;
import dev.example.greenlight.eventsourcing.EventEnvelope;
import dev.example.greenlight.eventsourcing.EventVersionConflictException;
import dev.example.greenlight.eventsourcing.example.account.Account;
import dev.example.greenlight.eventsourcing.example.account.AccountCreated;
import dev.example.greenlight.eventsourcing.example.account.AccountRepository;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHold;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHoldRepository;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHoldStatus;
import dev.example.greenlight.support.PostgresImages;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.testcontainers.service.connection.ServiceConnection;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.http.MediaType;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.MvcResult;
import org.testcontainers.containers.PostgreSQLContainer;
import org.testcontainers.junit.jupiter.Container;
import org.testcontainers.junit.jupiter.Testcontainers;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.List;
import java.util.UUID;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.header;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

@SpringBootTest(properties = {
        "greenlight.limiter.enabled=false",
        "greenlight.mail.enabled=false"
})
@AutoConfigureMockMvc
@Testcontainers(disabledWithoutDocker = true)
class EventsourcingExampleIntegrationTest {

    @Container
    @ServiceConnection
    static final PostgreSQLContainer<?> POSTGRES = new PostgreSQLContainer<>(PostgresImages.get());

    @Autowired
    EventsourcingExampleService service;
    @Autowired
    AccountRepository accountRepository;
    @Autowired
    DebitHoldRepository debitHoldRepository;
    @Autowired
    EventStore eventStore;
    @Autowired
    JdbcTemplate jdbc;
    @Autowired
    MockMvc mockMvc;
    @Autowired
    ObjectMapper objectMapper;

    @Test
    void accountIsStoredAsEventsAndProjected() {
        Account account = service.openAccount(new BigDecimal("100"));

        assertEquals(1, account.version());
        assertEquals(0, new BigDecimal("100").compareTo(account.balance()));
        assertTrue(account.pendingChanges().isEmpty());
        assertEquals(1, eventCount(account.aggregateId()));
        assertEquals(1L, rowCount("accounts", account.aggregateId()));

        String payload = jdbc.queryForObject(
                "SELECT payload::text FROM events WHERE aggregate_id = ? AND version = 1",
                String.class,
                account.aggregateId());
        assertTrue(payload.contains("\"initial_balance\""));

        Account replayed = accountRepository.loadFromEventStore(account.aggregateId());
        assertEquals(account.version(), replayed.version());
        assertEquals(0, account.balance().compareTo(replayed.balance()));

        Account projected = accountRepository.load(account.aggregateId());
        assertEquals(0, replayed.available().compareTo(projected.available()));
    }

    @Test
    void debitHoldSpansTwoAggregatesInOneTransaction() {
        Account account = service.openAccount(new BigDecimal("100"));

        DebitHold hold = service.createDebitHold(account.aggregateId(), new BigDecimal("30"));

        assertEquals(DebitHoldStatus.CREATED, hold.status());
        assertEquals(0, new BigDecimal("30").compareTo(hold.amount()));
        assertEquals(2, eventCount(account.aggregateId()));
        assertEquals(1, eventCount(hold.aggregateId()));

        Account loaded = accountRepository.load(account.aggregateId());
        assertEquals(2, loaded.version());
        assertEquals(0, new BigDecimal("100").compareTo(loaded.balance()));
        assertEquals(0, new BigDecimal("70").compareTo(loaded.available()));
        assertEquals(0, new BigDecimal("30").compareTo(loaded.pending()));

        UUID parentId = jdbc.queryForObject(
                "SELECT parent_id FROM events WHERE aggregate_id = ? AND version = 1",
                UUID.class,
                hold.aggregateId());
        assertEquals(account.aggregateId(), parentId);

        DebitHold replayed = debitHoldRepository.loadFromEventStore(hold.aggregateId());
        assertEquals(DebitHoldStatus.CREATED, replayed.status());
        assertEquals(0, new BigDecimal("30").compareTo(replayed.amount()));

        Account replayedAccount = accountRepository.loadFromEventStore(account.aggregateId());
        assertEquals(0, loaded.available().compareTo(replayedAccount.available()));
        assertEquals(0, loaded.pending().compareTo(replayedAccount.pending()));
    }

    @Test
    void rejectedDebitHoldLeavesNoPartialWrites() {
        Account account = service.openAccount(new BigDecimal("50"));
        long holdEventsBefore = eventCountByAggregateType(DebitHold.TYPE);
        long accountEventsBefore = eventCount(account.aggregateId());

        assertThrows(NotEnoughBalanceException.class,
                () -> service.createDebitHold(account.aggregateId(), new BigDecimal("60")));

        assertEquals(holdEventsBefore, eventCountByAggregateType(DebitHold.TYPE));
        assertEquals(accountEventsBefore, eventCount(account.aggregateId()));
        Account loaded = accountRepository.load(account.aggregateId());
        assertEquals(0, new BigDecimal("50").compareTo(loaded.available()));
        assertEquals(1, loaded.version());
    }

    @Test
    void staleAggregateCannotAppendEvents() {
        Account account = service.openAccount(new BigDecimal("100"));
        Account first = accountRepository.load(account.aggregateId());
        Account second = accountRepository.load(account.aggregateId());

        first.moveAvailableToPending(new BigDecimal("10"));
        accountRepository.save(first);

        second.moveAvailableToPending(new BigDecimal("20"));
        assertThrows(EventVersionConflictException.class, () -> accountRepository.save(second));

        assertTrue(second.hasUncommittedChanges());
        Account loaded = accountRepository.load(account.aggregateId());
        assertEquals(2, loaded.version());
        assertEquals(0, new BigDecimal("90").compareTo(loaded.available()));
        assertEquals(0, new BigDecimal("10").compareTo(loaded.pending()));
        assertEquals(2, eventCount(account.aggregateId()));
    }

    @Test
    void unknownAggregateIsNotFound() {
        assertThrows(dev.example.greenlight.eventsourcing.AggregateNotFoundException.class,
                () -> accountRepository.load(UUID.randomUUID()));
    }

    @Test
    void httpApiCreatesAccountAndDebitHold() throws Exception {
        MvcResult created = mockMvc.perform(post("/api/account")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"initial_balance\":\"100\"}"))
                .andExpect(status().isCreated())
                .andExpect(header().exists("Location"))
                .andExpect(jsonPath("$.balance").value(100))
                .andExpect(jsonPath("$.available").value(100))
                .andReturn();
        JsonNode body = objectMapper.readTree(created.getResponse().getContentAsString());
        String accountId = body.get("id").asText();

        mockMvc.perform(post("/api/debit-hold")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"account_id\":\"" + accountId + "\",\"amount\":\"30.5\"}"))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.account_id").value(accountId))
                .andExpect(jsonPath("$.amount").value(30.5))
                .andExpect(jsonPath("$.status").value("created"));

        mockMvc.perform(get("/api/account").param("id", accountId))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.balance").value(100))
                .andExpect(jsonPath("$.available").value(69.5))
                .andExpect(jsonPath("$.pending").value(30.5));

        mockMvc.perform(post("/api/debit-hold")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"account_id\":\"" + accountId + "\",\"amount\":\"500\"}"))
                .andExpect(status().isBadRequest())
                .andExpect(jsonPath("$.error").value("not enough balance"));
    }

    @Test
    void eventsCanBeLoadedIncrementallyByVersion() {
        Account account = service.openAccount(new BigDecimal("10"));
        service.createDebitHold(account.aggregateId(), new BigDecimal("4"));

        assertEquals(1, eventStore.load(account.aggregateId(), 2).size());
        assertEquals(2, eventStore.load(account.aggregateId(), 1).size());
        assertTrue(eventStore.load(account.aggregateId(), 3).isEmpty());
    }

    @Test
    void jdbcStoreRejectsVersionGaps() {
        UUID aggregateId = UUID.randomUUID();
        EventEnvelope gap = new EventEnvelope(
                Account.TYPE,
                aggregateId,
                2,
                null,
                AccountCreated.EVENT_TYPE,
                new AccountCreated(BigDecimal.TEN),
                Instant.now());

        assertThrows(EventVersionConflictException.class,
                () -> eventStore.append(Account.TYPE, List.of(gap)));
        assertTrue(eventStore.load(aggregateId, 0).isEmpty());
    }

    private long eventCount(UUID aggregateId) {
        Long count = jdbc.queryForObject(
                "SELECT count(*) FROM events WHERE aggregate_id = ?",
                Long.class,
                aggregateId);
        return count == null ? 0 : count;
    }

    private long eventCountByAggregateType(String aggregateType) {
        Long count = jdbc.queryForObject(
                "SELECT count(*) FROM events WHERE aggregate_type = ?",
                Long.class,
                aggregateType);
        return count == null ? 0 : count;
    }

    private long rowCount(String table, UUID id) {
        Long count = jdbc.queryForObject(
                "SELECT count(*) FROM " + table + " WHERE id = ?",
                Long.class,
                id);
        return count == null ? 0 : count;
    }
}
