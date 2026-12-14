package dev.example.greenlight.movies;

import dev.example.greenlight.common.ValidationException;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class MovieValidatorTest {

    @Test
    void acceptsValidMovie() {
        assertDoesNotThrow(() -> MovieValidator.validate(
                new MovieRequest("The Matrix", 1999, 136, List.of("sci-fi", "action")), 2026));
    }

    @Test
    void rejectsMissingAndInvalidFields() {
        ValidationException error = assertThrows(ValidationException.class,
                () -> MovieValidator.validate(
                        new MovieRequest("", 1800, 0, List.of()), 2026));

        assertEquals("must be provided", error.errors().get("title"));
        assertEquals("must be greater than 1888", error.errors().get("year"));
        assertEquals("must be a positive integer", error.errors().get("runtime"));
        assertEquals("must contain at least 1 genre", error.errors().get("genres"));
    }

    @Test
    void rejectsDuplicateGenresAndFutureYear() {
        ValidationException error = assertThrows(ValidationException.class,
                () -> MovieValidator.validate(
                        new MovieRequest("Movie", 2027, 120, List.of("drama", "drama")), 2026));

        assertEquals("must not be in the future", error.errors().get("year"));
        assertEquals("must not contain duplicate values", error.errors().get("genres"));
    }
}
