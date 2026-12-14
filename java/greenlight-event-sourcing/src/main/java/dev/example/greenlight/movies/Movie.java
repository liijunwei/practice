package dev.example.greenlight.movies;

import com.fasterxml.jackson.annotation.JsonIgnore;

import java.time.Instant;
import java.util.List;
import java.util.Objects;

public record Movie(
        long id,
        @JsonIgnore Instant createdAt,
        String title,
        int year,
        int runtime,
        List<String> genres,
        int version) {

    public Movie {
        Objects.requireNonNull(title, "title");
        Objects.requireNonNull(createdAt, "createdAt");
        genres = List.copyOf(Objects.requireNonNull(genres, "genres"));
    }
}
