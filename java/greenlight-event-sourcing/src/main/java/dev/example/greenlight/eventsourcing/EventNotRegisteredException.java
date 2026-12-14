package dev.example.greenlight.eventsourcing;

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
