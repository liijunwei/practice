package dev.example.greenlight.users;

import org.springframework.security.crypto.bcrypt.BCryptPasswordEncoder;
import org.springframework.stereotype.Component;

import java.nio.charset.StandardCharsets;

/**
 * BCrypt with cost 12, matching the Go greenlight implementation. Hashes are
 * persisted as BYTEA, again matching the original schema.
 */
@Component
public final class PasswordHasher {

    private final BCryptPasswordEncoder encoder = new BCryptPasswordEncoder(12);

    public byte[] hash(String plaintext) {
        return encoder.encode(plaintext).getBytes(StandardCharsets.UTF_8);
    }

    public boolean matches(String plaintext, byte[] hash) {
        return encoder.matches(plaintext, new String(hash, StandardCharsets.UTF_8));
    }
}
