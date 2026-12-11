package eventbus

import (
	"context"
	"sync"
	"testing"
	"time"
)

type manualWaiter struct {
	at      time.Time
	ch      chan time.Time
	stopped bool
	fired   bool
}

type manualTimer struct {
	clock  *manualClock
	waiter *manualWaiter
}

func (t *manualTimer) C() <-chan time.Time { return t.waiter.ch }

func (t *manualTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.waiter.stopped || t.waiter.fired {
		return false
	}
	t.waiter.stopped = true
	return true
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

func (c *manualClock) NewTimer(d time.Duration) Timer {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	waiter := &manualWaiter{at: c.now.Add(d), ch: ch}
	c.waiters = append(c.waiters, waiter)
	c.mu.Unlock()
	return &manualTimer{clock: c, waiter: waiter}
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	remaining := c.waiters[:0]
	var due []*manualWaiter
	for _, waiter := range c.waiters {
		if waiter.stopped {
			continue
		}
		if !waiter.at.After(now) {
			waiter.fired = true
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
	count := 0
	for _, waiter := range c.waiters {
		if !waiter.stopped {
			count++
		}
	}
	return count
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
	wait := scheduler.Schedule(Delivery{Event: NewEvent("scheduled.demo", nil), Attempt: 2}, dueAt)
	if scheduler.pendingCount() != 1 {
		t.Fatalf("pending=%d, want 1", scheduler.pendingCount())
	}
	select {
	case <-wait.Due:
		t.Fatal("retry fired before its due time")
	default:
	}
	select {
	case <-wait.Canceled:
		t.Fatal("retry was canceled before its due time")
	default:
	}
	if snapshot := scheduler.snapshot(); len(snapshot) != 1 || !snapshot[0].DueAt.Equal(dueAt) || snapshot[0].ID != wait.ID {
		t.Fatalf("snapshot=%+v", snapshot)
	}

	waitForCondition(t, time.Second, func() bool { return clock.waiterCount() > 0 }, "scheduler did not register a timer")
	clock.Advance(10 * time.Millisecond)
	select {
	case <-wait.Due:
	case <-time.After(time.Second):
		t.Fatal("scheduled retry did not fire")
	}
	select {
	case <-wait.Canceled:
		t.Fatal("fired retry was also canceled")
	default:
	}
	if scheduler.pendingCount() != 0 || len(scheduler.snapshot()) != 0 {
		t.Fatalf("scheduler still pending: %d", scheduler.pendingCount())
	}
}

func TestSchedulerCloseReleasesWaiters(t *testing.T) {
	clock := newManualClock(time.Unix(0, 0))
	scheduler := newScheduler(clock)
	scheduler.start()

	wait := scheduler.Schedule(Delivery{Event: NewEvent("scheduler.close", nil)}, clock.Now().Add(time.Hour))
	scheduler.close()
	select {
	case <-wait.Canceled:
	case <-time.After(time.Second):
		t.Fatal("closing the scheduler did not cancel the waiter")
	}
	select {
	case <-wait.Due:
		t.Fatal("closing the scheduler also fired the waiter")
	default:
	}
}

func TestSchedulerCancel(t *testing.T) {
	clock := newManualClock(time.Unix(0, 0))
	scheduler := newScheduler(clock)
	scheduler.start()
	t.Cleanup(scheduler.close)

	wait := scheduler.Schedule(Delivery{Event: NewEvent("scheduler.cancel", nil)}, clock.Now().Add(time.Hour))
	waitForCondition(t, time.Second, func() bool { return clock.waiterCount() > 0 }, "scheduler did not register a timer")
	if !scheduler.Cancel(wait.ID) {
		t.Fatal("Cancel returned false for a pending schedule")
	}
	select {
	case <-wait.Canceled:
	case <-time.After(time.Second):
		t.Fatal("Cancel did not close the canceled channel")
	}
	select {
	case <-wait.Due:
		t.Fatal("Cancel also fired the retry")
	default:
	}
	if scheduler.pendingCount() != 0 || len(scheduler.snapshot()) != 0 {
		t.Fatalf("cancelled schedule still pending: %d", scheduler.pendingCount())
	}
	if scheduler.Cancel(wait.ID) {
		t.Fatal("Cancel should be idempotent and return false the second time")
	}
	waitForCondition(t, time.Second, func() bool { return clock.waiterCount() == 0 }, "cancelled schedule left a live timer")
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
