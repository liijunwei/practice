package dev.example.greenlight.eventsourcing;

import java.util.Objects;

/**
 * One allowed edge of an aggregate's state machine.
 */
public record Transition<S>(S fromState, S toState, EventType eventType) {

    public Transition {
        Objects.requireNonNull(fromState, "fromState");
        Objects.requireNonNull(toState, "toState");
        Objects.requireNonNull(eventType, "eventType");
    }
}
