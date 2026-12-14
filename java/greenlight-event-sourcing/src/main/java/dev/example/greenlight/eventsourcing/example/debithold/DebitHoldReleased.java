package dev.example.greenlight.eventsourcing.example.debithold;

import dev.example.greenlight.eventsourcing.EventType;

public record DebitHoldReleased() implements DebitHoldEvent {

    public static final EventType EVENT_TYPE = EventType.of("debit_hold.released");

    @Override
    public EventType eventType() {
        return EVENT_TYPE;
    }
}
