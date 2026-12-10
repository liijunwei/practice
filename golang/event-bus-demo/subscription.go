package eventbus

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

// DeliveryResult reports the outcome of one subscription's delivery for a
// synchronous publish. Dropped means the event never entered the subscription
// queue (queue full, context cancelled or subscription closed); Skipped means
// the filter or dedupe cache rejected it.
type DeliveryResult struct {
	SubscriptionID   string
	SubscriptionName string
	Attempts         int
	Delivered        bool
	Dropped          bool
	Skipped          bool
	Err              error
}

// Subscription is one handler registration. It owns a pool of workers and an
// independent queue.
type Subscription struct {
	bus *Bus

	id       string
	seq      uint64
	topic    string
	name     string
	durable  string
	group    string
	priority int
	ordered  bool

	chain          HandlerFunc
	filter         func(*Event) bool
	retry          RetryPolicy
	handlerTimeout time.Duration
	backpressure   BackpressurePolicy
	dedupe         *dedupeCache

	workers []*worker
	next    atomic.Uint64

	paused    atomic.Bool
	active    atomic.Bool
	stopCh    chan struct{}
	closingCh chan struct{}
	stopOnce  sync.Once

	enqueueMu sync.RWMutex

	stats subscriptionCounters

	lastError atomic.Value // string
}

type worker struct {
	sub *Subscription
	ch  chan *job
}

type job struct {
	event       *Event
	sub         *Subscription
	tracker     *deliveryTracker
	durableName string
	once        sync.Once
}

// settle completes a job exactly once: it releases accounting, acknowledges
// the durable store entry and reports the result to a synchronous publisher.
func (j *job) settle(result DeliveryResult) {
	j.once.Do(func() {
		sub := j.sub
		sub.bus.stats.inFlight.Add(-1)
		sub.stats.inFlight.Add(-1)
		if j.durableName != "" {
			if err := sub.bus.ackStore(j.event.ID, j.durableName); err != nil {
				sub.bus.log.Error("failed to acknowledge durable event",
					"event_id", j.event.ID, "durable", j.durableName, "error", err)
			}
		}
		if j.tracker != nil {
			result.SubscriptionID = sub.id
			result.SubscriptionName = sub.displayName()
			j.tracker.add(result)
		}
	})
}

// abandon completes a job without acknowledging its store entry. The event
// remains pending and will be replayed by Recover after a restart.
func (j *job) abandon(reason error) {
	j.once.Do(func() {
		sub := j.sub
		sub.bus.stats.inFlight.Add(-1)
		sub.stats.inFlight.Add(-1)
		sub.bus.stats.abandoned.Add(1)
		if j.tracker != nil {
			j.tracker.add(DeliveryResult{
				SubscriptionID:   sub.id,
				SubscriptionName: sub.displayName(),
				Err:              reason,
			})
		}
	})
}

func newSubscription(bus *Bus, id string, seq uint64, topic string, handler HandlerFunc, cfg subscriptionConfig) *Subscription {
	retry := bus.defaultRetry
	if cfg.retry != nil {
		retry = cfg.retry.normalized()
	}
	middleware := make([]Middleware, 0, len(bus.middleware)+len(cfg.middleware))
	middleware = append(middleware, bus.middleware...)
	middleware = append(middleware, cfg.middleware...)

	sub := &Subscription{
		bus:            bus,
		id:             id,
		seq:            seq,
		topic:          topic,
		name:           cfg.name,
		durable:        cfg.durable,
		group:          cfg.group,
		priority:       cfg.priority,
		ordered:        cfg.ordered,
		chain:          Chain(handler, middleware...),
		filter:         cfg.filter,
		retry:          retry,
		handlerTimeout: cfg.handlerTimeout,
		backpressure:   cfg.backpressure,
		stopCh:         make(chan struct{}),
		closingCh:      make(chan struct{}),
	}
	if cfg.dedupeWindow > 0 {
		sub.dedupe = newDedupeCache(cfg.dedupeWindow, cfg.dedupeCapacity)
	}
	sub.active.Store(true)

	perWorker := cfg.bufferSize / cfg.concurrency
	if perWorker < 1 {
		perWorker = 1
	}
	sub.workers = make([]*worker, cfg.concurrency)
	for i := range sub.workers {
		sub.workers[i] = &worker{sub: sub, ch: make(chan *job, perWorker)}
	}
	return sub
}

