package eventbus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Bus is the event bus. Create one with New and stop it with Shutdown or Close.
// All methods are safe for concurrent use.
type Bus struct {
	log          *slog.Logger
	store        Store
	middleware   []Middleware
	defaultRetry RetryPolicy
	onDeadLetter func(DeadLetter)

	mu          sync.RWMutex
	closed      bool
	subs        []*Subscription
	durableSubs map[string]*Subscription
	seq         uint64
	publishWG   sync.WaitGroup

	routeEpoch atomic.Int64
	routeCache sync.Map // topic -> *routeEntry
	routeCount atomic.Int64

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

type routeEntry struct {
	epoch int64
	subs  []*Subscription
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
	ctx, cancel := context.WithCancel(context.Background())
	bus := &Bus{
		log:          cfg.logger,
		store:        cfg.store,
		middleware:   cfg.middleware,
		defaultRetry: cfg.defaultRetry.normalized(),
		onDeadLetter: cfg.onDeadLetter,
		durableSubs:  make(map[string]*Subscription),
		groups:       make(map[string]*groupCounter),
		stopCh:       make(chan struct{}),
		workerStop:   make(chan struct{}),
		runCtx:       ctx,
		cancel:       cancel,
		dlq:          newDeadLetterQueue(cfg.dlqCapacity, cfg.onDeadLetter),
	}
	bus.routeEpoch.Store(1)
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

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, ErrBusClosed
	}
	if cfg.name != "" {
		for _, existing := range b.subs {
			if existing.name == cfg.name {
				return nil, fmt.Errorf("eventbus: duplicate subscription name %q", cfg.name)
			}
		}
	}
	if cfg.durable != "" {
		if _, ok := b.durableSubs[cfg.durable]; ok {
			return nil, fmt.Errorf("eventbus: duplicate durable subscription name %q", cfg.durable)
		}
	}

	var id string
	for {
		b.seq++
		id = fmt.Sprintf("sub-%d", b.seq)
		collision := false
		for _, existing := range b.subs {
			if existing.name == id {
				collision = true
				break
			}
		}
		if !collision {
			break
		}
	}
	sub := newSubscription(b, id, b.seq, topic, handler, cfg)
	b.subs = append(b.subs, sub)
	if sub.durable != "" {
		b.durableSubs[sub.durable] = sub
		if sub.group != "" {
			b.log.Warn("durable subscription is also in a queue group; Recover requires the same member name to be registered",
				"subscription", sub.displayName(), "durable", sub.durable, "group", sub.group)
		}
	}
	b.routeEpoch.Add(1)
	for _, w := range sub.workers {
		b.workers.Add(1)
		go w.run()
	}
	b.log.Debug("subscription added",
		"subscription", sub.displayName(), "topic", topic,
		"group", sub.group, "durable", sub.durable, "workers", len(sub.workers))
	return sub, nil
}

func (b *Bus) removeSubscription(sub *Subscription) {
	b.mu.Lock()
	for i, existing := range b.subs {
		if existing == sub {
			b.subs = append(b.subs[:i], b.subs[i+1:]...)
			break
		}
	}
	if sub.durable != "" && b.durableSubs[sub.durable] == sub {
		delete(b.durableSubs, sub.durable)
	}
	b.routeEpoch.Add(1)
	b.mu.Unlock()
	b.log.Debug("subscription removed", "subscription", sub.displayName(), "topic", sub.topic)
}

// Subscriptions returns a snapshot of the registered subscriptions.
func (b *Bus) Subscriptions() []*Subscription {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]*Subscription, len(b.subs))
	copy(out, b.subs)
	return out
}

func (b *Bus) durableSubscription(name string) *Subscription {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.durableSubs[name]
}

// Store returns the configured durable store, or nil.
func (b *Bus) Store() Store { return b.store }

// Closed reports whether shutdown has started.
func (b *Bus) Closed() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.closed
}

// Publish delivers event asynchronously. Every matching subscription receives
// its own copy. Publish blocks only while a subscriber queue is full and its
// policy is BackpressureBlock, or while the store persists the event. The
// returned error reports enqueue failures and store errors, not handler errors.
func (b *Bus) Publish(ctx context.Context, event *Event) error {
	_, err := b.publish(ctx, event, false)
	return err
}

// PublishSync delivers event and waits until every selected subscription has
// acknowledged, dead-lettered or dropped it. The results are returned in
// completion order. The error aggregates delivery failures.
func (b *Bus) PublishSync(ctx context.Context, event *Event) ([]DeliveryResult, error) {
	return b.publish(ctx, event, true)
}

