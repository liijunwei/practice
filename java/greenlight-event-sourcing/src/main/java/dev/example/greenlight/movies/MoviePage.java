package dev.example.greenlight.movies;

import java.util.List;

public record MoviePage(List<Movie> movies, PageMetadata metadata) {

    public MoviePage {
        movies = List.copyOf(movies);
    }
}
