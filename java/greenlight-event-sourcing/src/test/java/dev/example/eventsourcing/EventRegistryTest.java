package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.EventNotRegisteredException;

import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class EventRegistryTest {

    @Test
    void resolvesRegisteredEventClass() {
        EventRegistry registry = EventRegistry.builder()
                .register(CounterAggregate.OPENED, CounterAggregate.Opened.class)
                .register(CounterAggregate.INCREMENTED, CounterAggregate.Incremented.class)
                .build();

        assertEquals(CounterAggregate.Opened.class, registry.classOf(CounterAggregate.OPENED));
        assertEquals(CounterAggregate.OPENED, registry.typeOf(CounterAggregate.OPENED.code()));
        assertEquals(2, registry.eventTypes().size());
    }

    @Test
    void rejectsUnregisteredType() {
        EventRegistry registry = EventRegistry.builder().build();

        EventNotRegisteredException error = assertThrows(EventNotRegisteredException.class,
                () -> registry.typeOf("unknown.event"));
        assertEquals("unknown.event", error.code());
        assertThrows(EventNotRegisteredException.class,
                () -> registry.classOf(CounterAggregate.CounterEventType.ALIASED));
    }

    @Test
    void rejectsDuplicateEventTypeOrClass() {
        EventRegistry.Builder builder = EventRegistry.builder()
                .register(CounterAggregate.OPENED, CounterAggregate.Opened.class);

        assertThrows(IllegalArgumentException.class,
                () -> builder.register(CounterAggregate.OPENED, CounterAggregate.Incremented.class));
        assertThrows(IllegalArgumentException.class,
                () -> builder.register(CounterAggregate.CounterEventType.ALIASED, CounterAggregate.Opened.class));
    }
}
