package dev.example.greenlight.eventsourcing;

import java.util.Objects;
import java.util.UUID;

public class AggregateApplyException extends EventSourcingException {

    private final UUID aggregateId;
    private final int version;

    public AggregateApplyException(UUID aggregateId, int version, Throwable cause) {
        super("failed to apply event " + version + " to aggregate " + aggregateId, cause);
        this.aggregateId = Objects.requireNonNull(aggregateId, "aggregateId");
        this.version = version;
    }

    public UUID aggregateId() {
        return aggregateId;
    }

    public int version() {
        return version;
    }
}
