package dev.example.greenlight.eventsourcing;

/**
 * A domain fact. Implementations should be immutable (ideally records) and
 * carry everything needed to apply the fact to an aggregate.
 */
public interface DomainEvent {

    EventType eventType();
}
