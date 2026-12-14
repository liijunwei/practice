package dev.example.greenlight.eventsourcing.example.account;

import dev.example.greenlight.eventsourcing.DomainEvent;
import dev.example.greenlight.eventsourcing.EventType;

import java.math.BigDecimal;
import java.util.Objects;

public record AccountCreated(BigDecimal initialBalance) implements AccountEvent {

    public static final EventType EVENT_TYPE = EventType.of("account.created");

    public AccountCreated {
        Objects.requireNonNull(initialBalance, "initialBalance");
        if (initialBalance.signum() < 0) {
            throw new IllegalArgumentException("initialBalance must not be negative");
        }
    }

    @Override
    public EventType eventType() {
        return EVENT_TYPE;
    }
}
