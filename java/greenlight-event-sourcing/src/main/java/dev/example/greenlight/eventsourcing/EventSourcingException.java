package dev.example.greenlight.eventsourcing;

/**
 * Base class for event-sourcing failures. They are unchecked so domain code
 * stays free of infrastructure plumbing; the web layer maps them at the edge.
 */
public class EventSourcingException extends RuntimeException {

    public EventSourcingException(String message) {
        super(message);
    }

    public EventSourcingException(String message, Throwable cause) {
        super(message, cause);
    }
}
