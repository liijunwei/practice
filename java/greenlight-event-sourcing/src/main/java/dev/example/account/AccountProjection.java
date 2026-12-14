package dev.example.account;

import dev.example.account.persistence.AccountMapper;
import dev.example.account.events.AccountCreated;
import dev.example.account.events.BalanceChanged;
import dev.example.eventsourcing.exception.AggregateNotFoundException;
import dev.example.eventsourcing.EventEnvelope;
import org.springframework.context.event.EventListener;
import org.springframework.stereotype.Component;

import java.math.BigDecimal;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.Optional;
import java.util.UUID;

/**
 * Account read model.
 *
 * <p>The event-sourced repository publishes persisted envelopes as Spring
 * events. This listener consumes them synchronously inside the same
 * transaction and updates the {@code accounts} projection with MyBatis. If the
 * projection update fails, the event append transaction rolls back as well.</p>
 *
 * <p>When an account event is added, this handler must be extended if the new
 * event changes the read model.</p>
 */
@Component
public class AccountProjection {

    private final AccountMapper mapper;

    public AccountProjection(AccountMapper mapper) {
        this.mapper = mapper;
    }

    @EventListener
    public void on(EventEnvelope event) {
        if (!Account.TYPE.equals(event.aggregateType())) {
            return;
        }

        if (event.payload() instanceof AccountCreated created) {
            if (event.version() != 1) {
                throw new IllegalStateException(
                        "account.created must be the first event of the account stream");
            }
            int inserted = mapper.insert(
                    event.aggregateId().toString(),
                    created.initialBalance(),
                    created.initialBalance(),
                    BigDecimal.ZERO,
                    offsetDateTime(event.createdAt()),
                    offsetDateTime(event.createdAt()),
                    event.version());
            if (inserted != 1) {
                throw new IllegalStateException("failed to insert account projection");
            }
        } else if (event.payload() instanceof BalanceChanged changed) {
            int updated = mapper.applyBalanceChange(
                    event.aggregateId().toString(),
                    changed.availableDelta(),
                    changed.pendingDelta(),
                    event.version() - 1,
                    event.version(),
                    offsetDateTime(event.createdAt()));
            if (updated != 1) {
                throw new IllegalStateException(
                        "account projection is out of sync at version " + event.version());
            }
        } else {
            throw new IllegalStateException(
                    "no account projection handler for event " + event.eventType());
        }
    }

    public Optional<AccountView> findById(UUID accountId) {
        return Optional.ofNullable(mapper.findById(accountId.toString()))
                .map(AccountView::from);
    }

    /**
     * Locks the projection row for an account that is about to receive a
     * command. Must run inside a transaction.
     */
    public void lock(UUID accountId) {
        if (mapper.lockById(accountId.toString()) == null) {
            throw new AggregateNotFoundException(accountId);
        }
    }

    private static OffsetDateTime offsetDateTime(Instant instant) {
        return OffsetDateTime.ofInstant(instant, ZoneOffset.UTC);
    }
}
