package dev.example.eventsourcing;

import java.time.Clock;
import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import java.util.UUID;

/**
 * Shared event-stream bookkeeping for an aggregate: identity, version and
 * pending changes. Aggregates compose this state instead of extending a base
 * class.
 */
public final class AggregateState {

    private final UUID aggregateId;
    private final String aggregateType;
    private final Clock clock;
    private final List<EventEnvelope> pendingChanges = new ArrayList<>();
    private int version;

    public AggregateState(UUID aggregateId, String aggregateType, Clock clock) {
        this.aggregateId = Objects.requireNonNull(aggregateId, "aggregateId");
        this.aggregateType = Objects.requireNonNull(aggregateType, "aggregateType");
        this.clock = Objects.requireNonNull(clock, "clock");
        if (aggregateType.isBlank()) {
            throw new IllegalArgumentException("aggregateType must not be blank");
        }
    }

    public UUID aggregateId() {
        return aggregateId;
    }

    public String aggregateType() {
        return aggregateType;
    }

    public int version() {
        return version;
    }

    public List<EventEnvelope> pendingChanges() {
        return List.copyOf(pendingChanges);
    }

    public boolean hasUncommittedChanges() {
        return !pendingChanges.isEmpty();
    }

    void markChangesCommitted() {
        pendingChanges.clear();
    }

    EventEnvelope nextEnvelope(DomainEvent event, UUID parentId) {
        Objects.requireNonNull(event, "event");
        return new EventEnvelope(
                aggregateType,
                aggregateId,
                version + 1,
                parentId,
                event.eventType(),
                event,
                Instant.now(clock));
    }

    void record(EventEnvelope envelope) {
        Objects.requireNonNull(envelope, "envelope");
        if (envelope.version() != version + 1) {
            throw new IllegalArgumentException(
                    "expected event version " + (version + 1) + ", got " + envelope.version());
        }
        version = envelope.version();
        pendingChanges.add(envelope);
    }

    void validateHistory(EventEnvelope envelope) {
        Objects.requireNonNull(envelope, "envelope");
        if (!pendingChanges.isEmpty()) {
            throw new IllegalStateException("cannot replay history while changes are pending");
        }
        if (!aggregateId.equals(envelope.aggregateId())) {
            throw new IllegalArgumentException(
                    "event belongs to aggregate " + envelope.aggregateId() + ", not " + aggregateId);
        }
        if (!aggregateType.equals(envelope.aggregateType())) {
            throw new IllegalArgumentException(
                    "event belongs to aggregate type " + envelope.aggregateType() + ", not " + aggregateType);
        }
        if (envelope.version() != version + 1) {
            throw new IllegalArgumentException(
                    "expected event version " + (version + 1) + ", got " + envelope.version());
        }
    }

    void advanceHistory(EventEnvelope envelope) {
        version = envelope.version();
    }
}
