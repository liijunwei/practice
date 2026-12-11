package eventbus

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetryThenSuccess(t *testing.T) {
	bus := testBus(t)
	var attempts atomic.Int32
	if _, err := bus.Subscribe("retry.demo", func(_ context.Context, delivery Delivery) error {
		attempt := attempts.Add(1)
		if attempt < 3 {
			return fmt.Errorf("transient failure %d for %s", attempt, delivery.Event.ID)
		}
		return nil
	}, WithRetry(RetryPolicy{
		MaxAttempts:    4,
		InitialBackoff: time.Millisecond,
		MaxBackoff:     2 * time.Millisecond,
		Multiplier:     2,
	})); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	results, err := bus.PublishSync(context.Background(), NewEvent("retry.demo", nil))
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if len(results) != 1 || !results[0].Delivered || results[0].Attempts != 3 {
		t.Fatalf("unexpected results: %+v", results)
	}
	stats := bus.Stats()
	if stats.Retried != 2 || stats.Failed != 2 || stats.Delivered != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestDeadLetterAfterRetriesAndReplay(t *testing.T) {
	bus := testBus(t)
	var shouldFail atomic.Bool
	shouldFail.Store(true)
	var delivered atomic.Int64
	if _, err := bus.Subscribe("dlq.demo", func(_ context.Context, _ Delivery) error {
		if shouldFail.Load() {
			return errors.New("service unavailable")
		}
		delivered.Add(1)
		return nil
	}, WithRetry(RetryPolicy{
		MaxAttempts:    2,
		InitialBackoff: time.Millisecond,
		MaxBackoff:     time.Millisecond,
		Multiplier:     1,
	}), WithName("worker")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	if _, err := bus.PublishSync(context.Background(), NewEvent("dlq.demo", nil)); err == nil {
		t.Fatal("expected publish error from dead-lettered delivery")
	}
	letters := bus.DeadLetters()
	if len(letters) != 1 {
		t.Fatalf("dead letters=%d, want 1", len(letters))
	}
	letter := letters[0]
	if letter.Attempts != 2 {
		t.Fatalf("attempts=%d, want 2", letter.Attempts)
	}
	if letter.SubscriptionName != "worker" {
		t.Fatalf("subscription=%q, want worker", letter.SubscriptionName)
	}
	if !strings.Contains(letter.Error, "service unavailable") {
		t.Fatalf("error=%q", letter.Error)
	}

	shouldFail.Store(false)
	if err := bus.ReplayDeadLetter(context.Background(), letter.ID); err != nil {
		t.Fatalf("replay: %v", err)
	}
	waitIdle(t, bus, 2*time.Second)
	if delivered.Load() != 1 {
		t.Fatalf("delivered=%d, want 1", delivered.Load())
	}
	if bus.DeadLetterCount() != 0 {
		t.Fatalf("dead letters=%d, want 0", bus.DeadLetterCount())
	}
}

func TestPermanentErrorSkipsRetries(t *testing.T) {
	bus := testBus(t)
	var attempts atomic.Int32
	if _, err := bus.Subscribe("perm.demo", func(_ context.Context, _ Delivery) error {
		attempts.Add(1)
		return Permanent(errors.New("invalid payload"))
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := bus.PublishSync(context.Background(), NewEvent("perm.demo", nil)); err == nil {
		t.Fatal("expected error")
	}
	if attempts.Load() != 1 {
		t.Fatalf("attempts=%d, want 1", attempts.Load())
	}
	if bus.DeadLetterCount() != 1 {
		t.Fatalf("dead letters=%d, want 1", bus.DeadLetterCount())
	}
}

func TestPanicIsolation(t *testing.T) {
	bus := testBus(t)
	if _, err := bus.Subscribe("panic.demo", func(_ context.Context, _ Delivery) error {
		panic("boom")
	}, WithName("panicky")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := bus.Subscribe("healthy.demo", func(_ context.Context, _ Delivery) error {
		return nil
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	if _, err := bus.PublishSync(context.Background(), NewEvent("panic.demo", nil)); err == nil {
		t.Fatal("expected error from panicking handler")
	}
	letters := bus.DeadLetters()
	if len(letters) != 1 || !strings.Contains(letters[0].Error, "panicked") {
		t.Fatalf("unexpected dead letters: %+v", letters)
	}
	if _, err := bus.PublishSync(context.Background(), NewEvent("healthy.demo", nil)); err != nil {
		t.Fatalf("bus did not survive panic: %v", err)
	}
	if bus.Closed() {
		t.Fatal("bus closed after handler panic")
	}
}

func TestBackpressureDrop(t *testing.T) {
	bus := testBus(t)
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate) }) }
	t.Cleanup(release)
	started := make(chan struct{}, 1)
	if _, err := bus.Subscribe("bp.drop", func(_ context.Context, _ Delivery) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-gate
		return nil
	}, WithBufferSize(1), WithConcurrency(1), WithBackpressure(BackpressureDrop)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	ctx := context.Background()
	if err := bus.Publish(ctx, NewEvent("bp.drop", 0)); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	waitValue(t, started, time.Second)

	var dropErr error
	for i := 0; i < 10; i++ {
		if err := bus.Publish(ctx, NewEvent("bp.drop", i)); err != nil {
			dropErr = err
			break
		}
	}
	if !errors.Is(dropErr, ErrDropped) {
		t.Fatalf("err=%v, want ErrDropped", dropErr)
	}
	release()
	waitIdle(t, bus, 2*time.Second)
	if bus.Stats().Dropped == 0 {
		t.Fatal("dropped counter is zero")
	}
}

func TestBackpressureBlockRespectsContext(t *testing.T) {
	bus := testBus(t)
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate) }) }
	t.Cleanup(release)
	started := make(chan struct{}, 1)
	if _, err := bus.Subscribe("bp.block", func(_ context.Context, _ Delivery) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-gate
		return nil
	}, WithBufferSize(1), WithConcurrency(1)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	if err := bus.Publish(context.Background(), NewEvent("bp.block", 0)); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	waitValue(t, started, time.Second)
	if err := bus.Publish(context.Background(), NewEvent("bp.block", 1)); err != nil {
		t.Fatalf("second publish: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := bus.Publish(ctx, NewEvent("bp.block", 2))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v, want context deadline exceeded", err)
	}
	release()
	waitIdle(t, bus, 2*time.Second)
}

