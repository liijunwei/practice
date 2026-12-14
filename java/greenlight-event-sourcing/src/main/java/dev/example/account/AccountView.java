package dev.example.account;

import dev.example.account.persistence.AccountRow;

import java.math.BigDecimal;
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
        long ctime,
        long utime) {

    public static AccountView from(AccountRow row) {
        return new AccountView(
                UUID.fromString(row.id()),
                row.balance(),
                row.available(),
                row.pending(),
                row.version(),
                row.ctime(),
                row.utime());
    }
}
