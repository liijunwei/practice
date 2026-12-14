package dev.example.eventsourcing.mybatis;

/**
 * MyBatis row model for the {@code events} table. UUIDs are represented as
 * strings to keep the JDBC boundary explicit.
 */
public record EventRow(
        String aggregateType,
        String aggregateId,
        Integer version,
        String parentId,
        String eventType,
        String payload,
        Long ctime) {
}
