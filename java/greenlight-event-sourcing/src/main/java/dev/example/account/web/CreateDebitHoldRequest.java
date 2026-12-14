package dev.example.account.web;

import java.math.BigDecimal;
import java.util.UUID;

public record CreateDebitHoldRequest(UUID accountId, BigDecimal amount) {
}
