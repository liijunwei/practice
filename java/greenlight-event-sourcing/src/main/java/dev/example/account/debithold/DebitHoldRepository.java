package dev.example.account.debithold;

import dev.example.eventsourcing.EventSourcedRepository;
import dev.example.eventsourcing.EventStore;
import org.springframework.context.ApplicationEventPublisher;
import org.springframework.stereotype.Repository;
import org.springframework.transaction.annotation.Transactional;

import java.time.Clock;
import java.util.UUID;

@Repository
public class DebitHoldRepository {

    private final EventSourcedRepository<DebitHold> events;

    public DebitHoldRepository(
            EventStore eventStore,
            ApplicationEventPublisher eventPublisher,
            Clock clock) {
        this.events = new EventSourcedRepository<>(
                aggregateId -> DebitHold.rehydrate(aggregateId, clock),
                eventStore,
                eventPublisher);
    }

    public DebitHold load(UUID aggregateId) {
        return events.load(aggregateId);
    }

    @Transactional
    public void save(DebitHold debitHold) {
        events.save(debitHold);
    }
}
