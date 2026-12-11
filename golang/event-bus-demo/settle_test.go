package eventbus

import (
	"context"
	"errors"
	"testing"
	"time"
)

func settlementFixture() (job, *Subscription) {
	sub := planSub("worker", "orders.created", "", 0, 1)
	delivery := Delivery{
		Event:            NewEvent("orders.created", "payload").WithID("evt-1"),
		SubscriptionID:   sub.spec.id,
		SubscriptionName: sub.spec.name,
	}
	return job{delivery: delivery, sub: sub, waiter: 7}, sub
}

func TestNewSettlement(t *testing.T) {
	j, _ := settlementFixture()

	delivered := newSettlement(j, deliveryOutcome{status: statusDelivered, attempts: 1})
	if !delivered.ackStore || delivered.deadLetter != nil || delivered.waiter != 7 {
		t.Fatalf("delivered settlement=%+v", delivered)
	}

	skipped := newSettlement(j, deliveryOutcome{status: statusSkipped})
	if !skipped.ackStore {
		t.Fatal("skipped delivery must acknowledge the durable entry")
	}

	failure := errors.New("boom")
	dead := newSettlement(j, deliveryOutcome{
		status: statusDeadLettered, attempts: 3, failures: 3, err: failure, lastFailure: failure,
	})
	if !dead.ackStore || dead.deadLetter == nil {
		t.Fatalf("dead settlement=%+v", dead)
	}
	if dead.deadLetter.Event.ID != "evt-1" || dead.deadLetter.Attempts != 3 {
		t.Fatalf("dead letter=%+v", dead.deadLetter)
	}
	if dead.deadLetter.Error != "boom" {
		t.Fatalf("dead letter error=%q", dead.deadLetter.Error)
	}

	abandoned := newSettlement(j, abandonedOutcome(1, 1, ErrBusClosed, failure))
	if abandoned.ackStore {
		t.Fatal("abandoned delivery must not acknowledge the durable entry")
	}
	if abandoned.deadLetter != nil {
		t.Fatal("abandoned delivery must not create a dead letter")
	}
	if abandoned.lastError != failure {
		t.Fatal("abandoned delivery lost last failure")
	}
}

func TestWaiterSet(t *testing.T) {
	set := newWaiterSet()
	id := set.add(2)
	set.finish(id, DeliveryResult{SubscriptionName: "a", Delivered: true})
	set.finish(id, DeliveryResult{SubscriptionName: "b", Delivered: true})

	results, err := set.wait(context.Background(), id)
	if err != nil || len(results) != 2 {
		t.Fatalf("results=%+v err=%v", results, err)
	}
	set.release(id)
	if _, err := set.wait(context.Background(), id); err != nil {
		t.Fatalf("wait after release: %v", err)
	}
	set.finish(id, DeliveryResult{}) // must not panic
}

func TestWaiterSetTimeout(t *testing.T) {
	set := newWaiterSet()
	id := set.add(1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	results, err := set.wait(ctx, id)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v, want deadline exceeded", err)
	}
	if len(results) != 0 {
		t.Fatalf("unexpected results: %+v", results)
	}
	set.release(id)
	set.finish(id, DeliveryResult{}) // late completion after release must be a no-op
}
