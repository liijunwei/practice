package eventbus

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// deliveryStatus is the final state of one delivery. It is a value; the
// transition into edge state happens only in Bus.complete.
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
// pointers to mutable bus state; Bus.complete turns it into metrics, WAL acks,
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

// job is the immutable delivery request plus the edge-only synchronous waiter.
type job struct {
	event   Event
	sub     *Subscription
	tracker *deliveryTracker
	once    sync.Once
}

// complete is the single place where a delivery stops being a value and starts
// being edge state. Metrics, durable acknowledgements, dead letters and
// PublishSync results all flow through here.
func (b *Bus) complete(j *job, outcome deliveryOutcome) {
	j.once.Do(func() {
		sub := j.sub
		// Keep the in-flight counter raised until every edge effect (WAL ack,
		// dead letter, tracker) has been applied. WaitIdle therefore means
		// "fully settled", not "handler returned".
		defer func() {
			b.stats.inFlight.Add(-1)
			sub.stats.inFlight.Add(-1)
		}()
		if outcome.failures > 0 {
			b.stats.failed.Add(uint64(outcome.failures))
			sub.stats.failed.Add(uint64(outcome.failures))
		}
		if retried := outcome.attempts - 1; retried > 0 {
			b.stats.retried.Add(uint64(retried))
			sub.stats.retried.Add(uint64(retried))
		}
		if outcome.lastFailure != nil {
			sub.recordError(outcome.lastFailure)
		}

		result := DeliveryResult{
			SubscriptionID:   sub.spec.id,
			SubscriptionName: sub.spec.name,
			Attempts:         outcome.attempts,
		}

		switch outcome.status {
		case statusDelivered:
			b.stats.delivered.Add(1)
			sub.stats.delivered.Add(1)
			result.Delivered = true
			b.ackDurable(j)

		case statusSkipped:
			b.stats.skipped.Add(1)
			sub.stats.skipped.Add(1)
			sub.stats.deduped.Add(1)
			result.Skipped = true
			b.ackDurable(j)

		case statusDeadLettered:
			b.stats.deadLettered.Add(1)
			sub.stats.deadLettered.Add(1)
			b.dlq.add(DeadLetter{
				Event:            j.event,
				SubscriptionID:   sub.spec.id,
				SubscriptionName: sub.spec.name,
				Topic:            j.event.Topic,
				Attempts:         outcome.attempts,
				Error:            errorText(outcome.err),
			})
			result.Err = fmt.Errorf("dead-lettered after %d attempt(s): %w", outcome.attempts, outcome.err)
			b.ackDurable(j)

		case statusAbandoned:
			b.stats.abandoned.Add(1)
			result.Err = outcome.err
		}

		if j.tracker != nil {
			j.tracker.add(result)
		}
		b.log.Debug("delivery settled",
			"subscription", sub.spec.name,
			"event_id", j.event.ID,
			"status", outcome.status.String(),
			"attempts", outcome.attempts,
			"error", outcome.err)
	})
}

func errorText(err error) string {
	if err == nil {
		return "unknown error"
	}
	return err.Error()
}

// ackDurable settles the durable store entry for a completed delivery.
// Abandoned deliveries intentionally skip this so Recover can replay them.
func (b *Bus) ackDurable(j *job) {
	name := j.sub.spec.durable
	if name == "" || b.store == nil {
		return
	}
	if err := b.store.Ack(j.event.ID, name); err != nil {
		b.log.Error("failed to acknowledge durable event",
			"event_id", j.event.ID, "durable", name, "error", err)
	}
}

// recordRejected accounts for an event that never entered a subscription
// queue. The caller has already reserved the in-flight slot.
func (b *Bus) recordRejected(sub *Subscription, event Event, tracker *deliveryTracker, err error) {
	defer func() {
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

	if tracker != nil {
		tracker.add(DeliveryResult{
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

// deliveryTracker coordinates a synchronous publish. Every target job must call
// add exactly once, including rejected enqueues.
type deliveryTracker struct {
	mu        sync.Mutex
	remaining int
	results   []DeliveryResult
	done      chan struct{}
	closeOnce sync.Once
}

func newDeliveryTracker(targets int) *deliveryTracker {
	tracker := &deliveryTracker{remaining: targets, done: make(chan struct{})}
	if targets == 0 {
		tracker.closeOnce.Do(func() { close(tracker.done) })
	}
	return tracker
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
