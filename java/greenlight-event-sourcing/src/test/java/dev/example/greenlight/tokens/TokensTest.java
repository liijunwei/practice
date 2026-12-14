package dev.example.greenlight.tokens;

import org.junit.jupiter.api.Test;

import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.util.HexFormat;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

class TokensTest {

    @Test
    void base32MatchesKnownVector() {
        assertEquals("MZXW6YTBOI",
                Tokens.encodeBase32("foobar".getBytes(StandardCharsets.US_ASCII)));
        assertEquals("A".repeat(26), Tokens.encodeBase32(new byte[16]));
    }

    @Test
    void generates26CharacterBase32Token() {
        String token = Tokens.generatePlaintext(new SecureRandom());

        assertEquals(26, token.length());
        assertTrue(token.matches("[A-Z2-7]{26}"));
    }

    @Test
    void hashesWithSha256() {
        assertEquals(
                "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
                HexFormat.of().formatHex(Tokens.sha256("abc")));
    }

    @Test
    void validatesPlaintextShape() {
        assertFalse(Tokens.isValidPlaintext(null));
        assertFalse(Tokens.isValidPlaintext("short"));
        assertTrue(Tokens.isValidPlaintext("A".repeat(26)));
    }
}
