package dev.example.account.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

import java.math.BigDecimal;
import java.util.Objects;

public record AccountCreated(BigDecimal initialBalance) implements DomainEvent {

    public static final AccountEventType EVENT_TYPE = AccountEventType.ACCOUNT_CREATED;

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
