package eventbus

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// deliveryStatus is the final state of one delivery. It is a value; the
// transition into edge state happens only in Bus.apply.
type deliveryStatus uint8

const (
	statusDelivered deliveryStatus = iota
	statusSkipped
	statusDeadLettered
	statusAbandoned
)

func (s deliveryStatus) String() string {
	switch s {
	case statusDelivered:
		return "delivered"
	case statusSkipped:
		return "skipped"
	case statusDeadLettered:
		return "dead-lettered"
	default:
		return "abandoned"
	}
}

// deliveryOutcome is the immutable result of the delivery loop. It carries no
// pointers to mutable bus state; the edge turns it into metrics, WAL acks,
// dead letters and synchronous-publish results.
type deliveryOutcome struct {
	status      deliveryStatus
	attempts    int
	failures    int
	err         error
	lastFailure error
}

func abandonedOutcome(attempts, failures int, err, lastFailure error) deliveryOutcome {
	return deliveryOutcome{
		status:      statusAbandoned,
		attempts:    attempts,
		failures:    failures,
		err:         err,
		lastFailure: lastFailure,
	}
}

// job is an immutable delivery request. waiter is an edge-registry id (0 for
// asynchronous publishes), not a pointer to a caller's mutex or channel.
type job struct {
	delivery Delivery
	sub      *Subscription
	waiter   uint64
}

// settlement is the value form of "what happened and what must be recorded".
// It contains no pointers to mutable bus state except the immutable delivery.
type settlement struct {
	delivery   Delivery
	sub        *Subscription
	status     deliveryStatus
	attempts   int
	failures   int
	err        error
	lastError  error
	ackStore   bool
	deadLetter *DeadLetter
	waiter     uint64
}

func newSettlement(j job, outcome deliveryOutcome) settlement {
	assert(j.sub != nil, "newSettlement: nil subscription")
	assert(j.delivery.Event.ID != "", "newSettlement: event has no id")
	assert(outcome.status <= statusAbandoned, "newSettlement: unknown delivery status %d", outcome.status)
	assert(outcome.attempts >= 0, "newSettlement: negative attempts")
	assert(outcome.failures >= 0, "newSettlement: negative failures")
	assert(outcome.failures <= outcome.attempts, "newSettlement: more failures than attempts")
	if outcome.status == statusSkipped {
		assert(outcome.attempts == 0, "newSettlement: skipped delivery has attempts")
	}
	if outcome.status == statusDelivered || outcome.status == statusDeadLettered {
		assert(outcome.attempts > 0, "newSettlement: %s delivery has no attempt", outcome.status)
	}
	if outcome.status == statusDeadLettered {
		assert(outcome.err != nil, "newSettlement: dead letter without error")
	}
	if outcome.status == statusDelivered {
		assert(outcome.err == nil, "newSettlement: delivered event has an error")
	}
	s := settlement{
		delivery:  j.delivery,
		sub:       j.sub,
		status:    outcome.status,
		attempts:  outcome.attempts,
		failures:  outcome.failures,
		err:       outcome.err,
		lastError: outcome.lastFailure,
		ackStore:  outcome.status != statusAbandoned,
		waiter:    j.waiter,
	}
	if outcome.status == statusDeadLettered {
		s.deadLetter = &DeadLetter{
			Event:            j.delivery.Event,
			SubscriptionID:   j.delivery.SubscriptionID,
			SubscriptionName: j.delivery.SubscriptionName,
			Topic:            j.delivery.Event.Topic,
			Attempts:         outcome.attempts,
			Error:            errorText(outcome.err),
		}
	}
	return s
}

// complete computes a settlement, then applies it at the edge.
func (b *Bus) complete(j job, outcome deliveryOutcome) {
	b.apply(newSettlement(j, outcome))
}

