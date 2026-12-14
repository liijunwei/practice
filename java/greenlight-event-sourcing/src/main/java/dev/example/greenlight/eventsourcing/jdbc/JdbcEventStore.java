package dev.example.greenlight.eventsourcing.jdbc;

import dev.example.greenlight.eventsourcing.DomainEvent;
import dev.example.greenlight.eventsourcing.EventEnvelope;
import dev.example.greenlight.eventsourcing.EventStore;
import dev.example.greenlight.eventsourcing.EventType;
import dev.example.greenlight.eventsourcing.EventVersionConflictException;
import dev.example.greenlight.eventsourcing.TransactionRunner;
import dev.example.greenlight.eventsourcing.jackson.JacksonEventPayloadCodec;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.jdbc.core.JdbcOperations;

import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.List;
import java.util.Objects;
import java.util.UUID;

/**
 * PostgreSQL event store.
 *
 * <p>The primary key (aggregate_id, version) is the optimistic-concurrency
 * guard: two writers racing for the same next version cannot both insert.
 * {@link #append(String, List)} runs all inserts in one transaction and maps
 * unique-key violations to {@link EventVersionConflictException}.</p>
 */
public final class JdbcEventStore implements EventStore {

    private static final String LOAD_SQL = """
            SELECT aggregate_type,
                   aggregate_id,
                   version,
                   parent_id,
                   event_type,
                   payload::text AS payload,
                   created_at
            FROM events
            WHERE aggregate_id = ? AND version >= ?
            ORDER BY version ASC
            """;

    private static final String INSERT_SQL = """
            INSERT INTO events
                (aggregate_type, aggregate_id, version, parent_id, event_type, payload, created_at)
            VALUES (?, ?, ?, ?, ?, ?::jsonb, ?)
            """;

    private final JdbcOperations jdbc;
    private final JacksonEventPayloadCodec codec;
    private final TransactionRunner transactions;

    public JdbcEventStore(
            JdbcOperations jdbc,
            JacksonEventPayloadCodec codec,
            TransactionRunner transactions) {
        this.jdbc = Objects.requireNonNull(jdbc, "jdbc");
        this.codec = Objects.requireNonNull(codec, "codec");
        this.transactions = Objects.requireNonNull(transactions, "transactions");
    }

    @Override
    public List<EventEnvelope> load(UUID aggregateId, int fromVersion) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        if (fromVersion < 0) {
            throw new IllegalArgumentException("fromVersion must not be negative");
        }
        return jdbc.query(LOAD_SQL, (rs, rowNum) -> mapRow(rs), aggregateId, fromVersion);
    }

    @Override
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

        transactions.inTransaction(() -> {
            Integer currentVersion = jdbc.queryForObject(
                    "SELECT COALESCE(MAX(version), 0) FROM events WHERE aggregate_id = ?",
                    Integer.class,
                    aggregateId);
            int expectedVersion = (currentVersion == null ? 0 : currentVersion) + 1;
            for (EventEnvelope event : events) {
                if (event.version() != expectedVersion) {
                    throw new EventVersionConflictException(event.aggregateId(), event.version());
                }
                expectedVersion++;
            }

            for (EventEnvelope event : events) {
                try {
                    jdbc.update(
                            INSERT_SQL,
                            aggregateType,
                            event.aggregateId(),
                            event.version(),
                            event.parentId(),
                            event.eventType().value(),
                            codec.encode(event.payload()),
                            OffsetDateTime.ofInstant(event.createdAt(), ZoneOffset.UTC));
                } catch (DuplicateKeyException cause) {
                    throw new EventVersionConflictException(event.aggregateId(), event.version(), cause);
                }
            }
            return null;
        });
    }

    private EventEnvelope mapRow(ResultSet rs) throws SQLException {
        EventType eventType = EventType.of(rs.getString("event_type"));
        DomainEvent payload = codec.decode(eventType, rs.getString("payload"));
        return new EventEnvelope(
                rs.getString("aggregate_type"),
                rs.getObject("aggregate_id", UUID.class),
                rs.getInt("version"),
                rs.getObject("parent_id", UUID.class),
                eventType,
                payload,
                rs.getObject("created_at", OffsetDateTime.class).toInstant());
    }
}
