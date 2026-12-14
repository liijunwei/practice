package dev.example.greenlight.movies;

import dev.example.greenlight.permissions.Permissions;
import dev.example.greenlight.permissions.RequirePermission;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.DeleteMapping;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

import java.net.URI;
import java.util.List;
import java.util.Map;

@RestController
@RequestMapping("/v1/movies")
public class MovieController {

    private final MovieService movies;

    public MovieController(MovieService movies) {
        this.movies = movies;
    }

    @PostMapping
    @RequirePermission(Permissions.MOVIES_WRITE)
    public ResponseEntity<Map<String, Object>> create(@RequestBody MovieRequest request) {
        Movie movie = movies.create(request);
        return ResponseEntity
                .created(URI.create("/v1/movies/" + movie.id()))
                .body(Map.of("movie", movie));
    }

    @GetMapping
    @RequirePermission(Permissions.MOVIES_READ)
    public Map<String, Object> list(
            @RequestParam(required = false) String title,
            @RequestParam(required = false) List<String> genres,
            @RequestParam(defaultValue = "1") int page,
            @RequestParam(name = "page_size", defaultValue = "20") int pageSize,
            @RequestParam(defaultValue = "id") String sort) {
        MoviePage result = movies.list(new MovieFilters(title, genres, page, pageSize, sort));
        return Map.of("movies", result.movies(), "metadata", result.metadata());
    }

    @GetMapping("/{id}")
    @RequirePermission(Permissions.MOVIES_READ)
    public Map<String, Object> get(@PathVariable long id) {
        return Map.of("movie", movies.get(id));
    }

    @PutMapping("/{id}")
    @RequirePermission(Permissions.MOVIES_WRITE)
    public Map<String, Object> update(@PathVariable long id, @RequestBody MovieRequest request) {
        return Map.of("movie", movies.update(id, request));
    }

    @DeleteMapping("/{id}")
    @RequirePermission(Permissions.MOVIES_WRITE)
    public Map<String, Object> delete(@PathVariable long id) {
        movies.delete(id);
        return Map.of("movie", "movie deleted");
    }
}
