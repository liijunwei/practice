package dev.example.account;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import dev.example.account.debithold.DebitHold;
import dev.example.account.debithold.DebitHoldRepository;
import dev.example.account.debithold.DebitHoldStatus;
import dev.example.account.events.AccountCreated;
import dev.example.account.events.AccountEventType;
import dev.example.eventsourcing.exception.AggregateNotFoundException;
import dev.example.eventsourcing.EventEnvelope;
import dev.example.eventsourcing.EventStore;
import dev.example.eventsourcing.exception.EventVersionConflictException;
import dev.example.support.PostgresImages;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.testcontainers.service.connection.ServiceConnection;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.MvcResult;
import org.testcontainers.containers.PostgreSQLContainer;
import org.testcontainers.junit.jupiter.Container;
import org.testcontainers.junit.jupiter.Testcontainers;
import org.springframework.http.HttpHeaders;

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

@SpringBootTest
@AutoConfigureMockMvc
@Testcontainers(disabledWithoutDocker = true)
class AccountEventSourcingIntegrationTest {

    @Container
    @ServiceConnection
    static final PostgreSQLContainer<?> POSTGRES = new PostgreSQLContainer<>(PostgresImages.get());

    @Autowired
    AccountService service;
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
        AccountView account = service.openAccount(new BigDecimal("100"));

        assertEquals(1, account.version());
        assertEquals(0, new BigDecimal("100").compareTo(account.balance()));
        assertTrue(account.ctime() > 1_000_000_000L);
        assertTrue(account.ctime() < 10_000_000_000L);
        assertEquals(account.ctime(), account.utime());
        assertEquals(1, eventCount(account.id()));
        assertEquals(1L, rowCount("accounts", account.id()));

        String payload = jdbc.queryForObject(
                "SELECT payload::text FROM events WHERE aggregate_id = ? AND version = 1",
                String.class,
                account.id());
        assertTrue(payload.contains("\"initial_balance\""));

        Account replayed = accountRepository.load(account.id());
        assertTrue(replayed.pendingChanges().isEmpty());
        assertEquals(account.version(), replayed.version());
        assertEquals(0, account.balance().compareTo(replayed.balance()));