func (b *Bus) publish(ctx context.Context, event *Event, wait bool) ([]DeliveryResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if event == nil {
		return nil, errors.New("eventbus: nil event")
	}
	if err := validateTopic(event.Topic); err != nil {
		return nil, err
	}
	// Take ownership of a copy: callers may keep using (or mutate) their event
	// after Publish returns, and all delivery goroutines read this copy.
	ev := event.Clone()
	if ev.ID == "" {
		ev.ID = NewID()
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now()
	}
	if ev.Headers == nil {
		ev.Headers = make(map[string]string, 2)
	}

	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return nil, ErrBusClosed
	}
	b.publishWG.Add(1)
	b.mu.RUnlock()
	defer b.publishWG.Done()

	targets := b.targetsFor(ev)
	if len(targets) == 0 {
		b.stats.published.Add(1)
		b.stats.unmatched.Add(1)
		b.log.Debug("event has no subscribers", "topic", ev.Topic, "event_id", ev.ID)
		return nil, nil
	}

	var durableTargets []string
	for _, sub := range targets {
		if sub.durable != "" {
			durableTargets = append(durableTargets, sub.durable)
		}
	}
	if b.store != nil && len(durableTargets) > 0 {
		snapshot := ev.Clone()
		snapshot.Attempt = 0
		if err := b.store.Append(snapshot, durableTargets); err != nil {
			return nil, fmt.Errorf("eventbus: persist event %q: %w", ev.ID, err)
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
		j := &job{event: ev, sub: sub, tracker: tracker, durableName: sub.durable}
		if err := sub.enqueue(ctx, j); err != nil {
			b.stats.inFlight.Add(-1)
			sub.stats.inFlight.Add(-1)
			b.stats.dropped.Add(1)
			sub.stats.dropped.Add(1)
			if sub.durable != "" && errors.Is(err, ErrDropped) {
				// BackpressureDrop is an explicit decision to lose the event.
				// Other enqueue failures leave the durable entry pending so a
				// later Recover can redeliver it.
				_ = b.ackStore(ev.ID, sub.durable)
			}
			wrapped := fmt.Errorf("subscriber %q: %w", sub.displayName(), err)
			enqueueFailures = append(enqueueFailures, wrapped)
			if tracker != nil {
				tracker.add(DeliveryResult{
					SubscriptionID:   sub.id,
					SubscriptionName: sub.displayName(),
					Dropped:          true,
					Err:              err,
				})
			}
			continue
		}
	}

	if !wait {
		if len(enqueueFailures) > 0 {
			return nil, &PublishError{Topic: ev.Topic, Failures: enqueueFailures}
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
		return results, &PublishError{Topic: ev.Topic, Failures: failures}
	}
	return results, nil
}

func (b *Bus) targetsFor(event *Event) []*Subscription {
	matched := b.matchSubscriptions(event.Topic)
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
		if sub.filter != nil && !b.filterAllows(sub, event) {
			b.stats.skipped.Add(1)
			sub.stats.skipped.Add(1)
			continue
		}
		if sub.group == "" {
			selected = append(selected, sub)
			continue
		}
		key := sub.topic + "\x00" + sub.group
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
		if selected[i].priority != selected[j].priority {
			return selected[i].priority > selected[j].priority
		}
		return selected[i].seq < selected[j].seq
	})
	return selected
}

func (b *Bus) filterAllows(sub *Subscription, event *Event) (allowed bool) {
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("subscription filter panicked, treating event as filtered",
				"subscription", sub.displayName(), "event_id", event.ID, "panic", r)
			allowed = false
		}
	}()
	return sub.filter(event)
}

