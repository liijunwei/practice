package dev.example.greenlight.eventsourcing;

import java.time.Clock;
import java.util.UUID;

/**
 * Minimal aggregate used by the event-sourcing unit tests.
 */
final class CounterAggregate extends AggregateRoot {

    static final String TYPE = "counter";
    static final EventType OPENED = EventType.of("counter.opened");
    static final EventType INCREMENTED = EventType.of("counter.incremented");

    record Opened(int initialValue) implements DomainEvent {
        @Override
        public EventType eventType() {
            return OPENED;
        }
    }

    record Incremented(int amount) implements DomainEvent {
        @Override
        public EventType eventType() {
            return INCREMENTED;
        }
    }

    private int value;

    private CounterAggregate(UUID aggregateId, Clock clock) {
        super(aggregateId, clock);
    }

    static CounterAggregate empty(UUID aggregateId, Clock clock) {
        return new CounterAggregate(aggregateId, clock);
    }

    static CounterAggregate open(UUID aggregateId, int initialValue, Clock clock) {
        CounterAggregate aggregate = new CounterAggregate(aggregateId, clock);
        aggregate.emit(new Opened(initialValue));
        return aggregate;
    }

    void increment(int amount) {
        if (amount <= 0) {
            throw new IllegalArgumentException("amount must be positive");
        }
        emit(new Incremented(amount));
    }

    int value() {
        return value;
    }

    @Override
    public String aggregateType() {
        return TYPE;
    }

    @Override
    protected void apply(DomainEvent event, EventEnvelope envelope) {
        if (event instanceof Opened opened) {
            value = opened.initialValue();
        } else if (event instanceof Incremented incremented) {
            value += incremented.amount();
        } else {
            throw new IllegalArgumentException("unsupported event: " + event.eventType());
        }
    }
}
