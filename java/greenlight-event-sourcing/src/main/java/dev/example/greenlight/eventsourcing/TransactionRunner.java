package dev.example.greenlight.eventsourcing;

import java.util.function.Supplier;

/**
 * Small abstraction over the host application's transaction mechanism.
 *
 * <p>Spring integration implements this with a {@code TransactionTemplate};
 * tests can use a direct, non-transactional implementation.</p>
 */
public interface TransactionRunner {

    <T> T inTransaction(Supplier<T> work);

    default void inTransaction(Runnable work) {
        inTransaction(() -> {
            work.run();
            return null;
        });
    }

    /**
     * Runs a callback after the surrounding transaction commits (or
     * immediately when transactions are not supported). Aggregates use it to
     * clear pending changes only after their events are durable.
     */
    default void afterCommit(Runnable callback) {
        callback.run();
    }
}
