package dev.example.greenlight.users;

import dev.example.greenlight.common.StaleObjectException;
import dev.example.greenlight.tokens.Tokens;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.dao.EmptyResultDataAccessException;
import org.springframework.jdbc.core.JdbcOperations;
import org.springframework.stereotype.Repository;

import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.util.Objects;
import java.util.Optional;

@Repository
public class UserRepository {

    private static final String COLUMNS =
            "id, name, email, password_hash, status, version, created_at, updated_at";

    private final JdbcOperations jdbc;

    public UserRepository(JdbcOperations jdbc) {
        this.jdbc = Objects.requireNonNull(jdbc, "jdbc");
    }

    public User insert(String name, String email, byte[] passwordHash, UserStatus status) {
        try {
            return jdbc.queryForObject(
                    "INSERT INTO users (name, email, password_hash, status) VALUES (?, ?, ?, ?) "
                            + "RETURNING " + COLUMNS,
                    (rs, rowNum) -> mapUser(rs),
                    name,
                    email,
                    passwordHash,
                    status.value());
        } catch (DuplicateKeyException cause) {
            throw new DuplicateEmailException(cause);
        }
    }

    public Optional<User> findByEmail(String email) {
        return jdbc.query("SELECT " + COLUMNS + " FROM users WHERE email = ?",
                        (rs, rowNum) -> mapUser(rs), email)
                .stream()
                .findFirst();
    }

    public Optional<User> findById(long id) {
        return jdbc.query("SELECT " + COLUMNS + " FROM users WHERE id = ?",
                        (rs, rowNum) -> mapUser(rs), id)
                .stream()
                .findFirst();
    }

    public Optional<User> findByToken(String scope, String plaintextToken) {
        byte[] hash = Tokens.sha256(plaintextToken);
        return jdbc.query(
                        "SELECT u.id, u.name, u.email, u.password_hash, u.status, u.version, "
                                + "u.created_at, u.updated_at "
                                + "FROM users u "
                                + "INNER JOIN tokens t ON u.id = t.user_id "
                                + "WHERE t.hash = ? AND t.scope = ? AND t.expire_at > now()",
                        (rs, rowNum) -> mapUser(rs), hash, scope)
                .stream()
                .findFirst();
    }

    public User update(User user) {
        try {
            return jdbc.queryForObject(
                    "UPDATE users SET name = ?, email = ?, password_hash = ?, status = ?, "
                            + "version = version + 1, updated_at = now() "
                            + "WHERE id = ? AND version = ? "
                            + "RETURNING " + COLUMNS,
                    (rs, rowNum) -> mapUser(rs),
                    user.name(),
                    user.email(),
                    user.passwordHash(),
                    user.status().value(),
                    user.id(),
                    user.version());
        } catch (EmptyResultDataAccessException cause) {
            throw new StaleObjectException();
        } catch (DuplicateKeyException cause) {
            throw new DuplicateEmailException(cause);
        }
    }

    private static User mapUser(ResultSet rs) throws SQLException {
        Instant createdAt = rs.getObject("created_at", OffsetDateTime.class).toInstant();
        Instant updatedAt = rs.getObject("updated_at", OffsetDateTime.class).toInstant();
        return new User(
                rs.getLong("id"),
                rs.getString("name"),
                rs.getString("email"),
                rs.getBytes("password_hash"),
                UserStatus.fromValue(rs.getString("status")),
                rs.getInt("version"),
                createdAt,
                updatedAt);
    }
}
