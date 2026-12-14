package dev.example.greenlight.eventsourcing.example.account;

import dev.example.greenlight.eventsourcing.AggregateNotFoundException;
import dev.example.greenlight.eventsourcing.AggregateRepository;
import dev.example.greenlight.eventsourcing.EventEnvelope;
import dev.example.greenlight.eventsourcing.EventStore;
import dev.example.greenlight.eventsourcing.TransactionRunner;
import org.springframework.stereotype.Component;

import java.time.Clock;
import java.util.List;
import java.util.UUID;

/**
 * Domain-facing repository for accounts. Loads go through the projection and
 * saves append events + upsert the projection in one transaction.
 */
@Component
public final class AccountRepository {

    private final AccountProjection projection;
    private final AggregateRepository<Account> aggregates;

    public AccountRepository(
            AccountProjection projection,
            EventStore eventStore,
            TransactionRunner transactions,
            Clock clock) {
        this.projection = projection;
        this.aggregates = new AggregateRepository<>(
                aggregateId -> Account.rehydrate(aggregateId, clock),
                eventStore,
                transactions,
                projection,
                projection);
    }

    public Account load(UUID aggregateId) {
        return aggregates.load(aggregateId);
    }

    /**
     * Loads and row-locks the account projection. Callers must be inside a
     * transaction, normally via the application service.
     */
    public Account loadLocked(UUID aggregateId) {
        return projection.loadForUpdate(aggregateId)
                .orElseThrow(() -> new AggregateNotFoundException(aggregateId));
    }

    public void save(Account account) {
        aggregates.save(account);
    }

    public Account loadFromEventStore(UUID aggregateId) {
        return aggregates.loadFromEventStore(aggregateId);
    }

    public List<EventEnvelope> history(UUID aggregateId) {
        return aggregates.history(aggregateId);
    }
}
