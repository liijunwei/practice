package eventbus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"sort"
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

	// lifecycle guards the closed flag and the WaitGroup Add/Wait handshake.
	// Publishers hold it only for the duration of beginPublish.
	lifecycle sync.RWMutex
	closed    atomic.Bool
	publishWG sync.WaitGroup

	// registry is an immutable snapshot swapped atomically on subscribe and
	// unsubscribe. Publish never locks to read it. seq is guarded by lifecycle.
	registry atomic.Pointer[registry]
	seq      uint64

	groupMu sync.Mutex
	groups  map[string]*groupCounter

	stopCh     chan struct{}
	workerStop chan struct{}
	runCtx     context.Context
	cancel     context.CancelFunc
	workers    sync.WaitGroup

	dlq   *deadLetterQueue
	stats counters

	shutdownOnce sync.Once
	shutdownMu   sync.Mutex
	shutdownErr  error
}

type groupCounter struct {
	next atomic.Uint64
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
	cfg.defaultRetry = cfg.defaultRetry.normalized()

	ctx, cancel := context.WithCancel(context.Background())
	bus := &Bus{
		cfg:        cfg,
		log:        cfg.logger,
		store:      cfg.store,
		groups:     make(map[string]*groupCounter),
		stopCh:     make(chan struct{}),
		workerStop: make(chan struct{}),
		runCtx:     ctx,
		cancel:     cancel,
		dlq:        newDeadLetterQueue(cfg.dlqCapacity, cfg.onDeadLetter),
	}
	bus.registry.Store(newRegistry())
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

	b.lifecycle.Lock()
	defer b.lifecycle.Unlock()
	if b.closed.Load() {
		return nil, ErrBusClosed
	}

	current := b.registry.Load()
	var id string
	for {
		b.seq++
		id = fmt.Sprintf("sub-%d", b.seq)
		if !current.hasName(id) {
			break
		}
	}
	if cfg.name != "" && current.hasName(cfg.name) {
		return nil, fmt.Errorf("eventbus: duplicate subscription name %q", cfg.name)
	}
	if cfg.durable != "" && current.durableByName(cfg.durable) != nil {
		return nil, fmt.Errorf("eventbus: duplicate durable subscription name %q", cfg.durable)
	}

	sub := newSubscription(b, id, b.seq, topic, handler, cfg)
	b.registry.Store(current.add(sub))
	for _, worker := range sub.workers {
		b.workers.Add(1)
		go worker.run()
	}
	b.log.Debug("subscription added",
		"subscription", sub.spec.name, "topic", topic,
		"group", sub.spec.group, "durable", sub.spec.durable, "workers", len(sub.workers))
	return sub, nil
}

func (b *Bus) removeSubscription(sub *Subscription) {
	b.lifecycle.Lock()
	current := b.registry.Load()
	b.registry.Store(current.remove(sub))
	b.lifecycle.Unlock()
	b.log.Debug("subscription removed", "subscription", sub.spec.name, "topic", sub.spec.topic)
}

// Subscriptions returns a snapshot of the registered subscriptions.
func (b *Bus) Subscriptions() []*Subscription {
	return b.registry.Load().snapshot()
}

// Store returns the configured durable store, or nil.
func (b *Bus) Store() Store { return b.store }

// Closed reports whether shutdown has started.
func (b *Bus) Closed() bool { return b.closed.Load() }

