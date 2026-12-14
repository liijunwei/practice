package dev.example.account;

import dev.example.account.events.AccountCreated;
import dev.example.account.events.BalanceChanged;
import dev.example.eventsourcing.AggregateState;
import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventEnvelope;
import dev.example.eventsourcing.EventSourcedAggregate;

import java.math.BigDecimal;
import java.time.Clock;
import java.time.Instant;
import java.util.Objects;
import java.util.UUID;

/**
 * Event-sourced account. {@code balance = available + pending}.
 */
public final class Account implements EventSourcedAggregate {

    public static final String TYPE = "account";

    private final AggregateState state;
    private BigDecimal balance = BigDecimal.ZERO;
    private BigDecimal available = BigDecimal.ZERO;
    private BigDecimal pending = BigDecimal.ZERO;
    private Instant createdAt;
    private Instant updatedAt;

    private Account(UUID aggregateId, Clock clock) {
        this.state = new AggregateState(aggregateId, TYPE, clock);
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
    public AggregateState state() {
        return state;
    }

    @Override
    public void apply(DomainEvent event, EventEnvelope envelope) {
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
