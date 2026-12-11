package eventbus

import (
	"context"
	"runtime/debug"
	"sync"
	"sync/atomic"
)

// Subscription is the runtime handle for one registration. It owns the edge
// state (queues, workers, counters, pause flag) while its immutable description
// lives in spec.
type Subscription struct {
	bus  *Bus
	spec subscriptionSpec

	chain  HandlerFunc
	dedupe *dedupeCache

	workers []*worker
	next    atomic.Uint64

	active    atomic.Bool
	stopCh    chan struct{}
	closingCh chan struct{}
	stopOnce  sync.Once

	enqueueMu sync.RWMutex

	stats     subscriptionCounters
	lastError atomic.Value // string
}

type worker struct {
	sub *Subscription
	ch  chan job
}

func newSubscription(bus *Bus, id string, seq uint64, topic string, handler HandlerFunc, cfg subscriptionConfig) *Subscription {
	assert(bus != nil, "newSubscription: nil bus")
	assert(id != "", "newSubscription: empty id")
	assert(topic != "", "newSubscription: empty topic")
	assert(handler != nil, "newSubscription: nil handler")
	assert(cfg.concurrency > 0, "newSubscription: concurrency must be positive")
	retry := bus.cfg.defaultRetry
	if cfg.retry != nil {
		retry = cfg.retry.normalized()
	}
	name := cfg.name
	if name == "" {
		name = id
	}

	middleware := make([]Middleware, 0, len(bus.cfg.middleware)+len(cfg.middleware))
	middleware = append(middleware, bus.cfg.middleware...)
	middleware = append(middleware, cfg.middleware...)

	sub := &Subscription{
		bus: bus,
		spec: subscriptionSpec{
			id:             id,
			seq:            seq,
			topic:          topic,
			name:           name,
			durable:        cfg.durable,
			group:          cfg.group,
			priority:       cfg.priority,
			ordered:        cfg.ordered,
			filter:         cfg.filter,
			retry:          retry,
			handlerTimeout: cfg.handlerTimeout,
			backpressure:   cfg.backpressure,
		},
		chain:     Chain(handler, middleware...),
		stopCh:    make(chan struct{}),
		closingCh: make(chan struct{}),
	}
	if cfg.dedupeWindow > 0 {
		sub.dedupe = newDedupeCache(cfg.dedupeWindow, cfg.dedupeCapacity)
	}
	assert(name != "", "newSubscription: empty display name")
	assert(retry.MaxAttempts > 0, "newSubscription: retry policy has no attempts")
	sub.active.Store(true)

	perWorker := cfg.bufferSize / cfg.concurrency
	if perWorker < 1 {
		perWorker = 1
	}
	sub.workers = make([]*worker, cfg.concurrency)
	for i := range sub.workers {
		sub.workers[i] = &worker{sub: sub, ch: make(chan job, perWorker)}
		assert(sub.workers[i].ch != nil, "newSubscription: nil worker channel")
	}
	assert(len(sub.workers) > 0, "newSubscription: no workers")
	return sub
}

// ID returns the unique subscription identifier.
func (s *Subscription) ID() string { return s.spec.id }

// Topic returns the subscription pattern.
func (s *Subscription) Topic() string { return s.spec.topic }

// Name returns the display name (explicit name or ID).
func (s *Subscription) Name() string { return s.spec.name }

// Durable returns the durable name, if any.
func (s *Subscription) Durable() string { return s.spec.durable }

// Group returns the queue group, if any.
func (s *Subscription) Group() string { return s.spec.group }

// Paused reports whether the subscription is currently paused. Pause state is
// part of the immutable router snapshot, not a hidden flag on this handle.
func (s *Subscription) Paused() bool { return s.bus.router.Load().isPaused(s.spec.id) }

// Active reports whether the subscription still receives events.
func (s *Subscription) Active() bool { return s.active.Load() }

// Pause stops routing new events to the subscription. Already queued events are
// still delivered. Events published while paused are not delivered later.
func (s *Subscription) Pause() {
	if s.active.Load() {
		s.bus.setPaused(s.spec.id, true)
	}
}

// Resume re-enables routing.
func (s *Subscription) Resume() {
	if s.active.Load() {
		s.bus.setPaused(s.spec.id, false)
	}
}

// Unsubscribe removes the subscription from the bus. Already queued events are
// abandoned (and stay pending for durable subscriptions); an in-flight handler
// attempt is allowed to finish. It is not safe to call from inside the
// subscription's own handler.
func (s *Subscription) Unsubscribe() {
	assert(s.closingCh != nil && s.stopCh != nil, "Unsubscribe: nil lifecycle channel")
	if !s.active.CompareAndSwap(true, false) {
		return
	}
	// Wake publishers blocked on a full queue before waiting for them.
	close(s.closingCh)
	// Wait for enqueue calls that already passed the active check, so no send
	// can happen after stopCh is closed.
	s.enqueueMu.Lock()
	s.stopOnce.Do(func() { close(s.stopCh) })
	s.enqueueMu.Unlock()
	s.bus.removeSubscription(s)
}

