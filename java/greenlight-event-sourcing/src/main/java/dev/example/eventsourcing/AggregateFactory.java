package dev.example.eventsourcing;

import java.util.UUID;

/**
 * Creates an empty, version-zero aggregate that can replay its history.
 */
@FunctionalInterface
public interface AggregateFactory<A extends EventSourcedAggregate> {

    A create(UUID aggregateId);
}
