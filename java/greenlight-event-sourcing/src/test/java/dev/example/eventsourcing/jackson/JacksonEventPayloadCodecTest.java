package dev.example.eventsourcing.jackson;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.exception.EventNotRegisteredException;
import dev.example.eventsourcing.EventRegistry;
import dev.example.eventsourcing.EventType;
import dev.example.account.events.AccountCreated;
import org.junit.jupiter.api.Test;

import java.math.BigDecimal;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class JacksonEventPayloadCodecTest {

    private enum UnknownEventType implements EventType {
        UNKNOWN("unknown.event", "Unknown");

        private final String code;
        private final String name;

        UnknownEventType(String code, String name) {
            this.code = code;
            this.name = name;
        }

        @Override
        public String code() {
            return code;
        }

        @Override
        public String displayName() {
            return name;
        }
    }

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
                () -> codec.decode(UnknownEventType.UNKNOWN, "{}"));
    }
}
