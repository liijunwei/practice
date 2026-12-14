package dev.example.greenlight.eventsourcing.inmemory;

import dev.example.greenlight.eventsourcing.EventEnvelope;
import dev.example.greenlight.eventsourcing.EventStore;
import dev.example.greenlight.eventsourcing.EventVersionConflictException;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.UUID;

/**
 * Non-durable event store with the same optimistic-concurrency contract as the
 * JDBC implementation. Useful for unit tests and for trying aggregates
 * without a database.
 */
public final class InMemoryEventStore implements EventStore {

    private final Map<UUID, List<EventEnvelope>> streams = new HashMap<>();

    @Override
    public synchronized List<EventEnvelope> load(UUID aggregateId, int fromVersion) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        if (fromVersion < 0) {
            throw new IllegalArgumentException("fromVersion must not be negative");
        }
        List<EventEnvelope> stream = streams.get(aggregateId);
        if (stream == null) {
            return List.of();
        }
        return stream.stream()
                .filter(event -> event.version() >= fromVersion)
                .toList();
    }

    @Override
    public synchronized void append(String aggregateType, List<EventEnvelope> events) {
        Objects.requireNonNull(aggregateType, "aggregateType");
        Objects.requireNonNull(events, "events");
        if (events.isEmpty()) {
            return;
        }

        UUID aggregateId = events.get(0).aggregateId();
        int expectedVersion = streams.getOrDefault(aggregateId, List.of()).size() + 1;
        for (EventEnvelope event : events) {
            if (!aggregateId.equals(event.aggregateId())) {
                throw new IllegalArgumentException("all events in an append must belong to one aggregate");
            }
            if (!aggregateType.equals(event.aggregateType())) {
                throw new IllegalArgumentException(
                        "aggregate type " + aggregateType + " does not match event type " + event.aggregateType());
            }
            if (event.version() != expectedVersion) {
                throw new EventVersionConflictException(aggregateId, event.version());
            }
            expectedVersion++;
        }

        List<EventEnvelope> stream = streams.computeIfAbsent(aggregateId, ignored -> new ArrayList<>());
        stream.addAll(events);
    }

    /**
     * Number of events across all streams. Intended for tests.
     */
    public synchronized long size() {
        return streams.values().stream().mapToLong(List::size).sum();
    }
}
