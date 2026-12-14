package dev.example.eventsourcing;

import java.util.List;
import java.util.UUID;

/**
 * Contract for event-sourced aggregates.
 *
 * <p>This interface implements the <strong>Template Method</strong> pattern.
 * {@link #emit(DomainEvent)} and {@link #applyHistory(EventEnvelope)} define
 * the fixed event lifecycle: prepare or validate the envelope, invoke the
 * state-change hook {@link #apply(DomainEvent, EventEnvelope)}, then advance
 * the version/pending state. Every aggregate only implements {@link #state()}
 * and the hook {@link #apply(DomainEvent, EventEnvelope)}.</p>
 *
 * <p>Java interfaces cannot declare a {@code protected} method, so the hook is
 * public. It is framework-owned: domain command methods should call
 * {@link #emit(DomainEvent)} rather than calling {@code apply} directly.</p>
 */
public interface EventSourcedAggregate {

    /**
     * Infrastructure accessor used by the default template methods.
     */
    AggregateState state();

    default UUID aggregateId() {
        return state().aggregateId();
    }

    default String aggregateType() {
        return state().aggregateType();
    }

    default int version() {
        return state().version();
    }

    default List<EventEnvelope> pendingChanges() {
        return state().pendingChanges();
    }

    default boolean hasUncommittedChanges() {
        return state().hasUncommittedChanges();
    }

    default void markChangesCommitted() {
        state().markChangesCommitted();
    }

    /**
     * Template hook. Called for both new events and replayed history events.
     */
    void apply(DomainEvent event, EventEnvelope envelope);

    default void emit(DomainEvent event) {
        emit(event, null);
    }

    /**
     * Template method for a new event.
     */
    default void emit(DomainEvent event, UUID parentId) {
        EventEnvelope envelope = state().nextEnvelope(event, parentId);
        apply(event, envelope);
        state().record(envelope);
    }

    /**
     * Template method for an event loaded from the event store.
     */
    default void applyHistory(EventEnvelope envelope) {
        state().validateHistory(envelope);
        apply(envelope.payload(), envelope);
        state().advanceHistory(envelope);
    }
}
