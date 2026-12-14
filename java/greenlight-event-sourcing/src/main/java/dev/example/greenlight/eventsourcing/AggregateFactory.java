package dev.example.greenlight.eventsourcing;

import java.util.UUID;

/**
 * Creates an empty, version-zero aggregate that can replay its history.
 */
@FunctionalInterface
public interface AggregateFactory<A extends AggregateRoot> {

    A create(UUID aggregateId);
}
