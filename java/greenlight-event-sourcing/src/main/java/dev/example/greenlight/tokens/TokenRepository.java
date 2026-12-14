package dev.example.greenlight.tokens;

import org.springframework.jdbc.core.JdbcOperations;
import org.springframework.stereotype.Repository;

import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.Objects;

@Repository
public class TokenRepository {

    private final JdbcOperations jdbc;

    public TokenRepository(JdbcOperations jdbc) {
        this.jdbc = Objects.requireNonNull(jdbc, "jdbc");
    }

    public void insert(byte[] hash, long userId, String scope, Instant expireAt) {
        jdbc.update(
                "INSERT INTO tokens (hash, user_id, expire_at, scope) VALUES (?, ?, ?, ?)",
                hash,
                userId,
                OffsetDateTime.ofInstant(expireAt, ZoneOffset.UTC),
                scope);
    }

    public void deleteAllForUser(long userId, String scope) {
        jdbc.update("DELETE FROM tokens WHERE user_id = ? AND scope = ?", userId, scope);
    }
}
