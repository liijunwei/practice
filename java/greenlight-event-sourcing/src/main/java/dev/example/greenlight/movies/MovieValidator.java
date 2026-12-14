package dev.example.greenlight.movies;

import dev.example.greenlight.common.Validator;

import java.util.HashSet;
import java.util.List;
import java.util.Set;

public final class MovieValidator {

    private MovieValidator() {
    }

    public static void validate(MovieRequest request, int currentYear) {
        Validator v = new Validator();
        if (request == null) {
            v.check(false, "title", "must be provided");
            v.throwIfInvalid();
        }

        String title = request.title();
        v.check(title != null && !title.isEmpty(), "title", "must be provided");
        v.check(title == null || title.length() <= 500, "title", "must not be more than 500 bytes long");

        Integer year = request.year();
        v.check(year != null, "year", "must be provided");
        v.check(year == null || year >= 1888, "year", "must be greater than 1888");
        v.check(year == null || year <= currentYear, "year", "must not be in the future");

        Integer runtime = request.runtime();
        v.check(runtime != null, "runtime", "must be provided");
        v.check(runtime == null || runtime > 0, "runtime", "must be a positive integer");

        List<String> genres = request.genres();
        v.check(genres != null, "genres", "must be provided");
        if (genres != null) {
            v.check(genres.size() >= 1, "genres", "must contain at least 1 genre");
            v.check(genres.size() <= 5, "genres", "must not contain more than 5 genres");
            Set<String> unique = new HashSet<>();
            boolean hasBlank = false;
            for (String genre : genres) {
                if (genre == null || genre.isBlank()) {
                    hasBlank = true;
                } else {
                    unique.add(genre);
                }
            }
            v.check(!hasBlank, "genres", "must not contain empty values");
            v.check(unique.size() == genres.size(), "genres", "must not contain duplicate values");
        }

        v.throwIfInvalid();
    }
}
