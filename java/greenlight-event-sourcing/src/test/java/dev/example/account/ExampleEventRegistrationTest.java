package dev.example.account;

import dev.example.account.debithold.DebitHoldEvent;
import dev.example.config.EventSourcingConfiguration;
import dev.example.eventsourcing.EventRegistry;
import dev.example.eventsourcing.EventType;
import org.junit.jupiter.api.Test;

import java.lang.reflect.Field;

import static org.junit.jupiter.api.Assertions.assertEquals;

/**
 * Guards the extension rule: every event in a sealed event hierarchy must be
 * registered in {@link EventSourcingConfiguration#eventRegistry()}.
 */
class ExampleEventRegistrationTest {

    @Test
    void allAccountEventsAreRegistered() throws Exception {
        EventRegistry registry = new EventSourcingConfiguration().eventRegistry();

        for (Class<?> eventClass : AccountEvent.class.getPermittedSubclasses()) {
            EventType eventType = eventTypeOf(eventClass);
            assertEquals(eventClass, registry.typeOf(eventType), eventClass.getName());
        }
    }

    @Test
    void allDebitHoldEventsAreRegistered() throws Exception {
        EventRegistry registry = new EventSourcingConfiguration().eventRegistry();

        for (Class<?> eventClass : DebitHoldEvent.class.getPermittedSubclasses()) {
            EventType eventType = eventTypeOf(eventClass);
            assertEquals(eventClass, registry.typeOf(eventType), eventClass.getName());
        }
    }

    private static EventType eventTypeOf(Class<?> eventClass) throws Exception {
        Field field = eventClass.getField("EVENT_TYPE");
        return (EventType) field.get(null);
    }
}
