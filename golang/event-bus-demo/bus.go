package eventbus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"
)

// Bus is the runtime edge of the event bus. It owns goroutines, channels,
// locks, files and counters; the domain decisions live in pure helpers such as
// matchTopic, decideRetry and registry.matching.
//
// All methods are safe for concurrent use.
type Bus struct {
	cfg   busConfig
	log   *slog.Logger
	store Store
	clock Clock

	scheduler *scheduler

	lifecycle *lifecycle

	// router is an immutable snapshot of subscriptions, pause flags and group
	// cursors. Publish reads it without locks; updates happen under routerMu.
	router   atomic.Pointer[routerState]
	routerMu sync.Mutex
	seq      uint64

	deadLetters *deadLetterService
	waiters     *waiterSet
	stats       counters

	shutdownOnce sync.Once
	shutdownMu   sync.Mutex
	shutdownErr  error
}

// New creates a ready-to-use bus.
func New(opts ...BusOption) *Bus {
	cfg := defaultBusConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.logger == nil {
		cfg.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if cfg.clock == nil {
		cfg.clock = realClock{}
	}
	cfg.defaultRetry = cfg.defaultRetry.normalized()
	assert(cfg.defaultRetry.MaxAttempts > 0, "New: default retry policy has no attempts")

	bus := &Bus{
		cfg:         cfg,
		log:         cfg.logger,
		store:       cfg.store,
		clock:       cfg.clock,
		scheduler:   newScheduler(cfg.clock),
		lifecycle:   newLifecycle(),
		deadLetters: newDeadLetterService(cfg.logger, cfg.store, cfg.dlqCapacity, cfg.onDeadLetter),
		waiters:     newWaiterSet(),
	}
	bus.router.Store(newRouterState())
	assert(bus.lifecycle != nil, "New: nil lifecycle")
	assert(bus.scheduler != nil, "New: nil scheduler")
	assert(bus.deadLetters != nil, "New: nil dead-letter service")
	assert(bus.waiters != nil, "New: nil waiter set")
	bus.scheduler.start()
	return bus
}

// Subscribe registers handler for a topic pattern. It returns an error for
// invalid patterns, a duplicate name/durable name, or after shutdown.
func (b *Bus) Subscribe(topic string, handler HandlerFunc, opts ...SubscriptionOption) (*Subscription, error) {
	if handler == nil {
		return nil, errors.New("eventbus: nil handler")
	}
	if err := validatePattern(topic); err != nil {
		return nil, err
	}
	cfg := defaultSubscriptionConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.durable != "" && b.store == nil {
		return nil, fmt.Errorf("eventbus: durable subscription %q requires a store", cfg.durable)
	}

	release, ok := b.lifecycle.beginSubscribe()
	if !ok {
		return nil, ErrBusClosed
	}
	defer release()

	b.routerMu.Lock()
	state := b.router.Load()
	current := state.registry
	var id string
	for {
		b.seq++
		id = fmt.Sprintf("sub-%d", b.seq)
		if !current.hasName(id) {
			break
		}
	}
	if cfg.name != "" && current.hasName(cfg.name) {
		b.routerMu.Unlock()
		return nil, fmt.Errorf("eventbus: duplicate subscription name %q", cfg.name)
	}
	if cfg.durable != "" && current.durableByName(cfg.durable) != nil {
		b.routerMu.Unlock()
		return nil, fmt.Errorf("eventbus: duplicate durable subscription name %q", cfg.durable)
	}

	sub := newSubscription(b, id, b.seq, topic, handler, cfg)
	assert(sub != nil, "Subscribe: newSubscription returned nil")
	assert(sub.spec.id == id, "Subscribe: subscription id mismatch")
	assert(sub.spec.name != "", "Subscribe: subscription has no display name")
	b.router.Store(state.withSubscribed(sub))
	b.routerMu.Unlock()

	for _, worker := range sub.workers {
		b.lifecycle.addWorker()
		go worker.run()
	}
	b.log.Debug("subscription added",
		"subscription", sub.spec.name, "topic", topic,
		"group", sub.spec.group, "durable", sub.spec.durable, "workers", len(sub.workers))
	return sub, nil
}

func (b *Bus) removeSubscription(sub *Subscription) {
	b.routerMu.Lock()
	state := b.router.Load()
	b.router.Store(state.withoutSubscription(sub))
	b.routerMu.Unlock()
	b.log.Debug("subscription removed", "subscription", sub.spec.name, "topic", sub.spec.topic)
}

// Subscriptions returns a snapshot of the registered subscriptions.
func (b *Bus) Subscriptions() []*Subscription {
	return b.router.Load().registry.snapshot()
}

// Store returns the configured durable store, or nil.
func (b *Bus) Store() Store { return b.store }

// Closed reports whether shutdown has started.
func (b *Bus) Closed() bool { return b.lifecycle.isClosed() }

// Publish delivers event asynchronously. Every matching subscription receives
// its own value. Publish blocks only while a subscriber queue is full and its
// policy is BackpressureBlock, or while the store persists the event. The
// returned error reports enqueue failures and store errors, not handler errors.
//
// The caller's Event value is never modified. If ID or Timestamp is empty, the
// generated values exist only on the delivered copy; use NewEvent (or set them
// explicitly) when the caller needs the ID afterwards.
func (b *Bus) Publish(ctx context.Context, event Event) error {
	_, err := b.publish(ctx, event, false)
	return err
}

// PublishSync delivers event and waits until every selected subscription has
// acknowledged, dead-lettered or dropped it. The results are returned in
// completion order. The error aggregates delivery failures.
func (b *Bus) PublishSync(ctx context.Context, event Event) ([]DeliveryResult, error) {
	return b.publish(ctx, event, true)
}

func (b *Bus) publish(ctx context.Context, event Event, wait bool) ([]DeliveryResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	event = b.normalizeEvent(event)
	assert(event.ID != "", "publish: normalized event has no id")
	assert(!event.Timestamp.IsZero(), "publish: normalized event has no timestamp")
	if err := event.Validate(); err != nil {
		return nil, err
	}
	if !b.lifecycle.beginPublish() {
		return nil, ErrBusClosed
	}
	defer b.lifecycle.endPublish()

	targets := b.targetsFor(event)
	if len(targets) == 0 {
		b.stats.published.Add(1)
		b.stats.unmatched.Add(1)
		b.log.Debug("event has no subscribers", "topic", event.Topic, "event_id", event.ID)
		return nil, nil
	}

	assert(len(targets) > 0, "publish: empty target list after zero check")
	var durableTargets []string
	for _, sub := range targets {
		assert(sub != nil, "publish: nil target subscription")
		if sub.spec.durable != "" {
			durableTargets = append(durableTargets, sub.spec.durable)
			assert(b.store != nil, "publish: durable subscription without a store")
		}
	}
	if len(durableTargets) > 0 {
		// Fail at the publish boundary, before routing/enqueueing, rather than
		// discovering an unserializable payload inside the store.
		if _, err := event.PayloadBytes(); err != nil {
			return nil, fmt.Errorf("eventbus: durable event %q payload is not JSON-serializable: %w", event.ID, err)
		}
		if err := b.store.Append(event, durableTargets); err != nil {
			return nil, fmt.Errorf("eventbus: persist event %q: %w", event.ID, err)
		}
	}
	b.stats.published.Add(1)

	var waiterID uint64
	if wait {
		waiterID = b.waiters.add(len(targets))
		assert(waiterID != 0, "publish: waiter id is zero")
	}

	var enqueueFailures []error
	for _, sub := range targets {
		// Reserve the in-flight slot before the send so a fast worker cannot
		// make the counter dip below zero.
		b.stats.inFlight.Add(1)
		sub.stats.inFlight.Add(1)
		j := job{
			delivery: Delivery{
				Event:            event,
				SubscriptionID:   sub.spec.id,
				SubscriptionName: sub.spec.name,
			},
			sub:    sub,
			waiter: waiterID,
		}
		if err := sub.enqueue(ctx, j); err != nil {
			b.recordRejected(sub, event, waiterID, err)
			enqueueFailures = append(enqueueFailures,
				fmt.Errorf("subscriber %q: %w", sub.spec.name, err))
		}
	}

	if !wait {
		if len(enqueueFailures) > 0 {
			return nil, &PublishError{Topic: event.Topic, Failures: enqueueFailures}
		}
		return nil, nil
	}

	results, waitErr := b.waiters.wait(ctx, waiterID)
	b.waiters.release(waiterID)
	failures := make([]error, 0, len(results)+1)
	for _, result := range results {
		if result.Err != nil && !result.Skipped {
			failures = append(failures, fmt.Errorf("subscriber %q: %w", result.SubscriptionName, result.Err))
		}
	}
	if waitErr != nil {
		failures = append(failures, waitErr)
	}
	if len(failures) > 0 {
		return results, &PublishError{Topic: event.Topic, Failures: failures}
	}
	return results, nil
}

func (b *Bus) normalizeEvent(event Event) Event {
	if event.ID == "" {
		event = event.WithID(NewID())
	}
	if event.Timestamp.IsZero() {
		event = event.WithTimestamp(b.clock.Now())
	}
	return event
}

// targetsFor is the edge policy step: evaluate user filters, then commit a pure
// plan against the current immutable router state. Filters run outside the
// router lock; if the state changed while they ran, the plan is recomputed.
func (b *Bus) targetsFor(event Event) []*Subscription {
	for {
		state := b.router.Load()
		assert(state != nil, "targetsFor: nil router state")
		matched := state.registry.matching(event.Topic)
		if len(matched) == 0 {
			return nil
		}

		allowed := make(map[string]bool, len(matched))
		var filtered []*Subscription
		for _, sub := range matched {
			if sub.spec.filter != nil && !b.filterAllows(sub, event) {
				filtered = append(filtered, sub)
				continue
			}
			allowed[sub.spec.id] = true
		}

		b.routerMu.Lock()
		if b.router.Load() != state {
			b.routerMu.Unlock()
			continue
		}
		plan := buildPlan(matched, state.status, allowed, state.cursors)
		assert(len(plan.targets) <= len(matched), "targetsFor: plan exceeds candidates")
		if plan.cursorsMoved {
			b.router.Store(state.withCursors(plan.cursors))
		}
		b.routerMu.Unlock()

		for _, sub := range filtered {
			b.recordFiltered(sub)
		}
		return plan.targets
	}
}

func (b *Bus) setPaused(id string, paused bool) {
	b.routerMu.Lock()
	state := b.router.Load()
	if !state.has(id) {
		b.routerMu.Unlock()
		return
	}
	b.router.Store(state.withPaused(id, paused))
	b.routerMu.Unlock()
}

func (b *Bus) recordFiltered(sub *Subscription) {
	b.stats.skipped.Add(1)
	sub.stats.skipped.Add(1)
}

func (b *Bus) filterAllows(sub *Subscription, event Event) (allowed bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			b.log.Error("subscription filter panicked, treating event as filtered",
				"subscription", sub.spec.name, "event_id", event.ID, "panic", recovered)
			allowed = false
		}
	}()
	return sub.spec.filter(event)
}

