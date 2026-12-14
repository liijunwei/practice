package dev.example.account.debithold;

import dev.example.eventsourcing.DomainEvent;

public sealed interface DebitHoldEvent extends DomainEvent
        permits DebitHoldCreated, DebitHoldReturned, DebitHoldReleased {
}
