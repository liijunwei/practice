package dev.example.greenlight.auth;

public class AuthenticationRequiredException extends RuntimeException {

    public AuthenticationRequiredException() {
        super("you must be authenticated to access this resource");
    }
}
