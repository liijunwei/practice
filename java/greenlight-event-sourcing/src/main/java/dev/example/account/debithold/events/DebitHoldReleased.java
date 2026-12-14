package dev.example.account.debithold.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

public record DebitHoldReleased() implements DomainEvent {

    public static final DebitHoldEventType EVENT_TYPE = DebitHoldEventType.DEBIT_HOLD_RELEASED;

    @Override
    public EventType eventType() {
        return EVENT_TYPE;
    }
}
