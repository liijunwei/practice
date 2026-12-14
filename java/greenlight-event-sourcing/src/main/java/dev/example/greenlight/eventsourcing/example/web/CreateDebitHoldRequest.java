package dev.example.greenlight.eventsourcing.example.web;

import java.math.BigDecimal;
import java.util.UUID;

public record CreateDebitHoldRequest(UUID accountId, BigDecimal amount) {
}
