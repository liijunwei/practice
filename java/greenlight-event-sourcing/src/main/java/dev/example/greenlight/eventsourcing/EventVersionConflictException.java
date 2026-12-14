package dev.example.greenlight.eventsourcing;

import java.util.Objects;
import java.util.UUID;

public class EventVersionConflictException extends EventSourcingException {

    private final UUID aggregateId;
    private final int version;

    public EventVersionConflictException(UUID aggregateId, int version) {
        this(aggregateId, version, null);
    }

    public EventVersionConflictException(UUID aggregateId, int version, Throwable cause) {
        super("event version conflict for aggregate " + Objects.requireNonNull(aggregateId, "aggregateId")
                + " at version " + version, cause);
        this.aggregateId = aggregateId;
        this.version = version;
    }

    public UUID aggregateId() {
        return aggregateId;
    }

    public int version() {
        return version;
    }
}
