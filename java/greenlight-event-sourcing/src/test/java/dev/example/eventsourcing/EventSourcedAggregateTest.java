package dev.example.eventsourcing;

import org.junit.jupiter.api.Test;

import java.time.Clock;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.List;
import java.util.UUID;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

class EventSourcedAggregateTest {

    private static final Clock CLOCK = Clock.fixed(
            Instant.parse("2026-01-02T03:04:05Z"), ZoneOffset.UTC);

    @Test
    void emitAssignsMetadataAndRecordsChange() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.open(id, 10, CLOCK);
        aggregate.increment(5);

        assertEquals(2, aggregate.version());
        assertEquals(15, aggregate.value());
        List<EventEnvelope> changes = aggregate.pendingChanges();
        assertEquals(2, changes.size());
        assertEquals(1, changes.get(0).version());
        assertEquals(2, changes.get(1).version());
        assertEquals(CounterAggregate.TYPE, changes.get(0).aggregateType());
        assertEquals(id, changes.get(0).aggregateId());
        assertEquals(CLOCK.instant().getEpochSecond(), changes.get(0).ctime());
        assertNull(changes.get(0).parentId());
        assertEquals(CounterAggregate.OPENED, changes.get(0).eventType());
        assertEquals(CounterAggregate.INCREMENTED, changes.get(1).eventType());
    }

    @Test
    void replayUsesSameApplyPathAndIsNotRecordedAsChange() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.empty(id, CLOCK);
        EventEnvelope opened = envelope(id, 1, CounterAggregate.OPENED, new CounterAggregate.Opened(7));
        EventEnvelope incremented = envelope(id, 2, CounterAggregate.INCREMENTED, new CounterAggregate.Incremented(3));

        aggregate.applyHistory(opened);
        aggregate.applyHistory(incremented);

        assertEquals(10, aggregate.value());
        assertEquals(2, aggregate.version());
        assertFalse(aggregate.hasUncommittedChanges());
    }

    @Test
    void replayRejectsVersionGap() {
        UUID id = UUID.randomUUID();
        CounterAggregate aggregate = CounterAggregate.empty(id, CLOCK);

        EventEnvelope versionTwo = envelope(id, 2, CounterAggregate.OPENED, new CounterAggregate.Opened(1));

        assertThrows(IllegalArgumentException.class, () -> aggregate.applyHistory(versionTwo));
        assertEquals(0, aggregate.version());
        assertEquals(0, aggregate.value());
    }

    @Test
    void replayRejectsForeignAggregate() {
        CounterAggregate aggregate = CounterAggregate.empty(UUID.randomUUID(), CLOCK);
        EventEnvelope foreign = envelope(UUID.randomUUID(), 1, CounterAggregate.OPENED,
                new CounterAggregate.Opened(1));

        assertThrows(IllegalArgumentException.class, () -> aggregate.applyHistory(foreign));
    }

    @Test
    void committedChangesAreCleared() {
        CounterAggregate aggregate = CounterAggregate.open(UUID.randomUUID(), 1, CLOCK);

        aggregate.markChangesCommitted();

        assertTrue(aggregate.pendingChanges().isEmpty());
        assertFalse(aggregate.hasUncommittedChanges());
        assertEquals(1, aggregate.version());
    }

    private static EventEnvelope envelope(UUID id, int version, EventType type, DomainEvent payload) {
        return new EventEnvelope(
                CounterAggregate.TYPE, id, version, null, type, payload, CLOCK.instant().getEpochSecond());
    }
}
