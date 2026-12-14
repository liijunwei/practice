package dev.example.eventsourcing.mybatis;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventEnvelope;
import dev.example.eventsourcing.EventStore;
import dev.example.eventsourcing.EventType;
import dev.example.eventsourcing.exception.EventSerializationException;
import dev.example.eventsourcing.exception.EventVersionConflictException;
import dev.example.eventsourcing.jackson.JacksonEventPayloadCodec;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.transaction.annotation.Transactional;

import java.util.List;
import java.util.Objects;
import java.util.UUID;

/**
 * Event store backed by MyBatis. The primary key
 * {@code (aggregate_id, version)} is the optimistic concurrency guard.
 */
public class MyBatisEventStore implements EventStore {

    private final EventMapper mapper;
    private final JacksonEventPayloadCodec codec;

    public MyBatisEventStore(
            EventMapper mapper,
            JacksonEventPayloadCodec codec) {
        this.mapper = Objects.requireNonNull(mapper, "mapper");
        this.codec = Objects.requireNonNull(codec, "codec");
    }

    @Override
    public List<EventEnvelope> load(UUID aggregateId, int fromVersion) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        if (fromVersion < 0) {
            throw new IllegalArgumentException("fromVersion must not be negative");
        }
        return mapper.findByAggregateId(aggregateId.toString(), fromVersion)
                .stream()
                .map(this::toEnvelope)
                .toList();
    }

    @Override
    @Transactional
    public void append(String aggregateType, List<EventEnvelope> events) {
        Objects.requireNonNull(aggregateType, "aggregateType");
        Objects.requireNonNull(events, "events");
        if (events.isEmpty()) {
            return;
        }

        UUID aggregateId = events.get(0).aggregateId();
        for (EventEnvelope event : events) {
            if (!aggregateId.equals(event.aggregateId())) {
                throw new IllegalArgumentException("all events in an append must belong to one aggregate");
            }
            if (!aggregateType.equals(event.aggregateType())) {
                throw new IllegalArgumentException(
                        "aggregate type " + aggregateType + " does not match event type " + event.aggregateType());
            }
        }

        int expectedVersion = mapper.selectCurrentVersion(aggregateId.toString()) + 1;
        for (EventEnvelope event : events) {
            if (event.version() != expectedVersion) {
                throw new EventVersionConflictException(event.aggregateId(), event.version());
            }
            expectedVersion++;
        }

        for (EventEnvelope event : events) {
            try {
                mapper.insert(
                        aggregateType,
                        event.aggregateId().toString(),
                        event.version(),
                        event.parentId() == null ? null : event.parentId().toString(),
                        event.eventType().code(),
                        codec.encode(event.payload()),
                        event.ctime());
            } catch (DuplicateKeyException cause) {
                throw new EventVersionConflictException(event.aggregateId(), event.version(), cause);
            }
        }
    }

    private EventEnvelope toEnvelope(EventRow row) {
        DomainEvent payload = codec.decode(row.payload());
        EventType eventType = payload.eventType();
        if (!eventType.code().equals(row.eventType())) {
            throw new EventSerializationException(
                    "event type mismatch: column=" + row.eventType()
                            + ", payload=" + eventType.code(),
                    null);
        }
        return new EventEnvelope(
                row.aggregateType(),
                UUID.fromString(row.aggregateId()),
                row.version(),
                row.parentId() == null ? null : UUID.fromString(row.parentId()),
                eventType,
                payload,
                row.ctime());
    }
}