// beginPublish reserves a publisher slot and reports whether publishing is
// still allowed. It closes the Add/Wait race with Shutdown by holding the read
// side of the lifecycle lock while calling WaitGroup.Add.
func (b *Bus) beginPublish() bool {
	b.lifecycle.RLock()
	defer b.lifecycle.RUnlock()
	if b.closed.Load() {
		return false
	}
	b.publishWG.Add(1)
	return true
}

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
	if err := validateTopic(event.Topic); err != nil {
		return nil, err
	}
	event = normalizeEvent(event)
	if !b.beginPublish() {
		return nil, ErrBusClosed
	}
	defer b.publishWG.Done()

	targets := b.targetsFor(event)
	if len(targets) == 0 {
		b.stats.published.Add(1)
		b.stats.unmatched.Add(1)
		b.log.Debug("event has no subscribers", "topic", event.Topic, "event_id", event.ID)
		return nil, nil
	}

	var durableTargets []string
	for _, sub := range targets {
		if sub.spec.durable != "" {
			durableTargets = append(durableTargets, sub.spec.durable)
		}
	}
	if b.store != nil && len(durableTargets) > 0 {
		if err := b.store.Append(event, durableTargets); err != nil {
			return nil, fmt.Errorf("eventbus: persist event %q: %w", event.ID, err)
		}
	}
	b.stats.published.Add(1)

	var tracker *deliveryTracker
	if wait {
		tracker = newDeliveryTracker(len(targets))
	}

	var enqueueFailures []error
	for _, sub := range targets {
		// Reserve the in-flight slot before the send so a fast worker cannot
		// make the counter dip below zero.
		b.stats.inFlight.Add(1)
		sub.stats.inFlight.Add(1)
		if err := sub.enqueue(ctx, &job{event: event, sub: sub, tracker: tracker}); err != nil {
			b.recordRejected(sub, event, tracker, err)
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

	results, waitErr := tracker.wait(ctx)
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

func normalizeEvent(event Event) Event {
	if event.ID == "" {
		event = event.WithID(NewID())
	}
	if event.Timestamp.IsZero() {
		event = event.WithTimestamp(time.Now())
	}
	return event
}

// targetsFor is the edge policy step: it reads the immutable registry snapshot,
// applies user filters and edge liveness, resolves queue groups and orders the
// result by priority. Matching itself (registry.matching) is pure.
func (b *Bus) targetsFor(event Event) []*Subscription {
	matched := b.registry.Load().matching(event.Topic)
	if len(matched) == 0 {
		return nil
	}

	selected := make([]*Subscription, 0, len(matched))
	var groupOrder []string
	groups := make(map[string][]*Subscription, 2)
	for _, sub := range matched {
		if !sub.active.Load() || sub.paused.Load() {
			continue
		}
		if sub.spec.filter != nil && !b.filterAllows(sub, event) {
			b.recordFiltered(sub)
			continue
		}
		if sub.spec.group == "" {
			selected = append(selected, sub)
			continue
		}
		key := sub.spec.topic + "\x00" + sub.spec.group
		if _, ok := groups[key]; !ok {
			groupOrder = append(groupOrder, key)
		}
		groups[key] = append(groups[key], sub)
	}

	for _, key := range groupOrder {
		members := groups[key]
		counter := b.groupCounter(key)
		index := int((counter.next.Add(1) - 1) % uint64(len(members)))
		selected = append(selected, members[index])
	}

	sort.SliceStable(selected, func(i, j int) bool {
		if selected[i].spec.priority != selected[j].spec.priority {
			return selected[i].spec.priority > selected[j].spec.priority
		}
		return selected[i].spec.seq < selected[j].spec.seq
	})
	return selected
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

func (b *Bus) groupCounter(key string) *groupCounter {
	b.groupMu.Lock()
	defer b.groupMu.Unlock()
	counter, ok := b.groups[key]
	if !ok {
		counter = &groupCounter{}
		b.groups[key] = counter
	}
	return counter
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
	if !b.beginPublish() {
		return 0, ErrBusClosed
	}
	defer b.publishWG.Done()

	pending, err := b.store.Pending(ctx)
	if err != nil {
		return 0, fmt.Errorf("eventbus: load pending events: %w", err)
	}

	deliveries := 0
	reg := b.registry.Load()
	for _, record := range pending {
		if err := ctx.Err(); err != nil {
			return deliveries, err
		}
		for _, target := range record.Targets {
			sub := reg.durableByName(target)
			if sub == nil || !sub.active.Load() {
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
			if sub.paused.Load() {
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
			if err := sub.enqueue(ctx, &job{event: record.Event, sub: sub}); err != nil {
				b.recordRejected(sub, record.Event, nil, err)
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
		b.lifecycle.Lock()
		b.closed.Store(true)
		close(b.stopCh)
		b.lifecycle.Unlock()

		var errs []error
		if err := waitGroup(ctx, &b.publishWG); err != nil {
			errs = append(errs, fmt.Errorf("eventbus: waiting for publishers: %w", err))
			b.cancel()
			// Publishers only do store I/O and enqueueing, both of which unblock
			// promptly once stopCh is closed. Wait so the store is not closed
			// underneath an in-flight append.
			b.publishWG.Wait()
		}

		close(b.workerStop)
		if err := waitGroup(ctx, &b.workers); err != nil {
			errs = append(errs, fmt.Errorf("eventbus: draining deliveries: %w", err))
			b.cancel()
			// Handlers are expected to honor context cancellation; wait for
			// them so the store is not closed underneath an active handler.
			b.workers.Wait()
		}

		if b.store != nil {
			if err := b.store.Close(); err != nil {
				errs = append(errs, fmt.Errorf("eventbus: closing store: %w", err))
			}
		}
		b.cancel()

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
	subs := b.registry.Load().snapshot()
	queued := 0
	for _, sub := range subs {
		queued += sub.queueDepth()
	}
	return BusStats{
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
		DeadLetters:        b.dlq.len(),
		DeadLettersDropped: b.dlq.droppedCount(),
		Closed:             b.closed.Load(),
	}
}

// DeadLetters returns a snapshot of the dead-letter queue, oldest first.
func (b *Bus) DeadLetters() []DeadLetter { return b.dlq.list() }

// DeadLetterCount returns the number of entries in the dead-letter queue.
func (b *Bus) DeadLetterCount() int { return b.dlq.len() }

// ReplayDeadLetter republishes a dead letter and removes it from the queue on
// success. The event keeps its ID and headers; Attempt restarts at 1.
func (b *Bus) ReplayDeadLetter(ctx context.Context, id string) error {
	letter, ok := b.dlq.get(id)
	if !ok {
		return fmt.Errorf("eventbus: dead letter %q not found", id)
	}
	event := letter.Event.WithAttempt(0)
	if err := b.Publish(ctx, event); err != nil {
		return fmt.Errorf("eventbus: replay dead letter %q: %w", id, err)
	}
	b.dlq.remove(id)
	return nil
}

// PurgeDeadLetters clears the dead-letter queue and returns the number of
// removed entries.
func (b *Bus) PurgeDeadLetters() int { return b.dlq.purge() }

// Request publishes a request event and waits for a reply produced with
// Respond. reply-to and correlation headers are set automatically. The wait is
// bounded by ctx, or by WithRequestTimeout (default 5s) when ctx has no
// deadline.
func (b *Bus) Request(ctx context.Context, topic string, payload any, opts ...RequestOption) (Event, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := requestConfig{timeout: defaultRequestTimeout}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && cfg.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.timeout)
		defer cancel()
	}

	replyTopic := "_reply." + NewID()
	responses := make(chan Event, 1)
	sub, err := b.Subscribe(replyTopic, func(_ context.Context, event Event) error {
		select {
		case responses <- event:
		default:
		}
		return nil
	}, WithBufferSize(1), WithConcurrency(1))
	if err != nil {
		return Event{}, err
	}
	defer sub.Unsubscribe()

	request := NewEvent(topic, payload).
		WithHeader(HeaderReplyTo, replyTopic).
		WithHeader(HeaderCorrelationID, NewID())
	if err := b.Publish(ctx, request); err != nil {
		return Event{}, err
	}

	select {
	case response := <-responses:
		return response, nil
	case <-ctx.Done():
		return Event{}, fmt.Errorf("%w: %w", ErrRequestTimeout, ctx.Err())
	case <-b.stopCh:
		return Event{}, ErrBusClosed
	}
}

// Respond publishes a reply to the request's reply-to topic.
func (b *Bus) Respond(ctx context.Context, request Event, payload any) error {
	replyTo := request.GetHeader(HeaderReplyTo)
	if replyTo == "" {
		return ErrNoReplyTo
	}
	response := NewEvent(replyTo, payload).WithHeader(
		HeaderCorrelationID, request.GetHeader(HeaderCorrelationID))
	if traceID := request.GetHeader(HeaderTraceID); traceID != "" {
		response = response.WithHeader(HeaderTraceID, traceID)
	}
	return b.Publish(ctx, response)
}
