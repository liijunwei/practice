package dev.example.account.debithold.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

public record DebitHoldReturned() implements DomainEvent {

    @Override
    public EventType eventType() {
        return DebitHoldEventType.DEBIT_HOLD_RETURNED;
    }
}
