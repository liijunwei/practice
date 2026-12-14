package dev.example.greenlight.movies;

import dev.example.greenlight.common.NotFoundException;
import dev.example.greenlight.common.StaleObjectException;
import org.springframework.stereotype.Service;

import java.time.Clock;
import java.time.LocalDate;
import java.util.Objects;

@Service
public final class MovieService {

    private final MovieRepository movies;
    private final Clock clock;

    public MovieService(MovieRepository movies, Clock clock) {
        this.movies = Objects.requireNonNull(movies, "movies");
        this.clock = Objects.requireNonNull(clock, "clock");
    }

    public Movie create(MovieRequest request) {
        validate(request);
        return movies.insert(request.title(), request.year(), request.runtime(), request.genres());
    }

    public Movie get(long id) {
        return movies.findById(id).orElseThrow(NotFoundException::new);
    }

    public Movie update(long id, MovieRequest request) {
        Movie existing = movies.findById(id).orElseThrow(NotFoundException::new);
        validate(request);
        return movies.update(id, existing.version(), request.title(), request.year(), request.runtime(),
                        request.genres())
                .orElseThrow(StaleObjectException::new);
    }

    public void delete(long id) {
        if (movies.delete(id) == 0) {
            throw new NotFoundException();
        }
    }

    public MoviePage list(MovieFilters filters) {
        filters.validate();
        return movies.search(filters);
    }

    private void validate(MovieRequest request) {
        MovieValidator.validate(request, LocalDate.now(clock).getYear());
    }
}
