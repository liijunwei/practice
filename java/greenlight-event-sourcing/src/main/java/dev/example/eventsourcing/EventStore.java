package dev.example.eventsourcing;
import dev.example.eventsourcing.exception.EventVersionConflictException;

import java.util.List;
import java.util.UUID;

/**
 * Persistence boundary for events. An append either persists all events or
 * none; a version clash is reported as {@link EventVersionConflictException}.
 */
public interface EventStore {

    /**
     * @param aggregateId stream id
     * @param fromVersion inclusive first version to return
     */
    List<EventEnvelope> load(UUID aggregateId, int fromVersion);

    /**
     * @param aggregateType type of the aggregate owning {@code events}
     * @param events        consecutive events of one aggregate
     */
    void append(String aggregateType, List<EventEnvelope> events);
}
