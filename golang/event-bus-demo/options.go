package eventbus

import (
	"log/slog"
	"math"
	"math/rand/v2"
	"time"
)

// RetryPolicy controls how a failed delivery is retried. The zero value is
// normalized to 3 attempts with exponential backoff; use NoRetry to disable
// retries explicitly.
type RetryPolicy struct {
	// MaxAttempts is the total number of attempts, including the first one.
	// 1 disables retries.
	MaxAttempts int
	// InitialBackoff is the wait after the first failed attempt.
	InitialBackoff time.Duration
	// MaxBackoff caps the exponential growth.
	MaxBackoff time.Duration
	// Multiplier grows the backoff after every failure; values below 1 become 2.
	Multiplier float64
	// Jitter randomizes each wait by +/- Jitter fraction (0..1).
	Jitter float64
	// RetryIf further filters retryable errors. Nil retries every error except
	// permanent ones.
	RetryIf func(error) bool
}

// DefaultRetryPolicy returns 3 attempts with exponential backoff and jitter.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts:    3,
		InitialBackoff: 50 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		Multiplier:     2,
		Jitter:         0.2,
	}
}

// NoRetry returns a policy that attempts every event exactly once.
func NoRetry() RetryPolicy { return RetryPolicy{MaxAttempts: 1} }

func (p RetryPolicy) normalized() RetryPolicy {
	if p.MaxAttempts == 0 {
		p.MaxAttempts = 3
	}
	if p.MaxAttempts < 0 {
		p.MaxAttempts = 1
	}
	if p.InitialBackoff <= 0 {
		p.InitialBackoff = 50 * time.Millisecond
	}
	if p.MaxBackoff <= 0 {
		p.MaxBackoff = 2 * time.Second
	}
	if p.MaxBackoff < p.InitialBackoff {
		p.MaxBackoff = p.InitialBackoff
	}
	if p.Multiplier < 1 {
		p.Multiplier = 2
	}
	if p.Jitter < 0 {
		p.Jitter = 0
	}
	if p.Jitter > 1 {
		p.Jitter = 1
	}
	return p
}

func (p RetryPolicy) shouldRetry(err error, attempt int) bool {
	if err == nil || attempt >= p.MaxAttempts {
		return false
	}
	if IsPermanent(err) {
		return false
	}
	if p.RetryIf != nil {
		return p.RetryIf(err)
	}
	return true
}

// backoff returns the delay after failed attempt n (1-based).
func (p RetryPolicy) backoff(attempt int) time.Duration {
	d := float64(p.InitialBackoff) * math.Pow(p.Multiplier, float64(attempt-1))
	if d > float64(p.MaxBackoff) {
		d = float64(p.MaxBackoff)
	}
	if p.Jitter > 0 {
		d *= 1 + (rand.Float64()*2-1)*p.Jitter
	}
	if d < float64(time.Millisecond) {
		return time.Millisecond
	}
	return time.Duration(d)
}

// BackpressurePolicy decides what happens when a subscriber's queue is full.
type BackpressurePolicy int

const (
	// BackpressureBlock waits for room (or for the caller's context to end).
	BackpressureBlock BackpressurePolicy = iota
	// BackpressureDrop drops the event for this subscriber and reports ErrDropped.
	BackpressureDrop
	// BackpressureError rejects the event and reports ErrBackpressure.
	BackpressureError
)

func (p BackpressurePolicy) String() string {
	switch p {
	case BackpressureDrop:
		return "drop"
	case BackpressureError:
		return "error"
	default:
		return "block"
	}
}

// BusOption configures a Bus.
type BusOption func(*busConfig)

type busConfig struct {
	logger       *slog.Logger
	store        Store
	dlqCapacity  int
	onDeadLetter func(DeadLetter)
	middleware   []Middleware
	defaultRetry RetryPolicy
}

func defaultBusConfig() busConfig {
	return busConfig{
		dlqCapacity:  1024,
		defaultRetry: DefaultRetryPolicy(),
	}
}

// WithLogger sets the structured logger. By default the bus is silent.
func WithLogger(logger *slog.Logger) BusOption {
	return func(c *busConfig) {
		if logger != nil {
			c.logger = logger
		}
	}
}

// WithStore enables durable subscriptions and Recover using store.
func WithStore(store Store) BusOption {
	return func(c *busConfig) { c.store = store }
}

// WithDeadLetterCapacity bounds the in-memory dead-letter queue. When full,
// the oldest entry is evicted.
func WithDeadLetterCapacity(capacity int) BusOption {
	return func(c *busConfig) {
		if capacity > 0 {
			c.dlqCapacity = capacity
		}
	}
}

// WithDeadLetterHandler registers a callback invoked for every dead letter.
// The callback runs on the delivering worker goroutine and must not block for
// long or call Shutdown/Unsubscribe; panics in the callback are recovered.
func WithDeadLetterHandler(fn func(DeadLetter)) BusOption {
	return func(c *busConfig) { c.onDeadLetter = fn }
}

// WithMiddleware installs bus-wide middleware. It runs before
// subscription-level middleware.
func WithMiddleware(mw ...Middleware) BusOption {
	return func(c *busConfig) { c.middleware = append(c.middleware, mw...) }
}

// WithDefaultRetry sets the retry policy inherited by subscriptions that do not
// specify their own.
func WithDefaultRetry(policy RetryPolicy) BusOption {
	return func(c *busConfig) { c.defaultRetry = policy.normalized() }
}

// SubscriptionOption configures one subscription.
type SubscriptionOption func(*subscriptionConfig)

