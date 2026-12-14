package dev.example.eventsourcing.exception;

public class EventSerializationException extends EventSourcingException {

    public EventSerializationException(String message, Throwable cause) {
        super(message, cause);
    }
}
