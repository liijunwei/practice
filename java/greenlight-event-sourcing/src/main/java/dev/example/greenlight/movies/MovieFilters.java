package dev.example.greenlight.movies;

import dev.example.greenlight.common.Validator;

import java.util.List;

public record MovieFilters(
        String title,
        List<String> genres,
        int page,
        int pageSize,
        String sort) {

    public static final List<String> SORT_SAFELIST = List.of(
            "id", "title", "year", "runtime",
            "-id", "-title", "-year", "-runtime");

    public MovieFilters {
        genres = genres == null ? List.of() : List.copyOf(genres);
    }

    public void validate() {
        Validator v = new Validator();
        v.check(page > 0, "page", "must be greater than zero");
        v.check(page <= 10_000_000, "page", "must be a maximum of 10 million");
        v.check(pageSize > 0, "page_size", "must be greater than zero");
        v.check(pageSize <= 100, "page_size", "must be a maximum of 100");
        v.check(SORT_SAFELIST.contains(sort), "sort", "invalid sort value");
        v.throwIfInvalid();
    }

    public String sortColumn() {
        return sort.startsWith("-") ? sort.substring(1) : sort;
    }

    public String sortDirection() {
        return sort.startsWith("-") ? "DESC" : "ASC";
    }

    public long offset() {
        return (long) (page - 1) * pageSize;
    }
}
