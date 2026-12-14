package dev.example.account.persistence;

import java.math.BigDecimal;

public record AccountRow(
        String id,
        BigDecimal balance,
        BigDecimal available,
        BigDecimal pending,
        Long ctime,
        Long utime,
        Integer version) {
}
