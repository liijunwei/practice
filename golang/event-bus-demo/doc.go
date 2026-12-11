// Package eventbus implements a reliable, in-process publish/subscribe bus.
//
// The bus is designed for production-shaped use inside a single process:
// handlers are isolated from each other, deliveries are retried, poison
// messages land in a dead-letter store, and an optional write-ahead log makes
// deliveries survive a crash. It stays dependency-free and uses only the
// standard library.
//
// # Architecture: functional core, imperative shell
//
// Data is represented by immutable values:
//
//   - Event and Headers are values. Every With... method returns a copy; the
//     bus never mutates an event after Publish receives it.
//   - Delivery is one attempt to deliver one Event to one Subscription. Attempt
//     belongs to the delivery relationship, not to the Event fact.
//   - routerState is an immutable snapshot of subscriptions, pause flags and
//     queue-group cursors, swapped atomically by the Bus.
//   - deliveryOutcome and settlement are values describing how a delivery ended
//     and what the edge must record.
//   - Scheduled is a retry waiting for its due time; time is data, not a sleep
//     hidden in a goroutine.
//
// Decisions are pure functions:
//
//   - matchTopic, registry.matching and buildPlan compute routes.
//   - decideRetry and RetryPolicy.delay decide retries and backoff.
//   - decodeWAL, encodeWALRecord and foldWAL implement the log format.
//   - KindOf classifies a failure without executing policy.
//
// State and side effects live at the edges:
//
//   - lifecycle owns closed/publisher/worker handshakes.
//   - scheduler owns the timer heap for retries.
//   - router owns the immutable routerState swap.
//   - deadLetterService owns dead-letter disposition (store-backed or memory).
//   - waiterSet correlates synchronous publishes with delivery outcomes.
//   - Bus.complete turns a deliveryOutcome into a settlement, and Bus.apply is
//     the single place that commits it to metrics, WAL acks, dead letters and
//     waiters.
//
// The publish path is: normalize the value (ID/timestamp) -> read an immutable
// routerState -> evaluate filters -> commit a pure plan -> append to the WAL
// (edge) -> enqueue immutable jobs. The delivery path is: worker loop ->
// deliveryOutcome -> settlement -> Bus.apply. Keeping state transitions in one
// place makes the core testable without goroutines or files.
//
// # Features
//
//   - Topic patterns: "orders.*.paid" and "orders.#" wildcards.
//   - Fan-out plus queue groups (competing consumers).
//   - Per-key ordering with a configurable degree of parallelism.
//   - Async Publish and synchronous PublishSync with per-subscriber results.
//   - Middleware, per-subscription filters and handler timeouts.
//   - Retries with exponential backoff, jitter, injectable clocks and a
//     value-based scheduler.
//   - Dead-letter store with inspection and replay, backed by the same WAL when
//     the configured Store supports it.
//   - Request/Reply helpers on top of normal topics.
//   - Optional durable subscriptions backed by a file WAL, plus Recover.
//   - Panic isolation, backpressure policies and graceful shutdown.
//   - Atomic metrics for the bus and every subscription.
//
// # Delivery contract
//
// Every event is delivered at least once to every matching subscription that is
// selected at publish time. A handler must return nil to acknowledge the
// delivery; any other result is retried according to the subscription's
// RetryPolicy and then dead-lettered. Handlers should therefore be idempotent.
// There is no exactly-once delivery; a crash can replay an event whose
// acknowledgement was not yet persisted.
package eventbus
