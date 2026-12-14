package dev.example.greenlight.eventsourcing;

import dev.example.greenlight.eventsourcing.inmemory.InMemoryEventStore;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.time.Clock;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.HashMap;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;
import java.util.concurrent.atomic.AtomicBoolean;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class AggregateRepositoryTest {

    private static final Clock CLOCK = Clock.fixed(
            Instant.parse("2026-01-02T03:04:05Z"), ZoneOffset.UTC);

    private InMemoryEventStore eventStore;
    private AggregateRepository<CounterAggregate> repository;

    @BeforeEach
    void setUp() {
        eventStore = new InMemoryEventStore();
        repository = new AggregateRepository<>(
                id -> CounterAggregate.empty(id, CLOCK),
                eventStore,
                new DirectTransactionRunner());
    }

    @Test
    void savesAndReplaysAggregateFromEvents() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.open(id, 10, CLOCK);
        aggregate.increment(5);

        repository.save(aggregate);

        assertTrue(aggregate.pendingChanges().isEmpty());
        assertEquals(2, eventStore.size());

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
    }

    @Test
    void savingWithoutChangesIsNoOp() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.open(id, 1, CLOCK);
        repository.save(aggregate);

        repository.save(aggregate);

        assertEquals(1, eventStore.size());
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
    }

    @Test
    void projectionIsUsedForLoadsAndEventStoreCanStillReplay() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.open(id, 10, CLOCK);
        repository.save(aggregate);

        Map<UUID, CounterAggregate> projections = new HashMap<>();
        AtomicBoolean loaderUsed = new AtomicBoolean();
        AggregateLoader<CounterAggregate> loader = aggregateId -> {
            loaderUsed.set(true);
            return Optional.ofNullable(projections.get(aggregateId));
        };
        AggregateSaver<CounterAggregate> saver = saved -> projections.put(saved.aggregateId(), saved);
        AggregateRepository<CounterAggregate> projectionRepository = new AggregateRepository<>(
                aggregateId -> CounterAggregate.empty(aggregateId, CLOCK),
                eventStore,
                new DirectTransactionRunner(),
                loader,
                saver);

        projections.put(id, repository.load(id));

        CounterAggregate fromProjection = projectionRepository.load(id);
        assertEquals(10, fromProjection.value());
        assertTrue(loaderUsed.get());

        CounterAggregate replayed = projectionRepository.loadFromEventStore(id);
        assertEquals(10, replayed.value());
        assertEquals(1, replayed.version());

        CounterAggregate loaded = projectionRepository.load(id);
        loaded.increment(1);
        projectionRepository.save(loaded);

        assertTrue(projections.containsKey(id));
        assertEquals(2, eventStore.size());
        assertEquals(1, repository.load(id).value() - 10);
    }

    @Test
    void projectionMissIsReportedAsNotFound() {
        AggregateRepository<CounterAggregate> projectionRepository = new AggregateRepository<>(
                aggregateId -> CounterAggregate.empty(aggregateId, CLOCK),
                eventStore,
                new DirectTransactionRunner(),
                aggregateId -> Optional.empty(),
                aggregate -> {
                });

        assertThrows(AggregateNotFoundException.class,
                () -> projectionRepository.load(UUID.randomUUID()));
    }
}