func (b *Bus) jitter() float64 {
	return rand.Float64()*2 - 1
}

// Recover loads unacknowledged events from the store and enqueues them to the
// matching durable subscriptions. Durable subscriptions must be registered
// before calling Recover. Targets that are not currently registered stay in the
// store so they can be recovered by a later process.
//
// Recover is asynchronous: it returns as soon as the events are enqueued. It
// returns the number of deliveries scheduled.
//
// Recover is intended to be called once during startup, after durable
// subscriptions are registered and before accepting live traffic. It is not a
// concurrency-safe replacement for a subscription: calling it while the same
// event is being delivered can cause an extra at-least-once delivery.
func (b *Bus) Recover(ctx context.Context) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if b.store == nil {
		return 0, nil
	}
	if !b.lifecycle.beginPublish() {
		return 0, ErrBusClosed
	}
	defer b.lifecycle.endPublish()

	pending, err := b.store.Pending(ctx)
	if err != nil {
		return 0, fmt.Errorf("eventbus: load pending events: %w", err)
	}

	deliveries := 0
	router := b.router.Load()
	reg := router.registry
	for _, record := range pending {
		if err := ctx.Err(); err != nil {
			return deliveries, err
		}
		assert(record.Event.ID != "", "Recover: pending event has no id")
		for _, target := range record.Targets {
			assert(target != "", "Recover: empty durable target")
			sub := reg.durableByName(target)
			if sub == nil {
				b.log.Warn("durable subscription is not registered, keeping event pending",
					"durable", target, "event_id", record.Event.ID, "topic", record.Event.Topic)
				continue
			}
			if !matchTopic(sub.spec.topic, record.Event.Topic) {
				b.log.Warn("durable subscription pattern no longer matches, keeping event pending",
					"durable", target, "pattern", sub.spec.topic,
					"topic", record.Event.Topic, "event_id", record.Event.ID)
				continue
			}
			if router.isPaused(sub.spec.id) {
				b.log.Warn("durable subscription is paused, keeping event pending",
					"durable", target, "event_id", record.Event.ID)
				continue
			}
			if sub.spec.filter != nil && !b.filterAllows(sub, record.Event) {
				b.recordFiltered(sub)
				if ackErr := b.store.Ack(record.Event.ID, target); ackErr != nil {
					b.log.Error("failed to acknowledge filtered event",
						"event_id", record.Event.ID, "durable", target, "error", ackErr)
				}
				continue
			}

			b.stats.inFlight.Add(1)
			sub.stats.inFlight.Add(1)
			recovered := job{
				delivery: Delivery{
					Event:            record.Event,
					SubscriptionID:   sub.spec.id,
					SubscriptionName: sub.spec.name,
				},
				sub: sub,
			}
			if err := sub.enqueue(ctx, recovered); err != nil {
				b.recordRejected(sub, record.Event, 0, err)
				b.log.Error("failed to enqueue recovered event",
					"durable", target, "event_id", record.Event.ID, "error", err)
				continue
			}
			deliveries++
		}
	}
	if deliveries > 0 {
		b.log.Info("recovered pending events", "deliveries", deliveries)
	}
	return deliveries, nil
}

