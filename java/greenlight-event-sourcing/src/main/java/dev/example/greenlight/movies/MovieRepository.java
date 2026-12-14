package dev.example.greenlight.movies;

import org.springframework.jdbc.core.JdbcOperations;
import org.springframework.stereotype.Repository;

import java.sql.Array;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.Objects;
import java.util.Optional;

@Repository
public class MovieRepository {

    private static final String COLUMNS =
            "id, created_at, title, year, runtime, genres, version";

    private static final String INSERT_SQL = """
            INSERT INTO movies (title, year, runtime, genres)
            VALUES (?, ?, ?, ?)
            RETURNING id, created_at, title, year, runtime, genres, version
            """;

    private static final String UPDATE_SQL = """
            UPDATE movies
            SET title = ?, year = ?, runtime = ?, genres = ?,
                version = version + 1, updated_at = now()
            WHERE id = ? AND version = ?
            RETURNING id, created_at, title, year, runtime, genres, version
            """;

    private final JdbcOperations jdbc;

    public MovieRepository(JdbcOperations jdbc) {
        this.jdbc = Objects.requireNonNull(jdbc, "jdbc");
    }

    public Movie insert(String title, int year, int runtime, List<String> genres) {
        return jdbc.query(connection -> {
            PreparedStatement ps = connection.prepareStatement(INSERT_SQL);
            ps.setString(1, title);
            ps.setInt(2, year);
            ps.setInt(3, runtime);
            ps.setArray(4, connection.createArrayOf("text", genres.toArray(String[]::new)));
            return ps;
        }, rs -> {
            if (!rs.next()) {
                throw new IllegalStateException("insert did not return a movie");
            }
            return mapMovie(rs);
        });
    }

    public Optional<Movie> findById(long id) {
        return jdbc.query("SELECT " + COLUMNS + " FROM movies WHERE id = ?",
                        (rs, rowNum) -> mapMovie(rs), id)
                .stream()
                .findFirst();
    }

    public MoviePage search(MovieFilters filters) {
        QueryParts query = queryParts(filters);

        Long total = jdbc.queryForObject(
                "SELECT count(*) FROM movies" + query.where(),
                Long.class,
                query.parameters().toArray());
        long totalRecords = total == null ? 0 : total;
        if (totalRecords == 0) {
            return new MoviePage(List.of(), PageMetadata.empty());
        }

        List<Object> parameters = new ArrayList<>(query.parameters());
        parameters.add(filters.pageSize());
        parameters.add(filters.offset());

        String sql = "SELECT " + COLUMNS + " FROM movies" + query.where()
                + " ORDER BY " + filters.sortColumn() + " " + filters.sortDirection()
                + " LIMIT ? OFFSET ?";
        List<Movie> movies = jdbc.query(sql, (rs, rowNum) -> mapMovie(rs), parameters.toArray());
        return new MoviePage(movies, PageMetadata.of(totalRecords, filters.page(), filters.pageSize()));
    }

    /**
     * @return the updated movie, or empty when no row matched the id/version
     */
    public Optional<Movie> update(
            long id, int expectedVersion, String title, int year, int runtime, List<String> genres) {
        return jdbc.query(connection -> {
            PreparedStatement ps = connection.prepareStatement(UPDATE_SQL);
            ps.setString(1, title);
            ps.setInt(2, year);
            ps.setInt(3, runtime);
            ps.setArray(4, connection.createArrayOf("text", genres.toArray(String[]::new)));
            ps.setLong(5, id);
            ps.setInt(6, expectedVersion);
            return ps;
        }, rs -> {
            if (!rs.next()) {
                return Optional.empty();
            }
            return Optional.of(mapMovie(rs));
        });
    }

    public int delete(long id) {
        return jdbc.update("DELETE FROM movies WHERE id = ?", id);
    }

    private static QueryParts queryParts(MovieFilters filters) {
        StringBuilder where = new StringBuilder(" WHERE true");
        List<Object> parameters = new ArrayList<>();

        if (filters.title() != null && !filters.title().isBlank()) {
            where.append(" AND title ILIKE ?");
            parameters.add("%" + filters.title() + "%");
        }
        if (!filters.genres().isEmpty()) {
            where.append(" AND genres && ARRAY[");
            for (int i = 0; i < filters.genres().size(); i++) {
                if (i > 0) {
                    where.append(", ");
                }
                where.append("?");
            }
            where.append("]::text[]");
            parameters.addAll(filters.genres());
        }
        return new QueryParts(where.toString(), parameters);
    }

    private static Movie mapMovie(ResultSet rs) throws SQLException {
        Instant createdAt = rs.getObject("created_at", OffsetDateTime.class).toInstant();
        return new Movie(
                rs.getLong("id"),
                createdAt,
                rs.getString("title"),
                rs.getInt("year"),
                rs.getInt("runtime"),
                genres(rs.getArray("genres")),
                rs.getInt("version"));
    }

    private static List<String> genres(Array array) throws SQLException {
        if (array == null) {
            return List.of();
        }
        Object value = array.getArray();
        if (value instanceof String[] strings) {
            return Arrays.asList(strings);
        }
        if (value instanceof Object[] objects) {
            return Arrays.stream(objects).map(String::valueOf).toList();
        }
        return List.of();
    }

    private record QueryParts(String where, List<Object> parameters) {
    }
}
