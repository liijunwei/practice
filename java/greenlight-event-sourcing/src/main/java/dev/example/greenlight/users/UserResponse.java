package dev.example.greenlight.users;

import java.time.Instant;

public record UserResponse(
        long id,
        String name,
        String email,
        String status,
        int version,
        Instant createdAt,
        Instant updatedAt) {

    public static UserResponse from(User user) {
        return new UserResponse(
                user.id(),
                user.name(),
                user.email(),
                user.status().value(),
                user.version(),
                user.createdAt(),
                user.updatedAt());
    }
}
