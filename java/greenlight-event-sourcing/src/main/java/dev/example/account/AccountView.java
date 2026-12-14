package dev.example.account;

import dev.example.account.persistence.AccountRow;

import java.math.BigDecimal;
import java.time.Instant;
import java.util.UUID;

/**
 * Read-model view of an account, returned by the accounts projection.
 */
public record AccountView(
        UUID id,
        BigDecimal balance,
        BigDecimal available,
        BigDecimal pending,
        int version,
        Instant createdAt,
        Instant updatedAt) {

    public static AccountView from(AccountRow row) {
        return new AccountView(
                UUID.fromString(row.id()),
                row.balance(),
                row.available(),
                row.pending(),
                row.version(),
                row.createdAt().toInstant(),
                row.updatedAt().toInstant());
    }
}
