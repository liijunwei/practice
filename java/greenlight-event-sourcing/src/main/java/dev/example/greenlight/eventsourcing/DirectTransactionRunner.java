package dev.example.greenlight.eventsourcing;

import java.util.function.Supplier;

/**
 * Runs work directly without a transaction. Intended for in-memory stores and
 * simple unit tests; production usage should provide a real transaction
 * manager.
 */
public final class DirectTransactionRunner implements TransactionRunner {

    @Override
    public <T> T inTransaction(Supplier<T> work) {
        return work.get();
    }
}
