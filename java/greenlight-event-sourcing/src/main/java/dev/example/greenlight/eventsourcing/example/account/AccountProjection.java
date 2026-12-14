package dev.example.greenlight.eventsourcing.example.account;

import dev.example.greenlight.eventsourcing.AggregateLoader;
import dev.example.greenlight.eventsourcing.AggregateSaver;
import org.springframework.jdbc.core.JdbcOperations;
import org.springframework.stereotype.Component;

import java.time.Clock;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.List;
import java.util.Objects;
import java.util.Optional;
import java.util.UUID;

/**
 * Account read model. It is both the aggregate's projection loader and saver,
 * mirroring the Go example's AggregateLoader/AggregateSaver pair.
 */
@Component
public final class AccountProjection implements AggregateLoader<Account>, AggregateSaver<Account> {

    private static final String SELECT_SQL = """
            SELECT id, balance, available, pending, created_at, updated_at, version
            FROM accounts
            WHERE id = ?
            """;

    private static final String UPSERT_SQL = """
            INSERT INTO accounts (id, balance, available, pending, version, updated_at, created_at)
            VALUES (?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT (id) DO UPDATE SET
                balance = EXCLUDED.balance,
                available = EXCLUDED.available,
                pending = EXCLUDED.pending,
                version = EXCLUDED.version,
                updated_at = EXCLUDED.updated_at
            """;

    private final JdbcOperations jdbc;
    private final Clock clock;

    public AccountProjection(JdbcOperations jdbc, Clock clock) {
        this.jdbc = Objects.requireNonNull(jdbc, "jdbc");
        this.clock = Objects.requireNonNull(clock, "clock");
    }

    @Override
    public Optional<Account> load(UUID aggregateId) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        return jdbc.query(SELECT_SQL, (rs, rowNum) -> Account.fromProjection(
                rs.getObject("id", UUID.class),
                clock,
                rs.getBigDecimal("balance"),
                rs.getBigDecimal("available"),
                rs.getBigDecimal("pending"),
                rs.getObject("created_at", OffsetDateTime.class).toInstant(),
                rs.getObject("updated_at", OffsetDateTime.class).toInstant(),
                rs.getInt("version")), aggregateId).stream().findFirst();
    }

    /**
     * Loads the account and locks its projection row. Must run inside a
     * transaction; the lock serializes concurrent balance changes.
     */
    public Optional<Account> loadForUpdate(UUID aggregateId) {
        Objects.requireNonNull(aggregateId, "aggregateId");
        List<Account> accounts = jdbc.query(SELECT_SQL + " FOR UPDATE", (rs, rowNum) -> Account.fromProjection(
                rs.getObject("id", UUID.class),
                clock,
                rs.getBigDecimal("balance"),
                rs.getBigDecimal("available"),
                rs.getBigDecimal("pending"),
                rs.getObject("created_at", OffsetDateTime.class).toInstant(),
                rs.getObject("updated_at", OffsetDateTime.class).toInstant(),
                rs.getInt("version")), aggregateId);
        return accounts.stream().findFirst();
    }

    @Override
    public void save(Account account) {
        Objects.requireNonNull(account, "account");
        jdbc.update(
                UPSERT_SQL,
                account.aggregateId(),
                account.balance(),
                account.available(),
                account.pending(),
                account.version(),
                OffsetDateTime.ofInstant(account.updatedAt(), ZoneOffset.UTC),
                OffsetDateTime.ofInstant(account.createdAt(), ZoneOffset.UTC));
    }
}
