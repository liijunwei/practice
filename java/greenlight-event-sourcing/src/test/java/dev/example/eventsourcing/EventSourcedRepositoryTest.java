package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.AggregateNotFoundException;
import dev.example.eventsourcing.exception.EventVersionConflictException;

import dev.example.eventsourcing.inmemory.InMemoryEventStore;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.time.Clock;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class EventSourcedRepositoryTest {

    private static final Clock CLOCK = Clock.fixed(
            Instant.parse("2026-01-02T03:04:05Z"), ZoneOffset.UTC);

    private InMemoryEventStore eventStore;
    private List<Object> publishedEvents;
    private EventSourcedRepository<CounterAggregate> repository;

    @BeforeEach
    void setUp() {
        eventStore = new InMemoryEventStore();
        publishedEvents = new ArrayList<>();
        repository = new EventSourcedRepository<>(
                id -> CounterAggregate.empty(id, CLOCK),
                eventStore,
                event -> publishedEvents.add(event));
    }

    @Test
    void savesReplaysAndPublishesAggregateEvents() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.open(id, 10, CLOCK);
        aggregate.increment(5);

        repository.save(aggregate);

        assertTrue(aggregate.pendingChanges().isEmpty());
        assertEquals(2, eventStore.size());
        assertEquals(2, publishedEvents.size());
        assertEquals(CounterAggregate.OPENED, ((EventEnvelope) publishedEvents.get(0)).eventType());
        assertEquals(CounterAggregate.INCREMENTED, ((EventEnvelope) publishedEvents.get(1)).eventType());

        CounterAggregate loaded = repository.load(id);
        assertEquals(15, loaded.value());
        assertEquals(2, loaded.version());
        assertFalse(loaded.hasUncommittedChanges());
    }

    @Test
    void savedAggregateCanEmitAndSaveAgain() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.open(id, 1, CLOCK);
        repository.save(aggregate);

        CounterAggregate loaded = repository.load(id);
        loaded.increment(4);
        repository.save(loaded);

        assertEquals(5, repository.load(id).value());
        assertEquals(2, eventStore.size());
        assertEquals(2, publishedEvents.size());
    }

    @Test
    void savingWithoutChangesIsNoOp() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.open(id, 1, CLOCK);
        repository.save(aggregate);

        repository.save(aggregate);

        assertEquals(1, eventStore.size());
        assertEquals(1, publishedEvents.size());
    }

    @Test
    void missingAggregateThrows() {
        UUID id = UUID.randomUUID();

        assertThrows(AggregateNotFoundException.class, () -> repository.load(id));
    }

    @Test
    void concurrentWritersConflictOnVersion() {
        UUID id = UUID.randomUUID();
        CounterAggregate original = CounterAggregate.open(id, 1, CLOCK);
        repository.save(original);

        CounterAggregate first = repository.load(id);
        CounterAggregate second = repository.load(id);
        first.increment(1);
        second.increment(2);

        repository.save(first);

        assertThrows(EventVersionConflictException.class, () -> repository.save(second));
        assertEquals(1, second.pendingChanges().size());
        assertEquals(2, repository.load(id).value());
        assertEquals(2, publishedEvents.size());
    }

    @Test
    void historyReturnsEventsInVersionOrder() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.open(id, 1, CLOCK);
        aggregate.increment(2);
        repository.save(aggregate);

        List<EventEnvelope> history = repository.history(id);

        assertEquals(2, history.size());
        assertEquals(1, history.get(0).version());
        assertEquals(2, history.get(1).version());
    }
}
