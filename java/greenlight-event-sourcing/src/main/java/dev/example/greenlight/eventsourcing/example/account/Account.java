package dev.example.greenlight.eventsourcing.example.account;

import dev.example.greenlight.eventsourcing.AggregateRoot;
import dev.example.greenlight.eventsourcing.DomainEvent;
import dev.example.greenlight.eventsourcing.EventEnvelope;
import dev.example.greenlight.eventsourcing.example.NotEnoughBalanceException;

import java.math.BigDecimal;
import java.time.Clock;
import java.time.Instant;
import java.util.Objects;
import java.util.UUID;

/**
 * Event-sourced account. {@code balance = available + pending}.
 */
public final class Account extends AggregateRoot {

    public static final String TYPE = "account";

    private BigDecimal balance = BigDecimal.ZERO;
    private BigDecimal available = BigDecimal.ZERO;
    private BigDecimal pending = BigDecimal.ZERO;
    private Instant createdAt;
    private Instant updatedAt;

    private Account(UUID aggregateId, Clock clock) {
        super(aggregateId, clock);
    }

    public static Account open(UUID aggregateId, BigDecimal initialBalance, Clock clock) {
        Objects.requireNonNull(initialBalance, "initialBalance");
        if (initialBalance.signum() < 0) {
            throw new IllegalArgumentException("initialBalance must not be negative");
        }
        Account account = new Account(aggregateId, clock);
        account.emit(new AccountCreated(initialBalance));
        return account;
    }

    /**
     * Creates an empty aggregate for replaying events.
     */
    public static Account rehydrate(UUID aggregateId, Clock clock) {
        return new Account(aggregateId, clock);
    }

    /**
     * Restores an aggregate from the accounts projection.
     */
    public static Account fromProjection(
            UUID aggregateId,
            Clock clock,
            BigDecimal balance,
            BigDecimal available,
            BigDecimal pending,
            Instant createdAt,
            Instant updatedAt,
            int version) {
        Account account = new Account(aggregateId, clock);
        account.balance = Objects.requireNonNull(balance, "balance");
        account.available = Objects.requireNonNull(available, "available");
        account.pending = Objects.requireNonNull(pending, "pending");
        account.createdAt = Objects.requireNonNull(createdAt, "createdAt");
        account.updatedAt = Objects.requireNonNull(updatedAt, "updatedAt");
        account.restoreVersion(version);
        return account;
    }

    /**
     * Moves money from available to pending without changing the total.
     */
    public void moveAvailableToPending(BigDecimal amount) {
        Objects.requireNonNull(amount, "amount");
        if (amount.signum() <= 0) {
            throw new IllegalArgumentException("amount must be positive");
        }
        if (available.compareTo(amount) < 0) {
            throw new NotEnoughBalanceException();
        }
        emit(new BalanceChanged(amount.negate(), amount));
    }

    public BigDecimal balance() {
        return balance;
    }

    public BigDecimal available() {
        return available;
    }

    public BigDecimal pending() {
        return pending;
    }

    public Instant createdAt() {
        return createdAt;
    }

    public Instant updatedAt() {
        return updatedAt;
    }

    @Override
    public String aggregateType() {
        return TYPE;
    }

    @Override
    protected void apply(DomainEvent event, EventEnvelope envelope) {
        if (event instanceof AccountCreated created) {
            balance = created.initialBalance();
            available = created.initialBalance();
            pending = BigDecimal.ZERO;
            createdAt = envelope.createdAt();
            updatedAt = envelope.createdAt();
        } else if (event instanceof BalanceChanged changed) {
            available = available.add(changed.availableDelta());
            pending = pending.add(changed.pendingDelta());
            balance = balance.add(changed.availableDelta()).add(changed.pendingDelta());
            updatedAt = envelope.createdAt();
        } else {
            throw new IllegalArgumentException("unsupported account event: " + event.eventType());
        }
    }
}