        AccountView projected = service.getAccount(account.id());
        assertEquals(0, replayed.available().compareTo(projected.available()));
    }

    @Test
    void debitHoldSpansTwoAggregatesInOneTransaction() {
        AccountView account = service.openAccount(new BigDecimal("100"));

        DebitHold hold = service.createDebitHold(account.id(), new BigDecimal("30"));

        assertEquals(DebitHoldStatus.CREATED, hold.status());
        assertEquals(0, new BigDecimal("30").compareTo(hold.amount()));
        assertEquals(2, eventCount(account.id()));
        assertEquals(1, eventCount(hold.aggregateId()));

        Account loaded = accountRepository.load(account.id());
        assertEquals(2, loaded.version());
        assertEquals(0, new BigDecimal("100").compareTo(loaded.balance()));
        assertEquals(0, new BigDecimal("70").compareTo(loaded.available()));
        assertEquals(0, new BigDecimal("30").compareTo(loaded.pending()));

        AccountView projected = service.getAccount(account.id());
        assertEquals(2, projected.version());
        assertEquals(0, new BigDecimal("70").compareTo(projected.available()));
        assertEquals(0, new BigDecimal("30").compareTo(projected.pending()));

        UUID parentId = jdbc.queryForObject(
                "SELECT parent_id FROM events WHERE aggregate_id = ? AND version = 1",
                UUID.class,
                hold.aggregateId());
        assertEquals(account.id(), parentId);

        DebitHold replayed = debitHoldRepository.load(hold.aggregateId());
        assertEquals(DebitHoldStatus.CREATED, replayed.status());
        assertEquals(0, new BigDecimal("30").compareTo(replayed.amount()));
        assertEquals(account.id(), replayed.accountId());
    }

    @Test
    void rejectedDebitHoldLeavesNoPartialWrites() {
        AccountView account = service.openAccount(new BigDecimal("50"));
        long holdEventsBefore = eventCountByAggregateType(DebitHold.TYPE);
        long accountEventsBefore = eventCount(account.id());

        assertThrows(NotEnoughBalanceException.class,
                () -> service.createDebitHold(account.id(), new BigDecimal("60")));

        assertEquals(holdEventsBefore, eventCountByAggregateType(DebitHold.TYPE));
        assertEquals(accountEventsBefore, eventCount(account.id()));
        AccountView loaded = service.getAccount(account.id());
        assertEquals(0, new BigDecimal("50").compareTo(loaded.available()));
        assertEquals(1, loaded.version());
    }

    @Test
    void staleAggregateCannotAppendEvents() {
        AccountView account = service.openAccount(new BigDecimal("100"));
        Account first = accountRepository.load(account.id());
        Account second = accountRepository.load(account.id());

        first.moveAvailableToPending(new BigDecimal("10"));
        accountRepository.save(first);

        second.moveAvailableToPending(new BigDecimal("20"));
        assertThrows(EventVersionConflictException.class, () -> accountRepository.save(second));

        assertTrue(second.hasUncommittedChanges());
        AccountView loaded = service.getAccount(account.id());
        assertEquals(2, loaded.version());
        assertEquals(0, new BigDecimal("90").compareTo(loaded.available()));
        assertEquals(0, new BigDecimal("10").compareTo(loaded.pending()));
        assertEquals(2, eventCount(account.id()));
    }

    @Test
    void unknownAggregateIsNotFound() {
        assertThrows(AggregateNotFoundException.class,
                () -> accountRepository.load(UUID.randomUUID()));
    }

    @Test
    void httpApiCreatesAccountAndDebitHold() throws Exception {
        MvcResult created = mockMvc.perform(post("/api/account")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"initial_balance\":\"100\"}"))
                .andExpect(status().isCreated())
                .andExpect(header().exists(HttpHeaders.LOCATION))
                .andExpect(jsonPath("$.balance").value(100))
                .andExpect(jsonPath("$.available").value(100))
                .andExpect(jsonPath("$.ctime").isNumber())
                .andExpect(jsonPath("$.utime").isNumber())
                .andExpect(jsonPath("$.created_at").doesNotExist())
                .andReturn();
        JsonNode body = objectMapper.readTree(created.getResponse().getContentAsString());
        String accountId = body.get("id").asText();

        MvcResult holdCreated = mockMvc.perform(post("/api/debit-hold")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"account_id\":\"" + accountId + "\",\"amount\":\"30.5\"}"))
                .andExpect(status().isCreated())
                .andExpect(jsonPath("$.account_id").value(accountId))
                .andExpect(jsonPath("$.amount").value(30.5))
                .andExpect(jsonPath("$.status").value("created"))
                .andExpect(jsonPath("$.ctime").isNumber())
                .andExpect(jsonPath("$.utime").isNumber())
                .andReturn();
        String holdId = objectMapper.readTree(holdCreated.getResponse().getContentAsString())
                .get("id").asText();

        mockMvc.perform(get("/api/account").param("id", accountId))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.balance").value(100))
                .andExpect(jsonPath("$.available").value(69.5))
                .andExpect(jsonPath("$.pending").value(30.5));

        mockMvc.perform(get("/api/debit-hold").param("id", holdId))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.status").value("created"));

        mockMvc.perform(post("/api/debit-hold")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"account_id\":\"" + accountId + "\",\"amount\":\"500\"}"))
                .andExpect(status().isBadRequest())
                .andExpect(jsonPath("$.error").value("not enough balance"));
    }

    @Test
    void eventsCanBeLoadedIncrementallyByVersion() {
        AccountView account = service.openAccount(new BigDecimal("10"));
        service.createDebitHold(account.id(), new BigDecimal("4"));

        assertEquals(1, eventStore.load(account.id(), 2).size());
        assertEquals(2, eventStore.load(account.id(), 1).size());
        assertTrue(eventStore.load(account.id(), 3).isEmpty());
    }

    @Test
    void myBatisStoreRejectsVersionGaps() {
        UUID aggregateId = UUID.randomUUID();
        EventEnvelope gap = new EventEnvelope(
                Account.TYPE,
                aggregateId,
                2,
                null,
                AccountEventType.ACCOUNT_CREATED,
                new AccountCreated(BigDecimal.TEN),
                Instant.now().getEpochSecond());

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
