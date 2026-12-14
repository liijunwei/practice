package dev.example.eventsourcing;

public class EventSerializationException extends EventSourcingException {

    public EventSerializationException(String message, Throwable cause) {
        super(message, cause);
    }
}
