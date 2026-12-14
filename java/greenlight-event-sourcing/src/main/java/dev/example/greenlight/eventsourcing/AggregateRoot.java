package dev.example.greenlight.eventsourcing;

import java.time.Clock;
import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;
import java.util.UUID;

/**
 * Base class for event-sourced aggregates.
 *
 * <p>The aggregate only mutates state in {@link #apply(DomainEvent, EventEnvelope)}.
 * New facts are recorded with {@link #emit(DomainEvent)}; the base class assigns
 * the aggregate id, version and timestamp, then invokes the same apply method
 * used during replay. This makes live and replayed state follow exactly one
 * code path.</p>
 */
public abstract class AggregateRoot {

    private final UUID aggregateId;
    private final Clock clock;
    private final List<EventEnvelope> pendingChanges = new ArrayList<>();
    private int version;

    protected AggregateRoot(UUID aggregateId, Clock clock) {
        this.aggregateId = Objects.requireNonNull(aggregateId, "aggregateId");
        this.clock = Objects.requireNonNull(clock, "clock");
    }

    public final UUID aggregateId() {
        return aggregateId;
    }

    public final int version() {
        return version;
    }

    public final boolean hasUncommittedChanges() {
        return !pendingChanges.isEmpty();
    }

    /**
     * Events emitted since the last successful save, in version order.
     */
    public final List<EventEnvelope> pendingChanges() {
        return List.copyOf(pendingChanges);
    }

    public abstract String aggregateType();

    /**
     * Mutates aggregate state. Implementations must not perform I/O and must
     * handle every event type that can appear in this aggregate's stream.
     */
    protected abstract void apply(DomainEvent event, EventEnvelope envelope);

    protected final void emit(DomainEvent event) {
        emit(event, null);
    }

    protected final void emit(DomainEvent event, UUID parentId) {
        Objects.requireNonNull(event, "event");
        int nextVersion = version + 1;
        EventEnvelope envelope = new EventEnvelope(
                aggregateType(),
                aggregateId,
                nextVersion,
                parentId,
                event.eventType(),
                event,
                Instant.now(clock));
        apply(event, envelope);
        version = nextVersion;
        pendingChanges.add(envelope);
    }

    /**
     * Applies a persisted event while loading the aggregate. No new change is
     * recorded and versions must be contiguous.
     */
    public final void applyHistory(EventEnvelope envelope) {
        Objects.requireNonNull(envelope, "envelope");
        if (!pendingChanges.isEmpty()) {
            throw new IllegalStateException("cannot replay history while changes are pending");
        }
        if (!aggregateId.equals(envelope.aggregateId())) {
            throw new IllegalArgumentException(
                    "event belongs to aggregate " + envelope.aggregateId() + ", not " + aggregateId);
        }
        if (!aggregateType().equals(envelope.aggregateType())) {
            throw new IllegalArgumentException(
                    "event belongs to aggregate type " + envelope.aggregateType() + ", not " + aggregateType());
        }
        if (envelope.version() != version + 1) {
            throw new IllegalArgumentException(
                    "expected event version " + (version + 1) + ", got " + envelope.version());
        }
        apply(envelope.payload(), envelope);
        version = envelope.version();
    }

    /**
     * Restores the version of an aggregate loaded from a projection. The
     * projection is trusted to contain the full state at that version.
     */
    protected final void restoreVersion(int persistedVersion) {
        if (!pendingChanges.isEmpty()) {
            throw new IllegalStateException("cannot restore version while changes are pending");
        }
        if (persistedVersion < 0) {
            throw new IllegalArgumentException("version must not be negative: " + persistedVersion);
        }
        this.version = persistedVersion;
    }

    /**
     * Called by the repository once the enclosing transaction committed.
     */
    public final void markChangesCommitted() {
        pendingChanges.clear();
    }
}
