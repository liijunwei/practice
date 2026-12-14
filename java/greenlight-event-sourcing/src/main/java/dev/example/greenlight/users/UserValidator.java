package dev.example.greenlight.users;

import dev.example.greenlight.common.Validator;

import java.nio.charset.StandardCharsets;
import java.util.regex.Pattern;

public final class UserValidator {

    private static final Pattern EMAIL_PATTERN =
            Pattern.compile("^[\\w.-]+@[a-zA-Z\\d.-]+\\.[a-zA-Z]{2,}$");

    private UserValidator() {
    }

    public static void validateRegistration(RegisterUserRequest request) {
        Validator v = new Validator();
        if (request == null) {
            v.check(false, "name", "must present");
            v.throwIfInvalid();
        }

        v.check(request.name() != null && !request.name().isEmpty(), "name", "must present");
        v.check(request.name() == null || request.name().length() < 500, "name", "length must <500");
        validateEmail(v, request.email());
        validatePassword(v, request.password());
        v.throwIfInvalid();
    }

    public static void validateAuthentication(AuthenticationRequest request) {
        Validator v = new Validator();
        if (request == null) {
            v.check(false, "email", "must present");
            v.throwIfInvalid();
        }

        validateEmail(v, request.email());
        validatePassword(v, request.password());
        v.throwIfInvalid();
    }

    private static void validateEmail(Validator v, String email) {
        v.check(email != null && !email.isEmpty(), "email", "must present");
        v.check(email == null || EMAIL_PATTERN.matcher(email).matches(),
                "email", "must be a valid email address");
    }

    private static void validatePassword(Validator v, String password) {
        v.check(password != null && !password.isEmpty(), "password", "must present");
        if (password != null) {
            int byteLength = password.getBytes(StandardCharsets.UTF_8).length;
            v.check(byteLength >= 8, "password", "length must >= 8");
            v.check(byteLength <= 72, "password", "length must <= 72");
        }
    }
}
