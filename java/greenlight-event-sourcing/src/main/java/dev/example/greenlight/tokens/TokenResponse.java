package dev.example.greenlight.tokens;

import java.time.Instant;

public record TokenResponse(String token, Instant expireAt) {

    public static TokenResponse from(IssuedToken token) {
        return new TokenResponse(token.token(), token.expireAt());
    }
}
