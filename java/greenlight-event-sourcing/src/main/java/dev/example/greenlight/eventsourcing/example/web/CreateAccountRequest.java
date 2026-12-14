package dev.example.greenlight.eventsourcing.example.web;

import java.math.BigDecimal;

public record CreateAccountRequest(BigDecimal initialBalance) {
}