// ID returns the unique subscription identifier.
func (s *Subscription) ID() string { return s.id }

// Topic returns the subscription pattern.
func (s *Subscription) Topic() string { return s.topic }

// Name returns the explicit name, or the ID when unnamed.
func (s *Subscription) Name() string { return s.displayName() }

// Durable returns the durable name, if any.
func (s *Subscription) Durable() string { return s.durable }

// Group returns the queue group, if any.
func (s *Subscription) Group() string { return s.group }

// Paused reports whether the subscription is currently paused.
func (s *Subscription) Paused() bool { return s.paused.Load() }

// Active reports whether the subscription still receives events.
func (s *Subscription) Active() bool { return s.active.Load() }

func (s *Subscription) displayName() string {
	if s.name != "" {
		return s.name
	}
	return s.id
}

// Pause stops routing new events to the subscription. Already queued events are
// still delivered. Events published while paused are not delivered later.
func (s *Subscription) Pause() { s.paused.Store(true) }

// Resume re-enables routing.
func (s *Subscription) Resume() { s.paused.Store(false) }

// Unsubscribe removes the subscription from the bus. Already queued events are
// abandoned (and stay pending for durable subscriptions); an in-flight handler
// attempt is allowed to finish. It is not safe to call from inside the
// subscription's own handler.
func (s *Subscription) Unsubscribe() {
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
	st := SubscriptionStats{
		ID:           s.id,
		Topic:        s.topic,
		Name:         s.displayName(),
		Durable:      s.durable,
		Group:        s.group,
		Priority:     s.priority,
		Paused:       s.paused.Load(),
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
		st.LastError, _ = last.(string)
	}
	return st
}

func (s *Subscription) queueDepth() int {
	total := 0
	for _, w := range s.workers {
		total += len(w.ch)
	}
	return total
}

func (s *Subscription) enqueue(ctx context.Context, j *job) error {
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

	first, spread := s.targetWorkers(j.event)
	switch s.backpressure {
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
		w := s.workers[first]
		select {
		case w.ch <- j:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-s.stopCh:
			return ErrSubscriptionClosed
		case <-s.closingCh:
			return ErrSubscriptionClosed
		case <-s.bus.stopCh:
			return ErrBusClosed
		}
	}
}

// targetWorkers returns the first worker to try and whether fallback workers
// are allowed. Events with a key that must stay ordered have exactly one
// eligible worker; unkeyed/unordered events may use any free worker.
func (s *Subscription) targetWorkers(event *Event) (first int, spread bool) {
	if len(s.workers) == 1 {
		return 0, false
	}
	if s.ordered && event.Key != "" {
		return int(hashKey(event.Key) % uint32(len(s.workers))), false
	}
	return int((s.next.Add(1) - 1) % uint64(len(s.workers))), true
}

func (s *Subscription) trySend(first int, spread bool, j *job) bool {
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
	h := uint32(offset32)
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= prime32
	}
	return h
}

func (w *worker) run() {
	s := w.sub
	defer s.bus.workers.Done()
	for {
		select {
		case j := <-w.ch:
			s.process(j)
		case <-s.stopCh:
			s.abandonQueued(w)
			return
		case <-s.bus.workerStop:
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
			j.abandon(ErrSubscriptionClosed)
		default:
			return
		}
	}
}

