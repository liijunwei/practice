package dev.example.account;

import dev.example.eventsourcing.EventEnvelope;
import dev.example.eventsourcing.EventSourcedRepository;
import dev.example.eventsourcing.EventStore;
import org.springframework.context.ApplicationEventPublisher;
import org.springframework.stereotype.Repository;
import org.springframework.transaction.annotation.Transactional;

import java.time.Clock;
import java.util.List;
import java.util.UUID;

/**
 * Event-sourced repository for accounts. There is no projection-based loading:
 * the aggregate state always comes from replaying its event stream. The
 * accounts table is a read model and is updated by {@link AccountProjection}.
 */
@Repository
public class AccountRepository {

    private final EventSourcedRepository<Account> events;

    public AccountRepository(
            EventStore eventStore,
            ApplicationEventPublisher eventPublisher,
            Clock clock) {
        this.events = new EventSourcedRepository<>(
                aggregateId -> Account.rehydrate(aggregateId, clock),
                eventStore,
                eventPublisher);
    }

    public Account load(UUID aggregateId) {
        return events.load(aggregateId);
    }

    @Transactional
    public void save(Account account) {
        events.save(account);
    }

    public List<EventEnvelope> history(UUID aggregateId) {
        return events.history(aggregateId);
    }
}
