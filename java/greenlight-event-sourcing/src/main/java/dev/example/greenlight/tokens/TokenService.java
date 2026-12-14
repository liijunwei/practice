package dev.example.greenlight.tokens;

import org.springframework.dao.DuplicateKeyException;
import org.springframework.stereotype.Service;

import java.security.SecureRandom;
import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.util.Objects;

@Service
public final class TokenService {

    private static final int GENERATION_ATTEMPTS = 3;

    private final TokenRepository tokens;
    private final Clock clock;
    private final SecureRandom random;

    public TokenService(TokenRepository tokens, Clock clock) {
        this.tokens = Objects.requireNonNull(tokens, "tokens");
        this.clock = Objects.requireNonNull(clock, "clock");
        this.random = new SecureRandom();
    }

    public IssuedToken create(long userId, Duration ttl, String scope) {
        for (int attempt = 0; attempt < GENERATION_ATTEMPTS; attempt++) {
            String plaintext = Tokens.generatePlaintext(random);
            Instant expireAt = Instant.now(clock).plus(ttl);
            try {
                tokens.insert(Tokens.sha256(plaintext), userId, scope, expireAt);
                return new IssuedToken(plaintext, expireAt);
            } catch (DuplicateKeyException ignored) {
                // A 128-bit random token collided; try again.
            }
        }
        throw new IllegalStateException("failed to generate a unique token");
    }

    public void deleteAllForUser(long userId, String scope) {
        tokens.deleteAllForUser(userId, scope);
    }
}
