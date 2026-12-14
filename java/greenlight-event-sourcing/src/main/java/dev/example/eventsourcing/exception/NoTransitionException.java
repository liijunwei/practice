package dev.example.eventsourcing.exception;

import dev.example.eventsourcing.EventType;

import java.util.Objects;

public class NoTransitionException extends EventSourcingException {

    private final Object state;
    private final EventType eventType;

    public NoTransitionException(Object state, EventType eventType) {
        super("no valid transition: state " + state + ", event " + Objects.requireNonNull(eventType, "eventType"));
        this.state = state;
        this.eventType = eventType;
    }

    public Object state() {
        return state;
    }

    public EventType eventType() {
        return eventType;
    }
}