func TestHandlerTimeout(t *testing.T) {
	bus := testBus(t)
	if _, err := bus.Subscribe("timeout.demo", func(ctx context.Context, _ Delivery) error {
		<-ctx.Done()
		return ctx.Err()
	}, WithHandlerTimeout(10*time.Millisecond), WithRetry(NoRetry())); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := bus.PublishSync(context.Background(), NewEvent("timeout.demo", nil)); err == nil {
		t.Fatal("expected timeout error")
	}
	letters := bus.DeadLetters()
	if len(letters) != 1 || !strings.Contains(letters[0].Error, "deadline exceeded") {
		t.Fatalf("unexpected dead letters: %+v", letters)
	}
}

func TestShutdownDrainsQueue(t *testing.T) {
	bus := New()
	var delivered atomic.Int64
	if _, err := bus.Subscribe("drain.demo", func(_ context.Context, _ Delivery) error {
		time.Sleep(time.Millisecond)
		delivered.Add(1)
		return nil
	}, WithBufferSize(256)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	const events = 40
	for i := 0; i < events; i++ {
		if err := bus.Publish(context.Background(), NewEvent("drain.demo", i)); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bus.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if got := delivered.Load(); got != events {
		t.Fatalf("delivered=%d, want %d", got, events)
	}
	if !bus.Stats().Closed {
		t.Fatal("stats do not report closed")
	}
	if err := bus.Publish(context.Background(), NewEvent("drain.demo", 0)); !errors.Is(err, ErrBusClosed) {
		t.Fatalf("publish after shutdown: %v", err)
	}
	if err := bus.Shutdown(ctx); err != nil {
		t.Fatalf("second shutdown should be a no-op: %v", err)
	}
}

func TestForcedShutdownKeepsDurableEventsPending(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	bus := New(WithStore(store), WithDefaultRetry(NoRetry()))
	started := make(chan struct{}, 1)
	if _, err := bus.Subscribe("billing.charge", func(ctx context.Context, _ Delivery) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return ctx.Err()
	}, WithDurable("billing"), WithRetry(NoRetry())); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	const events = 2
	for i := 0; i < events; i++ {
		if err := bus.Publish(context.Background(), NewEvent("billing.charge", i)); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}
	waitValue(t, started, time.Second)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	err = bus.Shutdown(shutdownCtx)
	cancel()
	if err == nil {
		t.Fatal("expected forced shutdown to report an error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown err=%v, want deadline exceeded", err)
	}

	reopened, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	pending, err := reopened.Pending(context.Background())
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != events {
		t.Fatalf("pending=%d, want %d", len(pending), events)
	}

	bus2 := New(WithStore(reopened), WithDefaultRetry(NoRetry()))
	t.Cleanup(func() { _ = bus2.Close() })
	delivered := make(chan string, events)
	if _, err := bus2.Subscribe("billing.charge", func(_ context.Context, delivery Delivery) error {
		delivered <- delivery.Event.ID
		return nil
	}, WithDurable("billing")); err != nil {
		t.Fatalf("resubscribe: %v", err)
	}
	count, err := bus2.Recover(context.Background())
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if count != events {
		t.Fatalf("recovered=%d, want %d", count, events)
	}
	for i := 0; i < events; i++ {
		waitValue(t, delivered, 2*time.Second)
	}
	waitIdle(t, bus2, 2*time.Second)
	pending, err = reopened.Pending(context.Background())
	if err != nil {
		t.Fatalf("pending after recovery: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending=%d after recovery, want 0", len(pending))
	}
}

func TestNoSubscribers(t *testing.T) {
	bus := testBus(t)
	if err := bus.Publish(context.Background(), NewEvent("empty.topic", 1)); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if stats := bus.Stats(); stats.Unmatched != 1 || stats.Published != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestSubscriptionStats(t *testing.T) {
	bus := testBus(t)
	sub, err := bus.Subscribe("stats.demo", func(_ context.Context, _ Delivery) error {
		return nil
	}, WithName("stats-sub"), WithQueueGroup("g"), WithPriority(5))
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := bus.PublishSync(context.Background(), NewEvent("stats.demo", nil)); err != nil {
		t.Fatalf("publish: %v", err)
	}
	stats := sub.Stats()
	if stats.Name != "stats-sub" || stats.Group != "g" || stats.Priority != 5 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if stats.Delivered != 1 || stats.Active != true || stats.Workers != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestDurableRejectedByBackpressureStaysPending(t *testing.T) {
	store := NewMemoryStore()
	bus := New(WithStore(store), WithDefaultRetry(NoRetry()))
	t.Cleanup(func() { _ = bus.Close() })

	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	if _, err := bus.Subscribe("durable.bp", func(_ context.Context, _ Delivery) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-gate
		return nil
	}, WithDurable("worker"), WithBufferSize(1), WithConcurrency(1)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	first := NewEvent("durable.bp", 1)
	if err := bus.Publish(context.Background(), first); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	waitValue(t, started, time.Second)
	if err := bus.Publish(context.Background(), NewEvent("durable.bp", 2)); err != nil {
		t.Fatalf("second publish: %v", err)
	}

	rejected := NewEvent("durable.bp", 3)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	err := bus.Publish(ctx, rejected)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v, want deadline exceeded", err)
	}

	close(gate)
	waitIdle(t, bus, 2*time.Second)
	pending, err := store.Pending(context.Background())
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || pending[0].Event.ID != rejected.ID {
		t.Fatalf("pending=%+v, want only the rejected event", pending)
	}

	if _, err := bus.Recover(context.Background()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	waitIdle(t, bus, 2*time.Second)
	if store.Len() != 0 {
		t.Fatalf("store pending=%d after recover, want 0", store.Len())
	}
}

func TestUnsubscribeUnblocksBlockedPublisher(t *testing.T) {
	bus := testBus(t)
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate) }) }
	t.Cleanup(release)
	started := make(chan struct{}, 1)
	sub, err := bus.Subscribe("unblock.demo", func(_ context.Context, _ Delivery) error {
		select {
		case started <- struct{}{}:
		default:
		}
		<-gate
		return nil
	}, WithBufferSize(1), WithConcurrency(1))
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	if err := bus.Publish(context.Background(), NewEvent("unblock.demo", 0)); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	waitValue(t, started, time.Second)
	if err := bus.Publish(context.Background(), NewEvent("unblock.demo", 1)); err != nil {
		t.Fatalf("second publish: %v", err)
	}

	publishErr := make(chan error, 1)
	go func() {
		publishErr <- bus.Publish(context.Background(), NewEvent("unblock.demo", 2))
	}()
	time.Sleep(50 * time.Millisecond)

	unsubscribed := make(chan struct{})
	go func() {
		sub.Unsubscribe()
		close(unsubscribed)
	}()
	select {
	case <-unsubscribed:
	case <-time.After(2 * time.Second):
		t.Fatal("Unsubscribe blocked behind a publisher")
	}

	select {
	case err := <-publishErr:
		if !errors.Is(err, ErrSubscriptionClosed) {
			t.Fatalf("blocked publish err=%v, want ErrSubscriptionClosed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked publisher was not woken up")
	}

	release()
	waitIdle(t, bus, 2*time.Second)
}