// Stats returns a snapshot of the subscription counters.
func (s *Subscription) Stats() SubscriptionStats {
	stats := SubscriptionStats{
		ID:           s.spec.id,
		Topic:        s.spec.topic,
		Name:         s.spec.name,
		Durable:      s.spec.durable,
		Group:        s.spec.group,
		Priority:     s.spec.priority,
		Paused:       s.Paused(),
		Active:       s.active.Load(),
		Workers:      len(s.workers),
		QueueDepth:   s.queueDepth(),
		InFlight:     s.stats.inFlight.Load(),
		Delivered:    s.stats.delivered.Load(),
		Failed:       s.stats.failed.Load(),
		Retried:      s.stats.retried.Load(),
		Dropped:      s.stats.dropped.Load(),
		DeadLettered: s.stats.deadLettered.Load(),
		Skipped:      s.stats.skipped.Load(),
		Deduped:      s.stats.deduped.Load(),
	}
	if last := s.lastError.Load(); last != nil {
		stats.LastError, _ = last.(string)
	}
	assert(stats.InFlight >= 0, "Subscription.Stats: negative in-flight count")
	assert(stats.QueueDepth >= 0, "Subscription.Stats: negative queue depth")
	return stats
}

func (s *Subscription) recordError(err error) {
	if err == nil {
		return
	}
	s.lastError.Store(err.Error())
}

func (s *Subscription) queueDepth() int {
	total := 0
	for _, worker := range s.workers {
		total += len(worker.ch)
	}
	return total
}

func (s *Subscription) enqueue(ctx context.Context, j job) error {
	assert(j.sub == s, "enqueue: job belongs to another subscription")
	assert(j.delivery.Event.ID != "", "enqueue: event has no id")
	select {
	case <-s.closingCh:
		return ErrSubscriptionClosed
	default:
	}
	if !s.active.Load() {
		return ErrSubscriptionClosed
	}
	s.enqueueMu.RLock()
	defer s.enqueueMu.RUnlock()
	select {
	case <-s.closingCh:
		return ErrSubscriptionClosed
	default:
	}
	if !s.active.Load() {
		return ErrSubscriptionClosed
	}

	first, spread := s.targetWorkers(j.delivery.Event)
	switch s.spec.backpressure {
	case BackpressureDrop:
		if s.trySend(first, spread, j) {
			return nil
		}
		return ErrDropped
	case BackpressureError:
		if s.trySend(first, spread, j) {
			return nil
		}
		return ErrBackpressure
	default:
		if s.trySend(first, spread, j) {
			return nil
		}
		// All candidates were full at this instant. Block on the primary one;
		// for ordered keys this is required to preserve per-key order.
		worker := s.workers[first]
		select {
		case worker.ch <- j:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-s.stopCh:
			return ErrSubscriptionClosed
		case <-s.closingCh:
			return ErrSubscriptionClosed
		case <-s.bus.lifecycle.done():
			return ErrBusClosed
		}
	}
}

// targetWorkers returns the first worker to try and whether fallback workers
// are allowed. Events with a key that must stay ordered have exactly one
// eligible worker; unkeyed/unordered events may use any free worker.
func (s *Subscription) targetWorkers(event Event) (first int, spread bool) {
	assert(len(s.workers) > 0, "targetWorkers: subscription has no workers")
	if len(s.workers) == 1 {
		return 0, false
	}
	if s.spec.ordered && event.Key != "" {
		return int(hashKey(event.Key) % uint32(len(s.workers))), false
	}
	return int((s.next.Add(1) - 1) % uint64(len(s.workers))), true
}

func (s *Subscription) trySend(first int, spread bool, j job) bool {
	assert(first >= 0 && first < len(s.workers), "trySend: worker index %d out of range", first)
	if !spread {
		select {
		case s.workers[first].ch <- j:
			return true
		default:
			return false
		}
	}
	for i := 0; i < len(s.workers); i++ {
		worker := s.workers[(first+i)%len(s.workers)]
		select {
		case worker.ch <- j:
			return true
		default:
		}
	}
	return false
}

func hashKey(key string) uint32 {
	const (
		offset32 = 2166136261
		prime32  = 16777619
	)
	hash := uint32(offset32)
	for i := 0; i < len(key); i++ {
		hash ^= uint32(key[i])
		hash *= prime32
	}
	return hash
}

func (w *worker) run() {
	s := w.sub
	defer s.bus.lifecycle.workerDone()
	for {
		select {
		case j := <-w.ch:
			s.process(j)
		case <-s.stopCh:
			s.abandonQueued(w)
			return
		case <-s.bus.lifecycle.workerStop:
			// Graceful bus shutdown: drain everything that was already queued.
			for {
				select {
				case j := <-w.ch:
					s.process(j)
				default:
					return
				}
			}
		}
	}
}

