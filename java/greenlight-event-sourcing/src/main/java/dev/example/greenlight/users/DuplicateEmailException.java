package dev.example.greenlight.users;

public class DuplicateEmailException extends RuntimeException {

    public DuplicateEmailException(Throwable cause) {
        super("email already taken", cause);
    }
}
