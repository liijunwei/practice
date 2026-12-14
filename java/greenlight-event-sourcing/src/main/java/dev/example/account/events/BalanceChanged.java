package dev.example.account.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

import java.math.BigDecimal;
import java.util.Objects;

public record BalanceChanged(BigDecimal availableDelta, BigDecimal pendingDelta) implements DomainEvent {

    public BalanceChanged {
        Objects.requireNonNull(availableDelta, "availableDelta");
        Objects.requireNonNull(pendingDelta, "pendingDelta");
    }

    @Override
    public EventType eventType() {
        return AccountEventType.BALANCE_CHANGED;
    }
}
