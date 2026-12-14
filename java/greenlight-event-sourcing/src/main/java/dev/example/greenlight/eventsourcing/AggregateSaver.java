package dev.example.greenlight.eventsourcing;

/**
 * Persists the projection of an aggregate in the same transaction as its
 * events.
 */
public interface AggregateSaver<A extends AggregateRoot> {

    void save(A aggregate);
}
