// Package eventbus implements a reliable, in-process publish/subscribe bus.
//
// The bus is designed for production-shaped use inside a single process:
// handlers are isolated from each other, deliveries are retried, poison
// messages land in a dead-letter queue, and an optional write-ahead log makes
// deliveries survive a crash. It stays dependency-free and uses only the
// standard library.
//
// Feature overview:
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
// Delivery contract: every event is delivered at least once to every matching
// subscription that is selected at publish time. A handler must return nil to
// acknowledge the event; any other result is retried according to the
// subscription's RetryPolicy and then dead-lettered. Handlers should therefore
// be idempotent. There is no exactly-once delivery; a crash can replay an
// event whose acknowledgement was not yet persisted.
package eventbus