func (b *Bus) matchSubscriptions(topic string) []*Subscription {
	epoch := b.routeEpoch.Load()
	if cached, ok := b.routeCache.Load(topic); ok {
		if entry, ok := cached.(*routeEntry); ok && entry.epoch == epoch {
			return entry.subs
		}
	}

	b.mu.RLock()
	subs := make([]*Subscription, 0, len(b.subs))
	for _, sub := range b.subs {
		if matchTopic(sub.topic, topic) {
			subs = append(subs, sub)
		}
	}
	b.mu.RUnlock()

	b.routeCache.Store(topic, &routeEntry{epoch: epoch, subs: subs})
	if b.routeCount.Add(1) > 8192 {
		// High-cardinality topics (for example "_reply.<random>" or per-tenant
		// topics) must not grow the cache without bound. Dropping the whole
		// cache is cheap compared to leaking one entry per topic forever.
		b.routeCache.Range(func(key, _ any) bool {
			b.routeCache.Delete(key)
			return true
		})
		b.routeCount.Store(0)
	}
	return subs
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

func (b *Bus) ackStore(eventID, target string) error {
	if b.store == nil {
		return nil
	}
	return b.store.Ack(eventID, target)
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
	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return 0, ErrBusClosed
	}
	b.publishWG.Add(1)
	b.mu.RUnlock()
	defer b.publishWG.Done()

	pending, err := b.store.Pending(ctx)
	if err != nil {
		return 0, fmt.Errorf("eventbus: load pending events: %w", err)
	}

	delivered := 0
	for _, record := range pending {
		if err := ctx.Err(); err != nil {
			return delivered, err
		}
		if record.Event == nil {
			continue
		}
		for _, target := range record.Targets {
			sub := b.durableSubscription(target)
			if sub == nil || !sub.active.Load() {
				b.log.Warn("durable subscription is not registered, keeping event pending",
					"durable", target, "event_id", record.Event.ID, "topic", record.Event.Topic)
				continue
			}
			if !matchTopic(sub.topic, record.Event.Topic) {
				b.log.Warn("durable subscription pattern no longer matches, keeping event pending",
					"durable", target, "pattern", sub.topic,
					"topic", record.Event.Topic, "event_id", record.Event.ID)
				continue
			}
			if sub.paused.Load() {
				b.log.Warn("durable subscription is paused, keeping event pending",
					"durable", target, "event_id", record.Event.ID)
				continue
			}
			if sub.filter != nil && !b.filterAllows(sub, record.Event) {
				b.stats.skipped.Add(1)
				sub.stats.skipped.Add(1)
				_ = b.ackStore(record.Event.ID, target)
				continue
			}

			b.stats.inFlight.Add(1)
			sub.stats.inFlight.Add(1)
			j := &job{event: record.Event.Clone(), sub: sub, durableName: target}
			if err := sub.enqueue(ctx, j); err != nil {
				b.stats.inFlight.Add(-1)
				sub.stats.inFlight.Add(-1)
				b.stats.dropped.Add(1)
				sub.stats.dropped.Add(1)
				b.log.Error("failed to enqueue recovered event",
					"durable", target, "event_id", record.Event.ID, "error", err)
				continue
			}
			delivered++
		}
	}
	if delivered > 0 {
		b.log.Info("recovered pending events", "deliveries", delivered)
	}
	return delivered, nil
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
		b.mu.Lock()
		b.closed = true
		close(b.stopCh)
		b.mu.Unlock()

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
	b.mu.RLock()
	subs := make([]*Subscription, len(b.subs))
	copy(subs, b.subs)
	closed := b.closed
	b.mu.RUnlock()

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
		Closed:             closed,
	}
}

// DeadLetters returns a snapshot of the dead-letter queue, oldest first.
func (b *Bus) DeadLetters() []DeadLetter { return b.dlq.list() }

// DeadLetterCount returns the number of entries in the dead-letter queue.
func (b *Bus) DeadLetterCount() int { return b.dlq.len() }

// ReplayDeadLetter republishes a dead letter and removes it from the queue on
// success. The event keeps its ID and headers; Attempt restarts at 1.
func (b *Bus) ReplayDeadLetter(ctx context.Context, id string) error {
	dl, ok := b.dlq.get(id)
	if !ok {
		return fmt.Errorf("eventbus: dead letter %q not found", id)
	}
	if dl.Event == nil {
		b.dlq.remove(id)
		return errors.New("eventbus: dead letter has no event")
	}
	event := dl.Event.Clone()
	event.Attempt = 0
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
func (b *Bus) Request(ctx context.Context, topic string, payload any, opts ...RequestOption) (*Event, error) {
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
	responses := make(chan *Event, 1)
	sub, err := b.Subscribe(replyTopic, func(_ context.Context, event *Event) error {
		select {
		case responses <- event:
		default:
		}
		return nil
	}, WithBufferSize(1), WithConcurrency(1))
	if err != nil {
		return nil, err
	}
	defer sub.Unsubscribe()

	request := NewEvent(topic, payload)
	correlationID := NewID()
	request.SetHeader(HeaderReplyTo, replyTopic)
	request.SetHeader(HeaderCorrelationID, correlationID)
	if err := b.Publish(ctx, request); err != nil {
		return nil, err
	}

	select {
	case response := <-responses:
		return response, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w", ErrRequestTimeout, ctx.Err())
	case <-b.stopCh:
		return nil, ErrBusClosed
	}
}

// Respond publishes a reply to the request's reply-to topic.
func (b *Bus) Respond(ctx context.Context, request *Event, payload any) error {
	if request == nil {
		return errors.New("eventbus: nil request")
	}
	replyTo := request.GetHeader(HeaderReplyTo)
	if replyTo == "" {
		return ErrNoReplyTo
	}
	response := NewEvent(replyTo, payload)
	response.SetHeader(HeaderCorrelationID, request.GetHeader(HeaderCorrelationID))
	if traceID := request.GetHeader(HeaderTraceID); traceID != "" {
		response.SetHeader(HeaderTraceID, traceID)
	}
	return b.Publish(ctx, response)
}
