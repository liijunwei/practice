package dev.example.eventsourcing.exception;

import dev.example.eventsourcing.EventType;

import java.util.Objects;

public class EventNotRegisteredException extends EventSourcingException {

    private final EventType eventType;

    public EventNotRegisteredException(EventType eventType) {
        super("event not registered: " + Objects.requireNonNull(eventType, "eventType"));
        this.eventType = eventType;
    }

    public EventType eventType() {
        return eventType;
    }
}
