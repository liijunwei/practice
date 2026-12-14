package dev.example.greenlight.common;

public class StaleObjectException extends RuntimeException {

    public StaleObjectException() {
        super("stale object");
    }
}
