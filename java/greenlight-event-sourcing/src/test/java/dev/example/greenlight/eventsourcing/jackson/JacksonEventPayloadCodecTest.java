package dev.example.greenlight.eventsourcing.jackson;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import dev.example.greenlight.eventsourcing.DomainEvent;
import dev.example.greenlight.eventsourcing.EventNotRegisteredException;
import dev.example.greenlight.eventsourcing.EventRegistry;
import dev.example.greenlight.eventsourcing.EventType;
import dev.example.greenlight.eventsourcing.example.account.AccountCreated;
import org.junit.jupiter.api.Test;

import java.math.BigDecimal;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class JacksonEventPayloadCodecTest {

    private final ObjectMapper mapper = new ObjectMapper()
            .setPropertyNamingStrategy(PropertyNamingStrategies.SNAKE_CASE);
    private final EventRegistry registry = EventRegistry.builder()
            .register(AccountCreated.EVENT_TYPE, AccountCreated.class)
            .build();
    private final JacksonEventPayloadCodec codec = new JacksonEventPayloadCodec(registry, mapper);

    @Test
    void roundTripsEventPayload() {
        AccountCreated event = new AccountCreated(new BigDecimal("12.34"));

        String json = codec.encode(event);
        DomainEvent decoded = codec.decode(AccountCreated.EVENT_TYPE, json);

        assertTrue(json.contains("\"initial_balance\":12.34"));
        AccountCreated accountCreated = assertInstanceOf(AccountCreated.class, decoded);
        assertEquals(0, event.initialBalance().compareTo(accountCreated.initialBalance()));
    }

    @Test
    void rejectsUnregisteredType() {
        assertThrows(EventNotRegisteredException.class,
                () -> codec.decode(EventType.of("unknown.event"), "{}"));
    }
}
