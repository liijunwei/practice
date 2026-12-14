package dev.example.greenlight.eventsourcing.example.web;

import dev.example.greenlight.eventsourcing.example.debithold.DebitHold;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

public record DebitHoldResponse(
        UUID id,
        UUID accountId,
        BigDecimal amount,
        String status,
        int version,
        Instant createdAt,
        Instant updatedAt) {

    public static DebitHoldResponse from(DebitHold hold) {
        return new DebitHoldResponse(
                hold.aggregateId(),
                hold.accountId(),
                hold.amount(),
                hold.status().name().toLowerCase(),
                hold.version(),
                hold.createdAt(),
                hold.updatedAt());
    }
}
