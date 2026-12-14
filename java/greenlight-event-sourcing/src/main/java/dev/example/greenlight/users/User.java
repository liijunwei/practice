package dev.example.greenlight.users;

import java.time.Instant;
import java.util.Objects;

public record User(
        long id,
        String name,
        String email,
        byte[] passwordHash,
        UserStatus status,
        int version,
        Instant createdAt,
        Instant updatedAt) {

    public User {
        Objects.requireNonNull(name, "name");
        Objects.requireNonNull(email, "email");
        Objects.requireNonNull(passwordHash, "passwordHash");
        Objects.requireNonNull(status, "status");
        Objects.requireNonNull(createdAt, "createdAt");
        Objects.requireNonNull(updatedAt, "updatedAt");
    }

    public User withStatus(UserStatus newStatus) {
        return new User(id, name, email, passwordHash, newStatus, version, createdAt, updatedAt);
    }
}
