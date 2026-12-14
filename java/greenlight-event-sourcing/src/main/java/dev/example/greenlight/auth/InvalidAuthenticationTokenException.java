package dev.example.greenlight.auth;

public class InvalidAuthenticationTokenException extends RuntimeException {

    public InvalidAuthenticationTokenException() {
        super("invalid or missing authentication token");
    }
}