// Shutdown stops accepting publishes, drains queued deliveries described by
// ctx, then closes the store. If ctx expires, in-flight handlers are cancelled
// (their context is cancelled) and unacknowledged durable events remain in the
// store for the next Recover. Shutdown is idempotent.
//
// Shutdown must not be called from inside a handler or a dead-letter callback:
// those run on worker goroutines and would wait for themselves. A handler that
// ignores context cancellation can also delay the return past ctx.
func (b *Bus) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	b.shutdownOnce.Do(func() {
		b.lifecycle.stopAccepting()

		var errs []error
		if err := b.lifecycle.waitPublishers(ctx); err != nil {
			errs = append(errs, fmt.Errorf("eventbus: waiting for publishers: %w", err))
			b.lifecycle.cancelAll()
			// Publishers only do store I/O and enqueueing, both of which unblock
			// promptly once stopCh is closed. Wait so the store is not closed
			// underneath an in-flight append.
			b.lifecycle.waitPublishersForever()
		}

		b.lifecycle.stopWorkers()
		if err := b.lifecycle.waitWorkers(ctx); err != nil {
			errs = append(errs, fmt.Errorf("eventbus: draining deliveries: %w", err))
			b.lifecycle.cancelAll()
			// Handlers are expected to honor context cancellation; wait for
			// them so the store is not closed underneath an active handler.
			b.lifecycle.waitWorkersForever()
		}

		b.scheduler.close()

		if b.store != nil {
			if err := b.store.Close(); err != nil {
				errs = append(errs, fmt.Errorf("eventbus: closing store: %w", err))
			}
		}
		b.lifecycle.cancelAll()

		err := errors.Join(errs...)
		b.shutdownMu.Lock()
		b.shutdownErr = err
		b.shutdownMu.Unlock()
		b.log.Info("event bus stopped",
			"delivered", b.stats.delivered.Load(),
			"failed", b.stats.failed.Load(),
			"dead_lettered", b.stats.deadLettered.Load(),
			"error", err)
	})

	b.shutdownMu.Lock()
	defer b.shutdownMu.Unlock()
	return b.shutdownErr
}

