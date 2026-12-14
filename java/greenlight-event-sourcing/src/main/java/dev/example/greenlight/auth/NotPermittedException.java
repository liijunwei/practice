package dev.example.greenlight.auth;

public class NotPermittedException extends RuntimeException {

    public NotPermittedException() {
        super("your user account doesn't have necessary permissions to access this resource");
    }
}