func (s *Subscription) process(j *job) {
	if s.bus.runCtx.Err() != nil {
		j.abandon(ErrBusClosed)
		return
	}
	if s.dedupe != nil && s.dedupe.Contains(j.event.ID) {
		s.stats.deduped.Add(1)
		s.stats.skipped.Add(1)
		s.bus.stats.skipped.Add(1)
		j.settle(DeliveryResult{Skipped: true})
		return
	}

	attempt := 0
	for {
		attempt++
		if s.bus.runCtx.Err() != nil {
			j.abandon(ErrBusClosed)
			return
		}
		select {
		case <-s.stopCh:
			j.abandon(ErrSubscriptionClosed)
			return
		default:
		}

		event := j.event.Clone()
		event.Attempt = attempt
		err := s.invoke(event)
		if err == nil {
			if s.dedupe != nil {
				s.dedupe.Add(event.ID)
			}
			s.stats.delivered.Add(1)
			s.bus.stats.delivered.Add(1)
			j.settle(DeliveryResult{Attempts: attempt, Delivered: true})
			return
		}

		// A forced shutdown or unsubscribe is not a handler failure; leave the
		// durable entry pending so it can be recovered.
		if s.bus.runCtx.Err() != nil {
			j.abandon(ErrBusClosed)
			return
		}
		select {
		case <-s.stopCh:
			j.abandon(ErrSubscriptionClosed)
			return
		default:
		}

		s.stats.failed.Add(1)
		s.bus.stats.failed.Add(1)
		s.lastError.Store(err.Error())

		if !s.retry.shouldRetry(err, attempt) {
			s.deadLetter(j, attempt, err)
			return
		}

		s.stats.retried.Add(1)
		s.bus.stats.retried.Add(1)
		delay := s.retry.backoff(attempt)
		s.bus.log.Debug("delivery failed, retrying",
			"subscription", s.displayName(), "event_id", event.ID,
			"attempt", attempt, "delay", delay, "error", err)

		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-s.bus.runCtx.Done():
			timer.Stop()
			j.abandon(ErrBusClosed)
			return
		case <-s.stopCh:
			timer.Stop()
			j.abandon(ErrSubscriptionClosed)
			return
		}
	}
}

func (s *Subscription) invoke(event *Event) (err error) {
	ctx := s.bus.runCtx
	if s.handlerTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.handlerTimeout)
		defer cancel()
	}
	defer func() {
		if r := recover(); r != nil {
			err = &PanicError{Value: r, Stack: debug.Stack()}
		}
	}()
	return s.chain(ctx, event)
}

func (s *Subscription) deadLetter(j *job, attempts int, cause error) {
	s.stats.deadLettered.Add(1)
	s.bus.stats.deadLettered.Add(1)
	dl := DeadLetter{
		Event:            j.event,
		SubscriptionID:   s.id,
		SubscriptionName: s.displayName(),
		Topic:            j.event.Topic,
		Attempts:         attempts,
		Error:            cause.Error(),
	}
	s.bus.dlq.add(dl)
	s.bus.log.Warn("event dead-lettered",
		"subscription", s.displayName(), "topic", j.event.Topic,
		"event_id", j.event.ID, "attempts", attempts, "error", cause)
	j.settle(DeliveryResult{Attempts: attempts, Err: fmt.Errorf("dead-lettered after %d attempt(s): %w", attempts, cause)})
}

// deliveryTracker coordinates a synchronous publish. All target jobs must call
// add exactly once, including enqueue failures.
type deliveryTracker struct {
	mu        sync.Mutex
	remaining int
	results   []DeliveryResult
	done      chan struct{}
	closeOnce sync.Once
}

func newDeliveryTracker(n int) *deliveryTracker {
	t := &deliveryTracker{remaining: n, done: make(chan struct{})}
	if n == 0 {
		t.closeOnce.Do(func() { close(t.done) })
	}
	return t
}

func (t *deliveryTracker) add(result DeliveryResult) {
	t.mu.Lock()
	t.results = append(t.results, result)
	t.remaining--
	finished := t.remaining <= 0
	t.mu.Unlock()
	if finished {
		t.closeOnce.Do(func() { close(t.done) })
	}
}

func (t *deliveryTracker) wait(ctx context.Context) ([]DeliveryResult, error) {
	select {
	case <-t.done:
	case <-ctx.Done():
	}
	t.mu.Lock()
	results := append([]DeliveryResult(nil), t.results...)
	t.mu.Unlock()
	select {
	case <-t.done:
		return results, nil
	default:
		return results, ctx.Err()
	}
}
