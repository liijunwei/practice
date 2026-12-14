package dev.example.account.web;

import dev.example.account.AccountView;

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

    public static AccountResponse from(AccountView account) {
        return new AccountResponse(
                account.id(),
                account.balance(),
                account.available(),
                account.pending(),
                account.version(),
                account.createdAt(),
                account.updatedAt());
    }
}
