package dev.example.greenlight.eventsourcing;

import java.time.Instant;
import java.util.Objects;
import java.util.UUID;

/**
 * A domain event plus the metadata the event store owns.
 *
 * <p>Only {@link #payload()} is serialized into the {@code payload} column.
 * The remaining fields are columns of the event store, which keeps domain
 * events small and lets infrastructure set metadata consistently.</p>
 *
 * @param aggregateType aggregate owning the event, e.g. {@code account}
 * @param aggregateId   id of the aggregate stream
 * @param version       per-aggregate sequence number, starting at 1
 * @param parentId      optional id of another aggregate that caused the event
 * @param eventType     type of the payload
 * @param payload       immutable domain event
 * @param createdAt     time the event happened
 */
public record EventEnvelope(
        String aggregateType,
        UUID aggregateId,
        int version,
        UUID parentId,
        EventType eventType,
        DomainEvent payload,
        Instant createdAt
) {

    public EventEnvelope {
        Objects.requireNonNull(aggregateType, "aggregateType");
        Objects.requireNonNull(aggregateId, "aggregateId");
        Objects.requireNonNull(eventType, "eventType");
        Objects.requireNonNull(payload, "payload");
        Objects.requireNonNull(createdAt, "createdAt");
        if (aggregateType.isBlank()) {
            throw new IllegalArgumentException("aggregateType must not be blank");
        }
        if (version < 1) {
            throw new IllegalArgumentException("version must be positive, got " + version);
        }
        if (!eventType.equals(payload.eventType())) {
            throw new IllegalArgumentException(
                    "eventType " + eventType + " does not match payload type " + payload.eventType());
        }
    }
}
