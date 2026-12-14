package dev.example.eventsourcing.jackson;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.fasterxml.jackson.databind.jsontype.NamedType;
import com.fasterxml.jackson.databind.module.SimpleModule;
import dev.example.account.events.AccountCreated;
import dev.example.account.events.AccountEventType;
import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.exception.EventSerializationException;
import org.junit.jupiter.api.Test;

import java.math.BigDecimal;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class JacksonEventPayloadCodecTest {

    private final ObjectMapper mapper = new ObjectMapper()
            .setPropertyNamingStrategy(PropertyNamingStrategies.SNAKE_CASE)
            .registerModule(new SimpleModule().registerSubtypes(
                    new NamedType(
                            AccountEventType.ACCOUNT_CREATED.eventClass(),
                            AccountEventType.ACCOUNT_CREATED.code())));
    private final JacksonEventPayloadCodec codec = new JacksonEventPayloadCodec(mapper);

    @Test
    void roundTripsEventPayloadWithJacksonTypeInformation() {
        AccountCreated event = new AccountCreated(new BigDecimal("12.34"));

        String json = codec.encode(event);
        DomainEvent decoded = codec.decode(json);

        assertTrue(json.contains("\"event_type\":\"account.created\""));
        assertTrue(json.contains("\"initial_balance\":12.34"));
        assertEquals(1, json.split("\"event_type\"", -1).length - 1);
        AccountCreated accountCreated = assertInstanceOf(AccountCreated.class, decoded);
        assertEquals(0, event.initialBalance().compareTo(accountCreated.initialBalance()));
    }

    @Test
    void rejectsUnknownType() {
        assertThrows(EventSerializationException.class,
                () -> codec.decode("{\"event_type\":\"unknown.event\"}"));
    }
}
