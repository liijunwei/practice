package dev.example.greenlight.eventsourcing;

import java.util.Objects;

/**
 * Stable, language-independent name of a domain event.
 *
 * <p>The name is persisted in the event store and is deliberately decoupled
 * from the Java class name, so events can be renamed/refactored without
 * breaking the stream.</p>
 */
public record EventType(String value) {

    public EventType {
        Objects.requireNonNull(value, "value");
        if (value.isBlank()) {
            throw new IllegalArgumentException("event type must not be blank");
        }
    }

    public static EventType of(String value) {
        return new EventType(value);
    }

    @Override
    public String toString() {
        return value;
    }
}
