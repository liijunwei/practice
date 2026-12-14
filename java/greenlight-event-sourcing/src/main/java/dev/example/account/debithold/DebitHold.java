package dev.example.account.debithold;

import dev.example.account.debithold.events.DebitHoldCreated;
import dev.example.account.debithold.events.DebitHoldReleased;
import dev.example.account.debithold.events.DebitHoldReturned;
import dev.example.eventsourcing.AggregateState;
import dev.example.eventsourcing.DomainEvent;
import dev.example.eventsourcing.EventEnvelope;
import dev.example.eventsourcing.EventSourcedAggregate;
import dev.example.eventsourcing.StateMachine;
import dev.example.eventsourcing.StateMachines;
import dev.example.eventsourcing.Transition;

import java.math.BigDecimal;
import java.time.Clock;
import java.time.Instant;
import java.util.List;
import java.util.Objects;
import java.util.UUID;

/**
 * Event-sourced debit hold. Unlike the account, it has no projection: every
 * load replays the event stream. Its status is guarded by an explicit state
 * machine.
 */
public final class DebitHold implements EventSourcedAggregate, StateMachine<DebitHoldStatus> {

    public static final String TYPE = "debit_hold";

    private final AggregateState state;
    /**
     * All allowed state transitions live here.
     *
     * <p>To add a transition: add any new state to {@link DebitHoldStatus},
     * add the edge to this list, add the event record and its registration,
     * and handle the event in {@link #apply(DomainEvent, EventEnvelope)}.</p>
     */
    private static final List<Transition<DebitHoldStatus>> TRANSITIONS = List.of(
            new Transition<>(DebitHoldStatus.NEW, DebitHoldStatus.CREATED, DebitHoldCreated.EVENT_TYPE),
            new Transition<>(DebitHoldStatus.CREATED, DebitHoldStatus.RETURNED, DebitHoldReturned.EVENT_TYPE),
            new Transition<>(DebitHoldStatus.CREATED, DebitHoldStatus.RELEASED, DebitHoldReleased.EVENT_TYPE));

    private DebitHoldStatus status = DebitHoldStatus.NEW;
    private UUID accountId;
    private BigDecimal amount;
    private Instant createdAt;
    private Instant updatedAt;

    private DebitHold(UUID aggregateId, Clock clock) {
        this.state = new AggregateState(aggregateId, TYPE, clock);
    }

    public static DebitHold create(
            UUID aggregateId, UUID accountId, BigDecimal amount, Clock clock) {
        Objects.requireNonNull(accountId, "accountId");
        Objects.requireNonNull(amount, "amount");
        if (amount.signum() <= 0) {
            throw new IllegalArgumentException("amount must be positive");
        }
        DebitHold hold = new DebitHold(aggregateId, clock);
        hold.emit(new DebitHoldCreated(accountId, amount), accountId);
        return hold;
    }

    public static DebitHold rehydrate(UUID aggregateId, Clock clock) {
        return new DebitHold(aggregateId, clock);
    }

    public void returnHold() {
        emit(new DebitHoldReturned());
    }

    public void releaseHold() {
        emit(new DebitHoldReleased());
    }

    public DebitHoldStatus status() {
        return status;
    }

    public UUID accountId() {
        return accountId;
    }

    public BigDecimal amount() {
        return amount;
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
        DebitHoldStatus next = StateMachines.nextState(this, event.eventType());
        status = next;
        if (event instanceof DebitHoldCreated created) {
            accountId = created.accountId();
            amount = created.amount();
            createdAt = envelope.createdAt();
            updatedAt = envelope.createdAt();
        } else if (event instanceof DebitHoldReturned || event instanceof DebitHoldReleased) {
            updatedAt = envelope.createdAt();
        } else {
            throw new IllegalArgumentException("unsupported debit hold event: " + event.eventType());
        }
    }

    @Override
    public DebitHoldStatus currentState() {
        return status;
    }

    @Override
    public List<Transition<DebitHoldStatus>> transitions() {
        return TRANSITIONS;
    }
}