// apply is the single place where a delivery stops being a value and starts
// being edge state. Metrics, durable acknowledgements, dead letters and
// synchronous-publish waiters all flow through here.
func (b *Bus) apply(s settlement) {
	assert(s.sub != nil, "apply: nil subscription")
	assert(s.delivery.Event.ID != "", "apply: event has no id")
	assert(s.sub.spec.id == s.delivery.SubscriptionID, "apply: subscription id mismatch")
	assert(s.sub.spec.name == s.delivery.SubscriptionName, "apply: subscription name mismatch")
	assert(s.ackStore == (s.status != statusAbandoned), "apply: ackStore/status mismatch")
	assert(b.deadLetters != nil, "apply: nil dead-letter service")
	assert(b.waiters != nil, "apply: nil waiter set")
	defer func() {
		assert(b.stats.inFlight.Load() > 0, "apply: bus in-flight underflow")
		assert(s.sub.stats.inFlight.Load() > 0, "apply: subscription in-flight underflow")
		b.stats.inFlight.Add(-1)
		s.sub.stats.inFlight.Add(-1)
	}()

	if s.failures > 0 {
		b.stats.failed.Add(uint64(s.failures))
		s.sub.stats.failed.Add(uint64(s.failures))
	}
	if retried := s.attempts - 1; retried > 0 {
		b.stats.retried.Add(uint64(retried))
		s.sub.stats.retried.Add(uint64(retried))
	}
	if s.lastError != nil {
		s.sub.recordError(s.lastError)
	}

	result := DeliveryResult{
		SubscriptionID:   s.delivery.SubscriptionID,
		SubscriptionName: s.delivery.SubscriptionName,
		Attempts:         s.attempts,
	}

	switch s.status {
	case statusDelivered:
		b.stats.delivered.Add(1)
		s.sub.stats.delivered.Add(1)
		result.Delivered = true

	case statusSkipped:
		assert(s.attempts == 0, "apply: skipped delivery has attempts")
		b.stats.skipped.Add(1)
		s.sub.stats.skipped.Add(1)
		s.sub.stats.deduped.Add(1)
		result.Skipped = true

	case statusDeadLettered:
		assert(s.deadLetter != nil, "apply: dead-lettered without a dead letter value")
		b.stats.deadLettered.Add(1)
		s.sub.stats.deadLettered.Add(1)
		letter := *s.deadLetter
		if letter.ID == "" {
			letter.ID = NewID()
		}
		if letter.Time.IsZero() {
			letter.Time = b.clock.Now()
		}
		if err := b.deadLetters.add(letter); err != nil {
			// Single sink: do not fall back to a second store. Keep the durable
			// entry pending by skipping the ack, so Recover can replay it.
			b.log.Error("failed to persist dead letter; durable entry remains pending",
				"event_id", letter.Event.ID, "error", err)
			s.ackStore = false
		}
		result.Err = fmt.Errorf("dead-lettered after %d attempt(s): %w", s.attempts, s.err)

	case statusAbandoned:
		assert(!s.ackStore, "apply: abandoned delivery must not acknowledge the store")
		b.stats.abandoned.Add(1)
		result.Err = s.err

	default:
		assert(false, "apply: unknown delivery status %d", s.status)
	}

	if s.ackStore {
		b.ackDurable(s)
	}
	if s.waiter != 0 {
		b.waiters.finish(s.waiter, result)
	}

	b.log.Debug("delivery settled",
		"subscription", s.delivery.SubscriptionName,
		"event_id", s.delivery.Event.ID,
		"status", s.status.String(),
		"attempts", s.attempts,
		"error", s.err)
}

func errorText(err error) string {
	if err == nil {
		return "unknown error"
	}
	return err.Error()
}

// ackDurable settles the durable store entry for a completed delivery.
// Abandoned deliveries intentionally skip this so Recover can replay them.
func (b *Bus) ackDurable(s settlement) {
	name := s.sub.spec.durable
	if name == "" {
		return
	}
	assert(b.store != nil, "ackDurable: durable subscription without a store")
	if err := b.store.Ack(s.delivery.Event.ID, name); err != nil {
		b.log.Error("failed to acknowledge durable event",
			"event_id", s.delivery.Event.ID, "durable", name, "error", err)
	}
}

