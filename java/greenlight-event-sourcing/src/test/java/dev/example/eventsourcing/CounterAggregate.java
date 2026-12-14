package dev.example.eventsourcing;

import java.time.Clock;
import java.util.UUID;

/**
 * Minimal aggregate used by the event-sourcing unit tests.
 */
final class CounterAggregate implements EventSourcedAggregate {

    static final String TYPE = "counter";
    static final CounterEventType OPENED = CounterEventType.OPENED;
    static final CounterEventType INCREMENTED = CounterEventType.INCREMENTED;

    enum CounterEventType implements EventType {
        OPENED("counter.opened", "Counter opened", CounterAggregate.Opened.class),
        INCREMENTED("counter.incremented", "Counter incremented", CounterAggregate.Incremented.class),
        ALIASED("counter.opened.alias", "Aliased counter opened", CounterAggregate.Opened.class);

        private final String code;
        private final String name;
        private final Class<? extends DomainEvent> eventClass;

        CounterEventType(String code, String name, Class<? extends DomainEvent> eventClass) {
            this.code = code;
            this.name = name;
            this.eventClass = eventClass;
        }

        @Override
        public String code() {
            return code;
        }

        @Override
        public String displayName() {
            return name;
        }

        @Override
        public Class<? extends DomainEvent> eventClass() {
            return eventClass;
        }

        @Override
        public String toString() {
            return code;
        }
    }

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

    private final AggregateState state;
    private int value;

    private CounterAggregate(UUID aggregateId, Clock clock) {
        this.state = new AggregateState(aggregateId, TYPE, clock);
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
    public AggregateState state() {
        return state;
    }

    @Override
    public void apply(DomainEvent event, EventEnvelope envelope) {
        if (event instanceof Opened opened) {
            value = opened.initialValue();
        } else if (event instanceof Incremented incremented) {
            value += incremented.amount();
        } else {
            throw new IllegalArgumentException("unsupported event: " + event.eventType());
        }
    }
}
