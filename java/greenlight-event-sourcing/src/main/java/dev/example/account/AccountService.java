package dev.example.account;

import dev.example.account.debithold.DebitHold;
import dev.example.account.debithold.DebitHoldRepository;
import dev.example.eventsourcing.exception.AggregateNotFoundException;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

import java.math.BigDecimal;
import java.time.Clock;
import java.util.Objects;
import java.util.UUID;

/**
 * Application service for the account/debit-hold example.
 */
@Service
public class AccountService {

    private static final BigDecimal DEFAULT_INITIAL_BALANCE = new BigDecimal("10000");

    private final AccountRepository accounts;
    private final DebitHoldRepository debitHolds;
    private final AccountProjection accountProjection;
    private final Clock clock;

    public AccountService(
            AccountRepository accounts,
            DebitHoldRepository debitHolds,
            AccountProjection accountProjection,
            Clock clock) {
        this.accounts = accounts;
        this.debitHolds = debitHolds;
        this.accountProjection = accountProjection;
        this.clock = clock;
    }

    @Transactional
    public AccountView openAccount(BigDecimal initialBalance) {
        BigDecimal balance = initialBalance == null ? DEFAULT_INITIAL_BALANCE : initialBalance;
        Account account = Account.open(UUID.randomUUID(), balance, clock);
        accounts.save(account);
        return accountProjection.findById(account.aggregateId())
                .orElseThrow(() -> new IllegalStateException("account projection was not updated"));
    }

    public AccountView getAccount(UUID accountId) {
        return accountProjection.findById(accountId)
                .orElseThrow(() -> new AggregateNotFoundException(accountId));
    }

    /**
     * The cross-aggregate command: lock the account projection row, replay the
     * account from its events, append the debit_hold and balance events, and
     * let the projection listener update the read model, all in one transaction.
     */
    @Transactional
    public DebitHold createDebitHold(UUID accountId, BigDecimal amount) {
        Objects.requireNonNull(accountId, "accountId");
        Objects.requireNonNull(amount, "amount");
        if (amount.signum() <= 0) {
            throw new IllegalArgumentException("amount must be positive");
        }

        accountProjection.lock(accountId);
        Account account = accounts.load(accountId);
        if (account.available().compareTo(amount) < 0) {
            throw new NotEnoughBalanceException();
        }

        DebitHold hold = DebitHold.create(UUID.randomUUID(), accountId, amount, clock);
        debitHolds.save(hold);

        account.moveAvailableToPending(amount);
        accounts.save(account);
        return hold;
    }

    public DebitHold getDebitHold(UUID debitHoldId) {
        return debitHolds.load(debitHoldId);
    }
}
