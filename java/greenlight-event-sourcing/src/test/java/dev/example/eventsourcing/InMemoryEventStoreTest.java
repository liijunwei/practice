package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.EventVersionConflictException;

import dev.example.eventsourcing.inmemory.InMemoryEventStore;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.util.List;
import java.util.UUID;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class InMemoryEventStoreTest {

    private static final long NOW = Instant.parse("2026-01-02T03:04:05Z").getEpochSecond();

    @Test
    void loadsFromInclusiveVersion() {
        InMemoryEventStore store = new InMemoryEventStore();
        UUID id = UUID.randomUUID();
        store.append(CounterAggregate.TYPE, List.of(
                event(id, 1, CounterAggregate.OPENED, new CounterAggregate.Opened(1)),
                event(id, 2, CounterAggregate.INCREMENTED, new CounterAggregate.Incremented(1)),
                event(id, 3, CounterAggregate.INCREMENTED, new CounterAggregate.Incremented(2))));

        List<EventEnvelope> fromTwo = store.load(id, 2);

        assertEquals(2, fromTwo.size());
        assertEquals(2, fromTwo.get(0).version());
        assertEquals(3, fromTwo.get(1).version());
        assertTrue(store.load(UUID.randomUUID(), 0).isEmpty());
    }

    @Test
    void rejectsVersionConflictWithoutPartialAppend() {
        InMemoryEventStore store = new InMemoryEventStore();
        UUID id = UUID.randomUUID();
        store.append(CounterAggregate.TYPE, List.of(
                event(id, 1, CounterAggregate.OPENED, new CounterAggregate.Opened(1))));

        List<EventEnvelope> invalidBatch = List.of(
                event(id, 2, CounterAggregate.INCREMENTED, new CounterAggregate.Incremented(1)),
                event(id, 4, CounterAggregate.INCREMENTED, new CounterAggregate.Incremented(1)));
        assertThrows(EventVersionConflictException.class,
                () -> store.append(CounterAggregate.TYPE, invalidBatch));

        assertEquals(1, store.size());
        assertEquals(2, invalidBatch.get(0).version());
    }

    @Test
    void rejectsEventsFromDifferentAggregatesInOneAppend() {
        InMemoryEventStore store = new InMemoryEventStore();
        UUID first = UUID.randomUUID();
        UUID second = UUID.randomUUID();

        assertThrows(IllegalArgumentException.class, () -> store.append(CounterAggregate.TYPE, List.of(
                event(first, 1, CounterAggregate.OPENED, new CounterAggregate.Opened(1)),
                event(second, 2, CounterAggregate.INCREMENTED, new CounterAggregate.Incremented(1)))));
        assertEquals(0, store.size());
    }

    private static EventEnvelope event(UUID id, int version, EventType type, DomainEvent payload) {
        return new EventEnvelope(CounterAggregate.TYPE, id, version, null, type, payload, NOW);
    }
}
