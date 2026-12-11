// Package eventbus implements a reliable, in-process publish/subscribe bus.
//
// The bus is designed for production-shaped use inside a single process:
// handlers are isolated from each other, deliveries are retried, poison
// messages land in a dead-letter queue, and an optional write-ahead log makes
// deliveries survive a crash. It stays dependency-free and uses only the
// standard library.
//
// # Architecture: functional core, imperative shell
//
// Data is represented by immutable values:
//
//   - Event and Headers are values. Every With... method returns a copy; the
//     bus never mutates an event after Publish receives it.
//   - registry is an immutable snapshot of subscriptions, swapped atomically.
//   - deliveryOutcome is a value describing how one delivery ended.
//
// Decisions are pure functions:
//
//   - matchTopic and registry.matching compute routes.
//   - decideRetry and RetryPolicy.delay decide retries and backoff.
//   - decodeWAL, encodeWALRecord and foldWAL implement the log format.
//
// State and side effects live at the edges:
//
//   - Bus owns goroutines, channels, locks, the WAL file, the dead-letter queue
//     and atomic counters.
//   - Workers run handlers, then compute a deliveryOutcome. Bus.complete is the
//     single place that turns that value into metrics, durable acknowledgements,
//     dead letters and synchronous-publish results.
//
// The publish path is: normalize the value (ID/timestamp) -> read an immutable
// registry snapshot -> apply filters, queue groups and priority (edge policy) ->
// append to the WAL (edge) -> enqueue immutable jobs. The delivery path is:
// worker loop -> deliveryOutcome -> Bus.complete. Keeping state transitions in
// one place makes the core testable without goroutines or files.
//
// # Features
//
//   - Topic patterns: "orders.*.paid" and "orders.#" wildcards.
//   - Fan-out plus queue groups (competing consumers).
//   - Per-key ordering with a configurable degree of parallelism.
//   - Async Publish and synchronous PublishSync with per-subscriber results.
//   - Middleware, per-subscription filters and handler timeouts.
//   - Retries with exponential backoff, jitter and permanent-error support.
//   - Dead-letter queue with inspection and replay.
//   - Request/Reply helpers on top of normal topics.
//   - Optional durable subscriptions backed by a file WAL, plus Recover.
//   - Panic isolation, backpressure policies and graceful shutdown.
//   - Atomic metrics for the bus and every subscription.
//
// # Delivery contract
//
// Every event is delivered at least once to every matching subscription that is
// selected at publish time. A handler must return nil to acknowledge the event;
// any other result is retried according to the subscription's RetryPolicy and
// then dead-lettered. Handlers should therefore be idempotent. There is no
// exactly-once delivery; a crash can replay an event whose acknowledgement was
// not yet persisted.
package eventbus
