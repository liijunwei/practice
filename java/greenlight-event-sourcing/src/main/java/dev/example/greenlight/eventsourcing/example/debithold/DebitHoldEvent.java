package dev.example.greenlight.eventsourcing.example.debithold;

import dev.example.greenlight.eventsourcing.DomainEvent;

public sealed interface DebitHoldEvent extends DomainEvent
        permits DebitHoldCreated, DebitHoldReturned, DebitHoldReleased {
}