// Close is Shutdown with a 30 second grace period. It may take longer if a
// handler ignores context cancellation.
func (b *Bus) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return b.Shutdown(ctx)
}

// Stats returns a snapshot of bus counters.
func (b *Bus) Stats() BusStats {
	subs := b.router.Load().registry.snapshot()
	queued := 0
	for _, sub := range subs {
		queued += sub.queueDepth()
	}
	stats := BusStats{
		Published:          b.stats.published.Load(),
		Delivered:          b.stats.delivered.Load(),
		Failed:             b.stats.failed.Load(),
		Retried:            b.stats.retried.Load(),
		DeadLettered:       b.stats.deadLettered.Load(),
		Dropped:            b.stats.dropped.Load(),
		Skipped:            b.stats.skipped.Load(),
		Unmatched:          b.stats.unmatched.Load(),
		Abandoned:          b.stats.abandoned.Load(),
		InFlight:           b.stats.inFlight.Load(),
		Queued:             queued,
		Subscriptions:      len(subs),
		ScheduledRetries:   b.scheduler.pendingCount(),
		DeadLetters:        b.DeadLetterCount(),
		DeadLettersDropped: b.deadLetters.dropped(),
		Closed:             b.lifecycle.isClosed(),
	}
	assert(stats.InFlight >= 0, "Stats: negative in-flight count")
	assert(stats.Queued >= 0, "Stats: negative queued count")
	return stats
}

// DeadLetters returns a snapshot of the dead-letter store, oldest first.
func (b *Bus) DeadLetters() []DeadLetter { return b.deadLetters.list() }

// DeadLetterCount returns the number of stored dead letters.
func (b *Bus) DeadLetterCount() int { return b.deadLetters.count() }

// ReplayDeadLetter republishes a dead letter and removes it from the queue on
// success. The event keeps its ID and headers; Attempt restarts at 1.
func (b *Bus) ReplayDeadLetter(ctx context.Context, id string) error {
	letter, ok := b.deadLetters.get(id)
	if !ok {
		return fmt.Errorf("eventbus: dead letter %q not found", id)
	}
	if err := b.Publish(ctx, letter.Event); err != nil {
		return fmt.Errorf("eventbus: replay dead letter %q: %w", id, err)
	}
	b.deadLetters.remove(id)
	return nil
}

// PurgeDeadLetters clears the dead-letter queues and returns the number of
// removed entries.
func (b *Bus) PurgeDeadLetters() int { return b.deadLetters.purge() }
