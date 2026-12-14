package dev.example.greenlight.eventsourcing;

public class EventSerializationException extends EventSourcingException {

    public EventSerializationException(String message, Throwable cause) {
        super(message, cause);
    }
}
