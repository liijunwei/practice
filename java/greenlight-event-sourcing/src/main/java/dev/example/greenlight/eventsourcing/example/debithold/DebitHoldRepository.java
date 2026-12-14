package dev.example.greenlight.eventsourcing.example.debithold;

import dev.example.greenlight.eventsourcing.AggregateRepository;
import dev.example.greenlight.eventsourcing.EventStore;
import dev.example.greenlight.eventsourcing.TransactionRunner;
import org.springframework.stereotype.Component;

import java.time.Clock;
import java.util.UUID;

@Component
public final class DebitHoldRepository {

    private final AggregateRepository<DebitHold> aggregates;

    public DebitHoldRepository(EventStore eventStore, TransactionRunner transactions, Clock clock) {
        this.aggregates = new AggregateRepository<>(
                aggregateId -> DebitHold.rehydrate(aggregateId, clock),
                eventStore,
                transactions);
    }

    public DebitHold load(UUID aggregateId) {
        return aggregates.load(aggregateId);
    }

    public DebitHold loadFromEventStore(UUID aggregateId) {
        return aggregates.loadFromEventStore(aggregateId);
    }

    public void save(DebitHold debitHold) {
        aggregates.save(debitHold);
    }
}
