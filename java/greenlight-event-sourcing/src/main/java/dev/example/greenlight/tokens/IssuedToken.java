package dev.example.greenlight.tokens;

import java.time.Instant;

public record IssuedToken(String token, Instant expireAt) {
}
