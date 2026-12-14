package dev.example.greenlight.auth;

public class InactiveAccountException extends RuntimeException {

    public InactiveAccountException() {
        super("your user account must be activated to access this resource");
    }
}
