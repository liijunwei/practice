package dev.example.greenlight.auth;

public class InvalidCredentialsException extends RuntimeException {

    public InvalidCredentialsException() {
        super("invalid authentication credentials");
    }
}
