package dev.example.account.debithold.events;

import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventType;

public record DebitHoldReleased() implements DomainEvent {

    public static final EventType EVENT_TYPE = EventType.of("debit_hold.released");

    @Override
    public EventType eventType() {
        return EVENT_TYPE;
    }
}
