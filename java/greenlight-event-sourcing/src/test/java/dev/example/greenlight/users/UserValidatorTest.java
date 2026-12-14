package dev.example.greenlight.users;

import dev.example.greenlight.common.ValidationException;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class UserValidatorTest {

    @Test
    void acceptsValidRegistration() {
        assertDoesNotThrow(() -> UserValidator.validateRegistration(
                new RegisterUserRequest("Test User", "test@example.com", "pa55word")));
    }

    @Test
    void rejectsInvalidEmailAndShortPassword() {
        ValidationException error = assertThrows(ValidationException.class,
                () -> UserValidator.validateRegistration(
                        new RegisterUserRequest("Test User", "not-an-email", "short")));

        assertEquals("must be a valid email address", error.errors().get("email"));
        assertEquals("length must >= 8", error.errors().get("password"));
    }

    @Test
    void rejectsPasswordLongerThanBcryptLimit() {
        ValidationException error = assertThrows(ValidationException.class,
                () -> UserValidator.validateRegistration(
                        new RegisterUserRequest("Test User", "test@example.com", "a".repeat(73))));

        assertEquals("length must <= 72", error.errors().get("password"));
    }

    @Test
    void requiresName() {
        ValidationException error = assertThrows(ValidationException.class,
                () -> UserValidator.validateRegistration(
                        new RegisterUserRequest("", "test@example.com", "pa55word")));

        assertEquals("must present", error.errors().get("name"));
    }
}