// abandonQueued releases queued jobs after an unsubscribe. Unsubscribe closes
// stopCh only after every in-flight enqueue has finished, so the queue cannot
// grow anymore at this point.
func (s *Subscription) abandonQueued(w *worker) {
	for {
		select {
		case j := <-w.ch:
			s.bus.complete(j, abandonedOutcome(0, 0, ErrSubscriptionClosed, nil))
		default:
			return
		}
	}
}

// process is the only worker entry point: compute an immutable outcome, then
// let the bus edge commit it. The recover is a last-resort guard so a bug in
// the delivery loop cannot leave the in-flight counter stuck.
func (s *Subscription) process(j job) {
	outcome := func() (out deliveryOutcome) {
		defer func() {
			if recovered := recover(); recovered != nil {
				panicErr := &PanicError{Value: recovered, Stack: debug.Stack()}
				out = deliveryOutcome{status: statusAbandoned, err: panicErr, lastFailure: panicErr}
				s.bus.log.Error("delivery loop panicked",
					"subscription", s.spec.name, "event_id", j.delivery.Event.ID, "panic", recovered)
			}
		}()
		return s.deliver(j)
	}()
	s.bus.complete(j, outcome)
}

// deliver runs the retry loop and returns a value describing the final state.
// It does not mutate bus state; the side effects happen in Bus.complete.
func (s *Subscription) deliver(j job) deliveryOutcome {
	assert(j.sub == s, "deliver: job belongs to another subscription")
	assert(j.delivery.Event.ID != "", "deliver: event has no id")
	if s.bus.lifecycle.runCtx.Err() != nil {
		return abandonedOutcome(0, 0, ErrBusClosed, nil)
	}
	if s.dedupe != nil && s.dedupe.Contains(j.delivery.Event.ID) {
		return deliveryOutcome{status: statusSkipped}
	}

	attempt := 0
	failures := 0
	var lastFailure error
	for {
		attempt++
		assert(attempt > 0, "deliver: attempt overflow")
		if err := s.bus.lifecycle.runCtx.Err(); err != nil {
			return abandonedOutcome(attempt-1, failures, ErrBusClosed, lastFailure)
		}
		select {
		case <-s.stopCh:
			return abandonedOutcome(attempt-1, failures, ErrSubscriptionClosed, lastFailure)
		default:
		}

		delivery := j.delivery.WithAttempt(attempt)
		err := s.invoke(delivery)
		if err == nil {
			if s.dedupe != nil {
				s.dedupe.Add(delivery.ID)
			}
			return deliveryOutcome{
				status:      statusDelivered,
				attempts:    attempt,
				failures:    failures,
				lastFailure: lastFailure,
			}
		}

		failures++
		lastFailure = err

		// A forced shutdown or unsubscribe is not a handler failure; leave the
		// durable entry pending so it can be recovered.
		if s.bus.lifecycle.runCtx.Err() != nil {
			return abandonedOutcome(attempt, failures, ErrBusClosed, lastFailure)
		}
		select {
		case <-s.stopCh:
			return abandonedOutcome(attempt, failures, ErrSubscriptionClosed, lastFailure)
		default:
		}

		decision := decideRetry(s.spec.retry, attempt, err, s.bus.jitter())
		if !decision.Retry {
			return deliveryOutcome{
				status:      statusDeadLettered,
				attempts:    attempt,
				failures:    failures,
				err:         err,
				lastFailure: lastFailure,
			}
		}

		// The retry is a value in the scheduler, not a sleep hidden in this
		// goroutine. Ordered subscriptions still await its due time so that a
		// keyed partition preserves order; the wait is observable and injectable.
		wait := s.bus.scheduler.Schedule(delivery, s.bus.clock.Now().Add(decision.Delay))
		select {
		case <-wait.Due:
		case <-wait.Canceled:
			return abandonedOutcome(attempt, failures, ErrBusClosed, lastFailure)
		case <-s.bus.lifecycle.runCtx.Done():
			s.bus.scheduler.Cancel(wait.ID)
			return abandonedOutcome(attempt, failures, ErrBusClosed, lastFailure)
		case <-s.stopCh:
			s.bus.scheduler.Cancel(wait.ID)
			return abandonedOutcome(attempt, failures, ErrSubscriptionClosed, lastFailure)
		}
	}
}

func (s *Subscription) invoke(delivery Delivery) (err error) {
	ctx := s.bus.lifecycle.runCtx
	if s.spec.handlerTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.spec.handlerTimeout)
		defer cancel()
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			err = &PanicError{Value: recovered, Stack: debug.Stack()}
		}
	}()
	return s.chain(ctx, delivery)
}
