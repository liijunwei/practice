package dev.example.greenlight.eventsourcing.example.web;

import dev.example.greenlight.eventsourcing.example.account.Account;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

public record AccountResponse(
        UUID id,
        BigDecimal balance,
        BigDecimal available,
        BigDecimal pending,
        int version,
        Instant createdAt,
        Instant updatedAt) {

    public static AccountResponse from(Account account) {
        return new AccountResponse(
                account.aggregateId(),
                account.balance(),
                account.available(),
                account.pending(),
                account.version(),
                account.createdAt(),
                account.updatedAt());
    }
}