type subscriptionConfig struct {
	name           string
	durable        string
	group          string
	priority       int
	concurrency    int
	bufferSize     int
	ordered        bool
	filter         func(*Event) bool
	retry          *RetryPolicy
	handlerTimeout time.Duration
	middleware     []Middleware
	backpressure   BackpressurePolicy
	dedupeWindow   time.Duration
	dedupeCapacity int
}

func defaultSubscriptionConfig() subscriptionConfig {
	return subscriptionConfig{
		concurrency:  1,
		bufferSize:   256,
		ordered:      true,
		backpressure: BackpressureBlock,
	}
}

// WithName assigns a human-readable (and unique) subscription name.
func WithName(name string) SubscriptionOption {
	return func(c *subscriptionConfig) { c.name = name }
}

// WithDurable names a durable subscription. Events for it are persisted before
// delivery and replayed by Recover after a restart. A store is required.
// Every target must acknowledge separately, so the same event can be pending
// for several durable subscriptions.
//
// Recovery targets a specific durable name. If the subscription also belongs to
// a queue group, every member must be registered with the same name before
// Recover, otherwise events selected for a missing member stay pending.
//
// A delivery that exhausts its retries is dead-lettered and counted as settled:
// its WAL entry is acknowledged because the in-memory DLQ, not the WAL, now
// owns it. Use WithDeadLetterHandler if poison messages must survive a restart.
func WithDurable(name string) SubscriptionOption {
	return func(c *subscriptionConfig) {
		c.durable = name
		if c.name == "" {
			c.name = name
		}
	}
}

// WithQueueGroup makes subscriptions sharing a pattern and group compete for
// events: each event is delivered to exactly one active member of the group.
func WithQueueGroup(group string) SubscriptionOption {
	return func(c *subscriptionConfig) { c.group = group }
}

// WithPriority orders subscriptions within one publish (higher first). It does
// not preempt a subscription that is already busy.
func WithPriority(priority int) SubscriptionOption {
	return func(c *subscriptionConfig) { c.priority = priority }
}

// WithConcurrency sets the number of worker goroutines. With ordering enabled
// (the default), events sharing a key always land on the same worker and are
// processed in order, while different keys can run in parallel.
func WithConcurrency(n int) SubscriptionOption {
	return func(c *subscriptionConfig) {
		if n > 0 {
			c.concurrency = n
		}
	}
}

// WithBufferSize bounds the total number of queued events for the subscription.
// With concurrency N the budget is divided between workers (at least 1 each).
func WithBufferSize(n int) SubscriptionOption {
	return func(c *subscriptionConfig) {
		if n > 0 {
			c.bufferSize = n
		}
	}
}

// WithOrdered enables or disables key-based ordering. It is enabled by default.
// With a single worker, ordering is total regardless of keys.
func WithOrdered(ordered bool) SubscriptionOption {
	return func(c *subscriptionConfig) { c.ordered = ordered }
}

// WithFilter only delivers events for which fn returns true.
func WithFilter(fn func(*Event) bool) SubscriptionOption {
	return func(c *subscriptionConfig) { c.filter = fn }
}

// WithRetry overrides the bus default retry policy for this subscription.
func WithRetry(policy RetryPolicy) SubscriptionOption {
	return func(c *subscriptionConfig) {
		p := policy
		c.retry = &p
	}
}

// WithHandlerTimeout bounds each handler attempt. A timeout is a normal
// (retryable) error.
func WithHandlerTimeout(d time.Duration) SubscriptionOption {
	return func(c *subscriptionConfig) { c.handlerTimeout = d }
}

// WithSubscriptionMiddleware appends middleware for this subscription only,
// running inside bus-wide middleware.
func WithSubscriptionMiddleware(mw ...Middleware) SubscriptionOption {
	return func(c *subscriptionConfig) { c.middleware = append(c.middleware, mw...) }
}

// WithBackpressure sets the policy used when the subscription queue is full.
// BackpressureDrop is an explicit decision to lose the event, including for a
// durable subscription whose WAL entry is then acknowledged.
func WithBackpressure(policy BackpressurePolicy) SubscriptionOption {
	return func(c *subscriptionConfig) { c.backpressure = policy }
}

// WithDedupe skips events whose ID was already processed successfully within
// window. capacity bounds the cache (defaults: 5 minutes, 10000 IDs).
func WithDedupe(window time.Duration, capacity int) SubscriptionOption {
	return func(c *subscriptionConfig) {
		if window <= 0 {
			window = 5 * time.Minute
		}
		if capacity <= 0 {
			capacity = 10000
		}
		c.dedupeWindow = window
		c.dedupeCapacity = capacity
	}
}

// RequestOption configures Request.
type RequestOption func(*requestConfig)

type requestConfig struct{ timeout time.Duration }

const defaultRequestTimeout = 5 * time.Second

// WithRequestTimeout applies when the request context has no deadline.
func WithRequestTimeout(d time.Duration) RequestOption {
	return func(c *requestConfig) {
		if d > 0 {
			c.timeout = d
		}
	}
}

// StoreOption configures a FileStore.
type StoreOption func(*fileStoreConfig)

type fileStoreConfig struct{ syncWrites bool }

func defaultFileStoreConfig() fileStoreConfig { return fileStoreConfig{syncWrites: true} }

// WithStoreSync toggles fsync after every WAL append. Disabling it trades
// crash durability for throughput.
func WithStoreSync(sync bool) StoreOption {
	return func(c *fileStoreConfig) { c.syncWrites = sync }
}
