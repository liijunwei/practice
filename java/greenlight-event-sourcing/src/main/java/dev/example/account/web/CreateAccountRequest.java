package dev.example.account.web;

import java.math.BigDecimal;

public record CreateAccountRequest(BigDecimal initialBalance) {
}
