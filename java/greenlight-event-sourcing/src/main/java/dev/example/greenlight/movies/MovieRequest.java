package dev.example.greenlight.movies;

import java.util.List;

public record MovieRequest(
        String title,
        Integer year,
        Integer runtime,
        List<String> genres) {
}
