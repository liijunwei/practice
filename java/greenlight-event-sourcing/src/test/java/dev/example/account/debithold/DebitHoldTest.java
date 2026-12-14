package dev.example.account.debithold;

import dev.example.eventsourcing.exception.NoTransitionException;
import org.junit.jupiter.api.Test;

import java.math.BigDecimal;
import java.time.Clock;
import java.time.Instant;
import java.time.ZoneOffset;
import java.util.UUID;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

class DebitHoldTest {

    private static final Clock CLOCK = Clock.fixed(
            Instant.parse("2026-01-02T03:04:05Z"), ZoneOffset.UTC);

    @Test
    void followsDeclaredTransitionsAndRejectsInvalidOnes() {
        DebitHold hold = DebitHold.create(
                UUID.randomUUID(), UUID.randomUUID(), new BigDecimal("30"), CLOCK);

        assertEquals(DebitHoldStatus.CREATED, hold.status());

        hold.returnHold();

        assertEquals(DebitHoldStatus.RETURNED, hold.status());
        assertEquals(2, hold.version());
        assertThrows(NoTransitionException.class, hold::releaseHold);
        assertEquals(DebitHoldStatus.RETURNED, hold.status());
        assertEquals(2, hold.version());
    }
}
