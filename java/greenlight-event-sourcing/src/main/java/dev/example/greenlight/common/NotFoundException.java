package dev.example.greenlight.common;

public class NotFoundException extends RuntimeException {

    public NotFoundException() {
        super("resource not found");
    }
}
