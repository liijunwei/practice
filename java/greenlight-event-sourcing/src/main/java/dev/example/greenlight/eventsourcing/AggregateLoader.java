package dev.example.greenlight.eventsourcing;

import java.util.Optional;
import java.util.UUID;

/**
 * Loads an aggregate from a projection (a read model kept in sync by the
 * repository's saver). Returning empty means the aggregate does not exist.
 */
public interface AggregateLoader<A extends AggregateRoot> {

    Optional<A> load(UUID aggregateId);
}
