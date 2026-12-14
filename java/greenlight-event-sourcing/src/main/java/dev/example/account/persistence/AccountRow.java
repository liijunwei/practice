package dev.example.account.persistence;

import java.math.BigDecimal;
import java.time.OffsetDateTime;

public record AccountRow(
        String id,
        BigDecimal balance,
        BigDecimal available,
        BigDecimal pending,
        OffsetDateTime createdAt,
        OffsetDateTime updatedAt,
        Integer version) {
}
