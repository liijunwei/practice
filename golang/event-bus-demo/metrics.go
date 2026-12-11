package eventbus

import "sync/atomic"

// BusStats is a point-in-time snapshot of bus activity.
type BusStats struct {
	// Published counts Publish/PublishSync calls that carried at least one
	// event into the bus.
	Published uint64
	// Delivered counts successful handler acknowledgements.
	Delivered uint64
	// Failed counts failed handler attempts (including ones that were retried).
	Failed uint64
	// Retried counts retry attempts that were actually started (attempts beyond
	// the first).
	Retried uint64
	// DeadLettered counts deliveries parked in the dead-letter queue.
	DeadLettered uint64
	// Dropped counts deliveries rejected before they entered a subscriber
	// queue: queue full, publish context cancelled, or subscription closed.
	Dropped uint64
	// Skipped counts events excluded by filters or duplicate detection.
	Skipped uint64
	// Unmatched counts published events with no matching subscription.
	Unmatched uint64
	// Abandoned counts events left undelivered because of shutdown or
	// unsubscribe while a subscription was stopping.
	Abandoned uint64
	// InFlight is the number of accepted deliveries that have not settled yet.
	InFlight int64
	// Queued is the number of events waiting in subscriber queues.
	Queued int
	// Subscriptions is the number of registered subscriptions.
	Subscriptions int
	// ScheduledRetries is the number of retries waiting in the scheduler.
	ScheduledRetries int
	// DeadLetters is the number of entries currently in the DLQ.
	DeadLetters int
	// DeadLettersDropped is the number of DLQ entries evicted because the
	// queue was full. Persist dead letters externally if they must survive.
	DeadLettersDropped uint64
	// Closed reports whether Shutdown has started.
	Closed bool
}

// SubscriptionStats is a point-in-time snapshot of one subscription.
type SubscriptionStats struct {
	ID       string
	Topic    string
	Name     string
	Durable  string
	Group    string
	Priority int

	Paused  bool
	Active  bool
	Workers int

	QueueDepth int
	InFlight   int64

	Delivered    uint64
	Failed       uint64
	Retried      uint64
	Dropped      uint64
	DeadLettered uint64
	Skipped      uint64
	Deduped      uint64

	LastError string
}

type counters struct {
	published    atomic.Uint64
	delivered    atomic.Uint64
	failed       atomic.Uint64
	retried      atomic.Uint64
	deadLettered atomic.Uint64
	dropped      atomic.Uint64
	skipped      atomic.Uint64
	unmatched    atomic.Uint64
	abandoned    atomic.Uint64
	inFlight     atomic.Int64
}

type subscriptionCounters struct {
	delivered    atomic.Uint64
	failed       atomic.Uint64
	retried      atomic.Uint64
	dropped      atomic.Uint64
	deadLettered atomic.Uint64
	skipped      atomic.Uint64
	deduped      atomic.Uint64
	inFlight     atomic.Int64
}
