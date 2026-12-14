package dev.example.account;

import dev.example.eventsourcing.DomainEvent;

/**
 * Sealed event hierarchy of the account aggregate. Sealing gives the compiler
 * and reviewers confidence that every event belonging to this stream is
 * listed here.
 */
public sealed interface AccountEvent extends DomainEvent permits AccountCreated, BalanceChanged {
}
