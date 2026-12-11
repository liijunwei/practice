package eventbus

import (
	"context"
	"sync"
	"testing"
	"time"
)

type manualWaiter struct {
	at time.Time
	ch chan time.Time
}

type manualClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []*manualWaiter
}

func newManualClock(now time.Time) *manualClock {
	return &manualClock{now: now}
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	c.waiters = append(c.waiters, &manualWaiter{at: c.now.Add(d), ch: ch})
	c.mu.Unlock()
	return ch
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	remaining := c.waiters[:0]
	var due []*manualWaiter
	for _, waiter := range c.waiters {
		if !waiter.at.After(now) {
			due = append(due, waiter)
			continue
		}
		remaining = append(remaining, waiter)
	}
	c.waiters = remaining
	c.mu.Unlock()
	for _, waiter := range due {
		select {
		case waiter.ch <- now:
		default:
		}
	}
}

func (c *manualClock) waiterCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

func waitForCondition(t *testing.T, timeout time.Duration, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out: %s", message)
}

func TestSchedulerFiresScheduledValue(t *testing.T) {
	clock := newManualClock(time.Unix(0, 0))
	scheduler := newScheduler(clock)
	scheduler.start()
	t.Cleanup(scheduler.close)

	dueAt := clock.Now().Add(10 * time.Millisecond)
	ready := scheduler.Schedule(Scheduled{
		Delivery: Delivery{Event: NewEvent("scheduled.demo", nil), Attempt: 2},
		DueAt:    dueAt,
	})
	if scheduler.pendingCount() != 1 {
		t.Fatalf("pending=%d, want 1", scheduler.pendingCount())
	}
	select {
	case <-ready:
		t.Fatal("retry fired before its due time")
	default:
	}
	if snapshot := scheduler.snapshot(); len(snapshot) != 1 || !snapshot[0].DueAt.Equal(dueAt) {
		t.Fatalf("snapshot=%+v", snapshot)
	}

	waitForCondition(t, time.Second, func() bool { return clock.waiterCount() > 0 }, "scheduler did not register a timer")
	clock.Advance(10 * time.Millisecond)
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("scheduled retry did not fire")
	}
	if scheduler.pendingCount() != 0 || len(scheduler.snapshot()) != 0 {
		t.Fatalf("scheduler still pending: %d", scheduler.pendingCount())
	}
}

func TestSchedulerCloseReleasesWaiters(t *testing.T) {
	clock := newManualClock(time.Unix(0, 0))
	scheduler := newScheduler(clock)
	scheduler.start()

	ready := scheduler.Schedule(Scheduled{Delivery: Delivery{Event: NewEvent("scheduler.close", nil)}, DueAt: clock.Now().Add(time.Hour)})
	scheduler.close()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("closing the scheduler did not release the waiter")
	}
}

func TestBusRetryUsesInjectedClock(t *testing.T) {
	clock := newManualClock(time.Unix(0, 0))
	bus := New(
		WithClock(clock),
		WithDefaultRetry(RetryPolicy{
			MaxAttempts:    2,
			InitialBackoff: 10 * time.Millisecond,
			MaxBackoff:     10 * time.Millisecond,
			Multiplier:     1,
		}),
	)
	t.Cleanup(func() { _ = bus.Close() })

	var mu sync.Mutex
	attempts := 0
	firstAttempt := make(chan struct{}, 1)
	if _, err := bus.Subscribe("clock.demo", func(_ context.Context, _ Delivery) error {
		mu.Lock()
		attempts++
		current := attempts
		mu.Unlock()
		if current == 1 {
			select {
			case firstAttempt <- struct{}{}:
			default:
			}
			return context.DeadlineExceeded
		}
		return nil
	}, WithRetry(RetryPolicy{
		MaxAttempts:    2,
		InitialBackoff: 10 * time.Millisecond,
		MaxBackoff:     10 * time.Millisecond,
		Multiplier:     1,
	})); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := bus.PublishSync(context.Background(), NewEvent("clock.demo", nil))
		done <- err
	}()
	select {
	case <-firstAttempt:
	case <-time.After(time.Second):
		t.Fatal("handler did not run")
	}

	waitForCondition(t, time.Second, func() bool {
		return bus.Stats().ScheduledRetries == 1 && clock.waiterCount() > 0
	}, "retry was not registered with the scheduler")
	clock.Advance(10 * time.Millisecond)

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("publish: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("retry did not complete after advancing the clock")
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts != 2 {
		t.Fatalf("attempts=%d, want 2", attempts)
	}
}
