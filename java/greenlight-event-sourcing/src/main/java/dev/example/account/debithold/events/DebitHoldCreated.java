package dev.example.account.debithold.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

import java.math.BigDecimal;
import java.util.Objects;
import java.util.UUID;

public record DebitHoldCreated(UUID accountId, BigDecimal amount) implements DomainEvent {

    public static final DebitHoldEventType EVENT_TYPE = DebitHoldEventType.DEBIT_HOLD_CREATED;

    public DebitHoldCreated {
        Objects.requireNonNull(accountId, "accountId");
        Objects.requireNonNull(amount, "amount");
        if (amount.signum() <= 0) {
            throw new IllegalArgumentException("amount must be positive");
        }
    }

    @Override
    public EventType eventType() {
        return EVENT_TYPE;
    }
}