func TestBackpressureDropUsesIdleWorkers(t *testing.T) {
	bus := testBus(t)
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate) }) }
	t.Cleanup(release)
	started := make(chan struct{}, 1)

	// Find two distinct keys that both hash to worker 0.
	key1, key2 := "", ""
	for i := 0; key2 == ""; i++ {
		key := fmt.Sprintf("key-%d", i)
		if hashKey(key)%2 == 0 {
			if key1 == "" {
				key1 = key
			} else {
				key2 = key
			}
		}
	}

	var delivered atomic.Int64
	if _, err := bus.Subscribe("spread.demo", func(_ context.Context, delivery Delivery) error {
		if delivery.Key == key1 {
			select {
			case started <- struct{}{}:
			default:
			}
			<-gate
		}
		delivered.Add(1)
		return nil
	}, WithConcurrency(2), WithBufferSize(2), WithBackpressure(BackpressureDrop)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	if err := bus.Publish(context.Background(), NewEvent("spread.demo", 0).WithKey(key1)); err != nil {
		t.Fatalf("hot publish: %v", err)
	}
	waitValue(t, started, time.Second)
	// Fill worker 0's single buffer slot while its handler is blocked.
	if err := bus.Publish(context.Background(), NewEvent("spread.demo", 1).WithKey(key2)); err != nil {
		t.Fatalf("filler publish: %v", err)
	}

	// Worker 0 is busy and full; worker 1 is idle. An unkeyed event must use
	// the idle worker instead of being dropped.
	if err := bus.Publish(context.Background(), NewEvent("spread.demo", 2)); err != nil {
		t.Fatalf("unkeyed publish was dropped despite an idle worker: %v", err)
	}
	release()
	waitIdle(t, bus, 2*time.Second)
	if got := delivered.Load(); got != 3 {
		t.Fatalf("delivered=%d, want 3", got)
	}
	if stats := bus.Stats(); stats.Dropped != 0 {
		t.Fatalf("dropped=%d, want 0", stats.Dropped)
	}
}

