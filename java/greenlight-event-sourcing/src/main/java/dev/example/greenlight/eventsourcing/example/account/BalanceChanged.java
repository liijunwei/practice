package dev.example.greenlight.eventsourcing.example.account;

import dev.example.greenlight.eventsourcing.EventType;

import java.math.BigDecimal;
import java.util.Objects;

public record BalanceChanged(BigDecimal availableDelta, BigDecimal pendingDelta) implements AccountEvent {

    public static final EventType EVENT_TYPE = EventType.of("account.balance_changed");

    public BalanceChanged {
        Objects.requireNonNull(availableDelta, "availableDelta");
        Objects.requireNonNull(pendingDelta, "pendingDelta");
    }

    @Override
    public EventType eventType() {
        return EVENT_TYPE;
    }
}
