package dev.example.eventsourcing.exception;

import java.util.Objects;

public class EventNotRegisteredException extends EventSourcingException {

    private final String code;

    public EventNotRegisteredException(String code) {
        super("event not registered: " + Objects.requireNonNull(code, "code"));
        this.code = code;
    }

    public String code() {
        return code;
    }
}