func TestRetryPolicyZeroValueUsesDefaults(t *testing.T) {
	policy := (RetryPolicy{}).normalized()
	if policy.MaxAttempts != 3 {
		t.Fatalf("MaxAttempts=%d, want 3", policy.MaxAttempts)
	}
	if policy.InitialBackoff <= 0 || policy.MaxBackoff <= 0 {
		t.Fatalf("unexpected backoff: %+v", policy)
	}
	if got := NoRetry().normalized().MaxAttempts; got != 1 {
		t.Fatalf("NoRetry MaxAttempts=%d, want 1", got)
	}
}

func TestDurablePublishRejectsUnserializablePayload(t *testing.T) {
	store := NewMemoryStore()
	bus := New(WithStore(store), WithDefaultRetry(NoRetry()))
	t.Cleanup(func() { _ = bus.Close() })

	var handled atomic.Int64
	if _, err := bus.Subscribe("durable.json", func(_ context.Context, _ Delivery) error {
		handled.Add(1)
		return nil
	}, WithDurable("worker")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	event := NewEvent("durable.json", make(chan int)).WithID("evt-bad-json")
	_, err := bus.PublishSync(context.Background(), event)
	if err == nil {
		t.Fatal("expected preflight error for unserializable durable payload")
	}
	if !strings.Contains(err.Error(), "not JSON-serializable") {
		t.Fatalf("unexpected error: %v", err)
	}
	if handled.Load() != 0 {
		t.Fatalf("handler ran %d times, want 0", handled.Load())
	}
	if store.Len() != 0 {
		t.Fatalf("store pending=%d, want 0", store.Len())
	}
}

func TestDeadLettersUseStoreDisposition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dead.wal")
	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	bus := New(WithStore(store), WithDefaultRetry(NoRetry()))
	if _, err := bus.Subscribe("dead.store", func(_ context.Context, _ Delivery) error {
		return Permanent(errors.New("poison"))
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	event := NewEvent("dead.store", "payload").WithID("evt-dead")
	if _, err := bus.PublishSync(context.Background(), event); err == nil {
		t.Fatal("expected dead-lettered publish error")
	}
	if got := bus.DeadLetterCount(); got != 1 {
		t.Fatalf("dead letters=%d, want 1", got)
	}
	letters := bus.DeadLetters()
	if len(letters) != 1 || letters[0].Event.ID != event.ID {
		t.Fatalf("unexpected dead letters: %+v", letters)
	}
	if err := bus.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := reopened.Compact(); err != nil {
		t.Fatalf("compact store: %v", err)
	}
	bus2 := New(WithStore(reopened), WithDefaultRetry(NoRetry()))
	t.Cleanup(func() { _ = bus2.Close() })
	survived := bus2.DeadLetters()
	if len(survived) != 1 || survived[0].Event.ID != event.ID {
		t.Fatalf("dead letter did not survive reopen: %+v", survived)
	}
	if survived[0].Error != "poison" || survived[0].Attempts != 1 {
		t.Fatalf("dead letter fact=%+v", survived[0])
	}

	delivered := make(chan struct{}, 1)
	if _, err := bus2.Subscribe("dead.store", func(_ context.Context, _ Delivery) error {
		delivered <- struct{}{}
		return nil
	}); err != nil {
		t.Fatalf("subscribe replay: %v", err)
	}
	if err := bus2.ReplayDeadLetter(context.Background(), survived[0].ID); err != nil {
		t.Fatalf("replay: %v", err)
	}
	waitValue(t, delivered, time.Second)
	waitIdle(t, bus2, time.Second)
	if got := bus2.DeadLetterCount(); got != 0 {
		t.Fatalf("dead letters after replay=%d, want 0", got)
	}
	if err := bus2.Close(); err != nil {
		t.Fatalf("close bus2: %v", err)
	}

	final, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen final: %v", err)
	}
	defer final.Close()
	letters, err = final.PendingDeadLetters(context.Background())
	if err != nil {
		t.Fatalf("pending dead letters: %v", err)
	}
	if len(letters) != 0 {
		t.Fatalf("dead letter removal did not persist: %+v", letters)
	}
}

type failingDeadLetterStore struct {
	*MemoryStore
}

func (s *failingDeadLetterStore) AppendDeadLetter(DeadLetter) error {
	return errors.New("dead-letter disk full")
}

func TestDeadLetterSinkFailureLeavesDurablePending(t *testing.T) {
	store := &failingDeadLetterStore{MemoryStore: NewMemoryStore()}
	bus := New(WithStore(store), WithDefaultRetry(NoRetry()))
	t.Cleanup(func() { _ = bus.Close() })

	if _, err := bus.Subscribe("dead.fail", func(_ context.Context, _ Delivery) error {
		return Permanent(errors.New("poison"))
	}, WithDurable("worker")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	event := NewEvent("dead.fail", "payload").WithID("evt-poison")
	if _, err := bus.PublishSync(context.Background(), event); err == nil {
		t.Fatal("expected dead-letter error")
	}
	if got := bus.DeadLetterCount(); got != 0 {
		t.Fatalf("dead letters=%d, want 0 (single sink must not fall back)", got)
	}
	pending, err := store.Pending(context.Background())
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || pending[0].Event.ID != event.ID {
		t.Fatalf("durable entry was not kept pending: %+v", pending)
	}
}
