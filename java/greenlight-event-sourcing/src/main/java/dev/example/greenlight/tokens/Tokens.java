package dev.example.greenlight.tokens;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.security.SecureRandom;

/**
 * Plaintext token generation and hashing, ported from the Go greenlight
 * tokens package. Tokens are 16 random bytes encoded as 26 characters of
 * unpadded RFC 4648 base32; only their SHA-256 hash is persisted.
 */
public final class Tokens {

    public static final String SCOPE_ACTIVATION = "activation";
    public static final String SCOPE_AUTHENTICATION = "authentication";

    public static final int RAW_BYTES = 16;
    public static final int PLAINTEXT_LENGTH = 26;

    private static final String BASE32_ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";

    private Tokens() {
    }

    public static String generatePlaintext(SecureRandom random) {
        byte[] raw = new byte[RAW_BYTES];
        random.nextBytes(raw);
        return encodeBase32(raw);
    }

    static String encodeBase32(byte[] data) {
        StringBuilder result = new StringBuilder((data.length * 8 + 4) / 5);
        long buffer = 0;
        int bits = 0;
        for (byte b : data) {
            buffer = (buffer << 8) | (b & 0xff);
            bits += 8;
            while (bits >= 5) {
                bits -= 5;
                result.append(BASE32_ALPHABET.charAt((int) ((buffer >> bits) & 31)));
            }
        }
        if (bits > 0) {
            result.append(BASE32_ALPHABET.charAt((int) ((buffer << (5 - bits)) & 31)));
        }
        return result.toString();
    }

    public static byte[] sha256(String plaintext) {
        try {
            return MessageDigest.getInstance("SHA-256")
                    .digest(plaintext.getBytes(StandardCharsets.UTF_8));
        } catch (NoSuchAlgorithmException cause) {
            throw new IllegalStateException("SHA-256 is not available", cause);
        }
    }

    public static boolean isValidPlaintext(String token) {
        return token != null && token.length() == PLAINTEXT_LENGTH;
    }
}
