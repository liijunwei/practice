package dev.example.account.debithold;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

public record DebitHoldReturned() implements DomainEvent {

    public static final EventType EVENT_TYPE = EventType.of("debit_hold.returned");

    @Override
    public EventType eventType() {
        return EVENT_TYPE;
    }
}
