package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.AggregateApplyException;
import dev.example.eventsourcing.exception.AggregateNotFoundException;

import org.springframework.context.ApplicationEventPublisher;

import java.util.List;
import java.util.Objects;
import java.util.UUID;

/**
 * Loads an aggregate by replaying its event stream and saves new events.
 *
 * <p>Saving appends the pending events to the event store and then publishes
 * each persisted {@link EventEnvelope} as a Spring application event. The
 * default Spring event delivery is synchronous, so listeners such as
 * projections can update their read model in the same transaction. Listeners
 * that must only run after a successful commit can use
 * {@code @TransactionalEventListener}.</p>
 *
 * <p>The caller must run {@link #save(EventSourcedAggregate)} inside a transaction,
 * otherwise event persistence and listener side effects would not commit
 * atomically. The example repositories expose transactional save methods.</p>
 */
public final class EventSourcedRepository<A extends EventSourcedAggregate> {

    private final AggregateFactory<A> aggregateFactory;
    private final EventStore eventStore;
    private final ApplicationEventPublisher eventPublisher;

    public EventSourcedRepository(
            AggregateFactory<A> aggregateFactory,
            EventStore eventStore,
            ApplicationEventPublisher eventPublisher) {
        this.aggregateFactory = Objects.requireNonNull(aggregateFactory, "aggregateFactory");
        this.eventStore = Objects.requireNonNull(eventStore, "eventStore");
        this.eventPublisher = Objects.requireNonNull(eventPublisher, "eventPublisher");
    }

    public A load(UUID aggregateId) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        A aggregate = aggregateFactory.create(aggregateId);
        if (aggregate.version() != 0 || aggregate.hasUncommittedChanges()) {
            throw new IllegalStateException("aggregate factory must return an empty aggregate");
        }

        List<EventEnvelope> events = eventStore.load(aggregateId, 0);
        if (events.isEmpty()) {
            throw new AggregateNotFoundException(aggregateId);
        }
        for (EventEnvelope event : events) {
            try {
                aggregate.applyHistory(event);
            } catch (RuntimeException cause) {
                throw new AggregateApplyException(aggregateId, event.version(), cause);
            }
        }
        return aggregate;
    }

    public List<EventEnvelope> history(UUID aggregateId) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        return eventStore.load(aggregateId, 0);
    }

    /**
     * Persists all pending events and publishes them as Spring events.
     */
    public void save(A aggregate) {
        Objects.requireNonNull(aggregate, "aggregate");
        List<EventEnvelope> changes = aggregate.pendingChanges();
        if (changes.isEmpty()) {
            return;
        }
        if (changes.get(changes.size() - 1).version() != aggregate.version()) {
            throw new IllegalStateException("pending changes are not at the aggregate's current version");
        }

        eventStore.append(aggregate.aggregateType(), changes);
        for (EventEnvelope change : changes) {
            eventPublisher.publishEvent(change);
        }
        aggregate.markChangesCommitted();
    }
}
