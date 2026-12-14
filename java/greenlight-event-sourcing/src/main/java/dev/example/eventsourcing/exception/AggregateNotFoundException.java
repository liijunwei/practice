package dev.example.eventsourcing.exception;

import java.util.Objects;
import java.util.UUID;

public class AggregateNotFoundException extends EventSourcingException {

    private final UUID aggregateId;

    public AggregateNotFoundException(UUID aggregateId) {
        super("aggregate not found: " + Objects.requireNonNull(aggregateId, "aggregateId"));
        this.aggregateId = aggregateId;
    }

    public UUID aggregateId() {
        return aggregateId;
    }
}
