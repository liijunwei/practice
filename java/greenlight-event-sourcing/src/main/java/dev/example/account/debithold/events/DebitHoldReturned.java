package dev.example.account.debithold.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

public record DebitHoldReturned() implements DomainEvent {

    public static final DebitHoldEventType EVENT_TYPE = DebitHoldEventType.DEBIT_HOLD_RETURNED;

    @Override
    public EventType eventType() {
        return EVENT_TYPE;
    }
}
