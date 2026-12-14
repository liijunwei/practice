package dev.example.greenlight.eventsourcing.example;

import dev.example.greenlight.eventsourcing.TransactionRunner;
import dev.example.greenlight.eventsourcing.example.account.Account;
import dev.example.greenlight.eventsourcing.example.account.AccountRepository;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHold;
import dev.example.greenlight.eventsourcing.example.debithold.DebitHoldRepository;
import org.springframework.stereotype.Service;

import java.math.BigDecimal;
import java.time.Clock;
import java.util.Objects;
import java.util.UUID;

/**
 * Application service for the account/debit-hold example. The debit-hold flow
 * is the key demonstration of a transaction spanning two aggregates: the
 * account row is locked, events for both aggregates are appended, and the
 * account projection is updated, all in one transaction.
 */
@Service
public final class EventsourcingExampleService {

    private static final BigDecimal DEFAULT_INITIAL_BALANCE = new BigDecimal("10000");

    private final AccountRepository accounts;
    private final DebitHoldRepository debitHolds;
    private final TransactionRunner transactions;
    private final Clock clock;

    public EventsourcingExampleService(
            AccountRepository accounts,
            DebitHoldRepository debitHolds,
            TransactionRunner transactions,
            Clock clock) {
        this.accounts = accounts;
        this.debitHolds = debitHolds;
        this.transactions = transactions;
        this.clock = clock;
    }

    public Account openAccount(BigDecimal initialBalance) {
        BigDecimal balance = initialBalance == null ? DEFAULT_INITIAL_BALANCE : initialBalance;
        Account account = Account.open(UUID.randomUUID(), balance, clock);
        accounts.save(account);
        return account;
    }

    public Account getAccount(UUID accountId) {
        return accounts.load(accountId);
    }

    public DebitHold createDebitHold(UUID accountId, BigDecimal amount) {
        Objects.requireNonNull(accountId, "accountId");
        Objects.requireNonNull(amount, "amount");
        if (amount.signum() <= 0) {
            throw new IllegalArgumentException("amount must be positive");
        }

        return transactions.inTransaction(() -> {
            Account account = accounts.loadLocked(accountId);
            if (account.available().compareTo(amount) < 0) {
                throw new NotEnoughBalanceException();
            }

            DebitHold hold = DebitHold.create(UUID.randomUUID(), accountId, amount, clock);
            debitHolds.save(hold);

            account.moveAvailableToPending(amount);
            accounts.save(account);

            return hold;
        });
    }

    public DebitHold getDebitHold(UUID debitHoldId) {
        return debitHolds.load(debitHoldId);
    }
}