// recordRejected accounts for an event that never entered a subscription
// queue. The caller has already reserved the in-flight slot.
func (b *Bus) recordRejected(sub *Subscription, event Event, waiter uint64, err error) {
	assert(sub != nil, "recordRejected: nil subscription")
	assert(event.ID != "", "recordRejected: event has no id")
	assert(sub.spec.id != "", "recordRejected: subscription has no id")
	defer func() {
		assert(b.stats.inFlight.Load() > 0, "recordRejected: bus in-flight underflow")
		assert(sub.stats.inFlight.Load() > 0, "recordRejected: subscription in-flight underflow")
		b.stats.inFlight.Add(-1)
		sub.stats.inFlight.Add(-1)
	}()
	b.stats.dropped.Add(1)
	sub.stats.dropped.Add(1)

	if sub.spec.durable != "" && b.store != nil && errors.Is(err, ErrDropped) {
		// BackpressureDrop is a deliberate decision to lose the event. Other
		// enqueue failures leave the durable entry pending for a later Recover.
		if ackErr := b.store.Ack(event.ID, sub.spec.durable); ackErr != nil {
			b.log.Error("failed to acknowledge dropped durable event",
				"event_id", event.ID, "durable", sub.spec.durable, "error", ackErr)
		}
	}

	if waiter != 0 {
		b.waiters.finish(waiter, DeliveryResult{
			SubscriptionID:   sub.spec.id,
			SubscriptionName: sub.spec.name,
			Dropped:          true,
			Err:              err,
		})
	}
}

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

// waiterSet is the edge registry for synchronous publishers. Jobs carry only a
// numeric waiter id, never a pointer to the caller's synchronization object.
type waiterSet struct {
	mu      sync.Mutex
	next    uint64
	waiters map[uint64]*waiter
}

func newWaiterSet() *waiterSet {
	return &waiterSet{waiters: make(map[uint64]*waiter)}
}

func (s *waiterSet) add(targets int) uint64 {
	assert(targets > 0, "waiterSet.add: targets must be positive")
	s.mu.Lock()
	s.next++
	id := s.next
	s.waiters[id] = newWaiter(targets)
	s.mu.Unlock()
	return id
}

func (s *waiterSet) finish(id uint64, result DeliveryResult) {
	if id == 0 {
		return
	}
	s.mu.Lock()
	waiter := s.waiters[id]
	s.mu.Unlock()
	if waiter != nil {
		waiter.add(result)
	}
}

func (s *waiterSet) wait(ctx context.Context, id uint64) ([]DeliveryResult, error) {
	s.mu.Lock()
	waiter := s.waiters[id]
	s.mu.Unlock()
	if waiter == nil {
		return nil, nil
	}
	return waiter.wait(ctx)
}

func (s *waiterSet) release(id uint64) {
	if id == 0 {
		return
	}
	s.mu.Lock()
	delete(s.waiters, id)
	s.mu.Unlock()
}

type waiter struct {
	mu        sync.Mutex
	remaining int
	results   []DeliveryResult
	done      chan struct{}
	closeOnce sync.Once
}

func newWaiter(targets int) *waiter {
	w := &waiter{remaining: targets, done: make(chan struct{})}
	if targets <= 0 {
		w.closeOnce.Do(func() { close(w.done) })
	}
	return w
}

func (w *waiter) add(result DeliveryResult) {
	w.mu.Lock()
	assert(w.remaining > 0, "waiter: completed more times than it has targets")
	w.results = append(w.results, result)
	w.remaining--
	assert(w.remaining >= 0, "waiter: remaining went negative")
	finished := w.remaining == 0
	w.mu.Unlock()
	if finished {
		w.closeOnce.Do(func() { close(w.done) })
	}
}

func (w *waiter) wait(ctx context.Context) ([]DeliveryResult, error) {
	select {
	case <-w.done:
	case <-ctx.Done():
	}
	w.mu.Lock()
	results := append([]DeliveryResult(nil), w.results...)
	w.mu.Unlock()
	select {
	case <-w.done:
		return results, nil
	default:
		return results, ctx.Err()
	}
}
