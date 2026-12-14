package dev.example.greenlight.eventsourcing;

import java.util.List;
import java.util.Objects;
import java.util.UUID;

/**
 * Loads aggregates either from a projection or by replaying events, and saves
 * new events plus the projection atomically.
 *
 * <p>The event store remains the source of truth. A projection is only a load
 * optimization; when configured, loading goes through it (as in the original
 * Go implementation). {@link #loadFromEventStore(UUID)} always replays.</p>
 */
public final class AggregateRepository<A extends AggregateRoot> {

    private final AggregateFactory<A> aggregateFactory;
    private final EventStore eventStore;
    private final TransactionRunner transactions;
    private final AggregateLoader<A> loader;
    private final AggregateSaver<A> saver;

    public AggregateRepository(
            AggregateFactory<A> aggregateFactory,
            EventStore eventStore,
            TransactionRunner transactions) {
        this(aggregateFactory, eventStore, transactions, null, null);
    }

    public AggregateRepository(
            AggregateFactory<A> aggregateFactory,
            EventStore eventStore,
            TransactionRunner transactions,
            AggregateLoader<A> loader,
            AggregateSaver<A> saver) {
        this.aggregateFactory = Objects.requireNonNull(aggregateFactory, "aggregateFactory");
        this.eventStore = Objects.requireNonNull(eventStore, "eventStore");
        this.transactions = Objects.requireNonNull(transactions, "transactions");
        this.loader = loader;
        this.saver = saver;
    }

    public A load(UUID aggregateId) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        if (loader != null) {
            return loader.load(aggregateId)
                    .orElseThrow(() -> new AggregateNotFoundException(aggregateId));
        }
        return loadFromEventStore(aggregateId);
    }

    /**
     * Replays the whole stream. Useful for verification, rebuilding a
     * projection, or loading an aggregate not backed by a projection.
     */
    public A loadFromEventStore(UUID aggregateId) {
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

    /**
     * All persisted events of an aggregate in version order.
     */
    public List<EventEnvelope> history(UUID aggregateId) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        return eventStore.load(aggregateId, 0);
    }

    public void save(A aggregate) {
        Objects.requireNonNull(aggregate, "aggregate");
        List<EventEnvelope> changes = aggregate.pendingChanges();
        if (changes.isEmpty()) {
            return;
        }
        if (changes.get(changes.size() - 1).version() != aggregate.version()) {
            throw new IllegalStateException("pending changes are not at the aggregate's current version");
        }

        transactions.inTransaction(() -> {
            eventStore.append(aggregate.aggregateType(), changes);
            if (saver != null) {
                saver.save(aggregate);
            }
            return null;
        });

        // Only clear local changes after the transaction actually commits. If
        // saving participates in an outer transaction that later rolls back,
        // the aggregate can be saved again with the same pending events.
        transactions.afterCommit(aggregate::markChangesCommitted);
    }
}
