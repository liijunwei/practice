package eventbus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testBus(t *testing.T, opts ...BusOption) *Bus {
	t.Helper()
	bus := New(opts...)
	t.Cleanup(func() { _ = bus.Close() })
	return bus
}

func waitIdle(t *testing.T, bus *Bus, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if bus.Stats().InFlight == 0 {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("bus did not become idle: %+v", bus.Stats())
}

func waitValue[T any](t *testing.T, ch <-chan T, timeout time.Duration) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for value")
	}
	var zero T
	return zero
}

func TestPublishSubscribe(t *testing.T) {
	bus := testBus(t)
	first := make(chan Event, 1)
	second := make(chan Event, 1)

	if _, err := bus.Subscribe("orders.created", func(_ context.Context, delivery Delivery) error {
		first <- delivery.Event
		return nil
	}, WithName("first")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := bus.Subscribe("orders.#", func(_ context.Context, delivery Delivery) error {
		second <- delivery.Event
		return nil
	}, WithName("second")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	event := NewEvent("orders.created", map[string]int{"id": 7})
	if err := bus.Publish(context.Background(), event); err != nil {
		t.Fatalf("publish: %v", err)
	}

	gotFirst := waitValue(t, first, time.Second)
	gotSecond := waitValue(t, second, time.Second)
	if gotFirst.ID != event.ID || gotSecond.ID != event.ID {
		t.Fatalf("unexpected event IDs: %s %s", gotFirst.ID, gotSecond.ID)
	}
	waitIdle(t, bus, time.Second)
	stats := bus.Stats()
	if stats.Published != 1 || stats.Delivered != 2 || stats.Subscriptions != 2 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestWildcardAndQueueGroup(t *testing.T) {
	bus := testBus(t)
	var audit atomic.Int64
	if _, err := bus.Subscribe("orders.#", func(_ context.Context, _ Delivery) error {
		audit.Add(1)
		return nil
	}); err != nil {
		t.Fatalf("subscribe audit: %v", err)
	}

	var groupCounts [2]atomic.Int64
	for i := range groupCounts {
		index := i
		_, err := bus.Subscribe("orders.created", func(_ context.Context, _ Delivery) error {
			groupCounts[index].Add(1)
			return nil
		}, WithQueueGroup("validators"), WithName(fmt.Sprintf("validator-%d", i)))
		if err != nil {
			t.Fatalf("subscribe group: %v", err)
		}
	}

	for i := 0; i < 10; i++ {
		if err := bus.Publish(context.Background(), NewEvent("orders.created", i)); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}
	waitIdle(t, bus, 2*time.Second)

	if got := audit.Load(); got != 10 {
		t.Fatalf("audit got %d events, want 10", got)
	}
	total := groupCounts[0].Load() + groupCounts[1].Load()
	if total != 10 {
		t.Fatalf("queue group got %d events, want 10", total)
	}
	if groupCounts[0].Load() != 5 || groupCounts[1].Load() != 5 {
		t.Fatalf("queue group distribution: %d/%d, want 5/5", groupCounts[0].Load(), groupCounts[1].Load())
	}
}

func TestFilterAndSkippedStats(t *testing.T) {
	bus := testBus(t)
	var delivered atomic.Int64
	if _, err := bus.Subscribe("numbers", func(_ context.Context, delivery Delivery) error {
		delivered.Add(1)
		return nil
	}, WithFilter(func(event Event) bool {
		value, _ := Decode[int](event)
		return value%2 == 0
	})); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	for i := 0; i < 10; i++ {
		if err := bus.Publish(context.Background(), NewEvent("numbers", i)); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}
	waitIdle(t, bus, 2*time.Second)
	if got := delivered.Load(); got != 5 {
		t.Fatalf("delivered %d, want 5", got)
	}
	if stats := bus.Stats(); stats.Skipped != 5 {
		t.Fatalf("skipped=%d, want 5", stats.Skipped)
	}
}

func TestOrderingPerKey(t *testing.T) {
	bus := testBus(t)
	type seqPayload struct {
		Key   string `json:"key"`
		Index int    `json:"index"`
	}
	var mu sync.Mutex
	seen := make(map[string][]int)
	if _, err := bus.Subscribe("seq.demo", func(_ context.Context, delivery Delivery) error {
		payload, err := Decode[seqPayload](delivery.Event)
		if err != nil {
			return err
		}
		time.Sleep(200 * time.Microsecond)
		mu.Lock()
		seen[payload.Key] = append(seen[payload.Key], payload.Index)
		mu.Unlock()
		return nil
	}, WithConcurrency(4), WithOrdered(true)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	const keys = 3
	const perKey = 20
	var wg sync.WaitGroup
	for k := 0; k < keys; k++ {
		key := fmt.Sprintf("key-%d", k)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perKey; i++ {
				event := NewEvent("seq.demo", seqPayload{Key: key, Index: i}).WithKey(key)
				if err := bus.Publish(context.Background(), event); err != nil {
					t.Errorf("publish: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	waitIdle(t, bus, 5*time.Second)

	mu.Lock()
	defer mu.Unlock()
	for k := 0; k < keys; k++ {
		key := fmt.Sprintf("key-%d", k)
		got := seen[key]
		if len(got) != perKey {
			t.Fatalf("%s: got %d events, want %d", key, len(got), perKey)
		}
		for i, index := range got {
			if index != i {
				t.Fatalf("%s: out of order at position %d: %v", key, i, got)
			}
		}
	}
}

func TestPauseResume(t *testing.T) {
	bus := testBus(t)
	var delivered atomic.Int64
	sub, err := bus.Subscribe("pause.demo", func(_ context.Context, _ Delivery) error {
		delivered.Add(1)
		return nil
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	sub.Pause()
	if err := bus.Publish(context.Background(), NewEvent("pause.demo", 1)); err != nil {
		t.Fatalf("publish while paused: %v", err)
	}
	waitIdle(t, bus, time.Second)
	if delivered.Load() != 0 {
		t.Fatalf("paused subscription delivered %d events", delivered.Load())
	}

	sub.Resume()
	if err := bus.Publish(context.Background(), NewEvent("pause.demo", 2)); err != nil {
		t.Fatalf("publish after resume: %v", err)
	}
	waitIdle(t, bus, time.Second)
	if delivered.Load() != 1 {
		t.Fatalf("delivered=%d, want 1", delivered.Load())
	}
}

func TestUnsubscribe(t *testing.T) {
	bus := testBus(t)
	var delivered atomic.Int64
	sub, err := bus.Subscribe("unsub.demo", func(_ context.Context, _ Delivery) error {
		delivered.Add(1)
		return nil
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	sub.Unsubscribe()
	sub.Unsubscribe() // idempotent

	if err := bus.Publish(context.Background(), NewEvent("unsub.demo", 1)); err != nil {
		t.Fatalf("publish: %v", err)
	}
	waitIdle(t, bus, time.Second)
	if delivered.Load() != 0 {
		t.Fatalf("unsubscribed handler received %d events", delivered.Load())
	}
	if bus.Stats().Subscriptions != 0 {
		t.Fatalf("subscriptions=%d, want 0", bus.Stats().Subscriptions)
	}
}

func TestMiddlewareOrder(t *testing.T) {
	var mu sync.Mutex
	var order []string
	record := func(value string) {
		mu.Lock()
		order = append(order, value)
		mu.Unlock()
	}
	mw := func(name string) Middleware {
		return func(next HandlerFunc) HandlerFunc {
			return func(ctx context.Context, delivery Delivery) error {
				record(name + "-before")
				err := next(ctx, delivery)
				record(name + "-after")
				return err
			}
		}
	}
	bus := testBus(t, WithMiddleware(mw("bus")))
	if _, err := bus.Subscribe("mw.demo", func(_ context.Context, _ Delivery) error {
		record("handler")
		return nil
	}, WithSubscriptionMiddleware(mw("sub"))); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := bus.PublishSync(context.Background(), NewEvent("mw.demo", nil)); err != nil {
		t.Fatalf("publish: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"bus-before", "sub-before", "handler", "sub-after", "bus-after"}
	if len(order) != len(want) {
		t.Fatalf("order=%v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order=%v, want %v", order, want)
		}
	}
}

func TestDedupe(t *testing.T) {
	bus := testBus(t)
	var handled atomic.Int64
	if _, err := bus.Subscribe("dedupe.demo", func(_ context.Context, _ Delivery) error {
		handled.Add(1)
		return nil
	}, WithDedupe(time.Minute, 100)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	event := NewEvent("dedupe.demo", "payload")
	if _, err := bus.PublishSync(context.Background(), event); err != nil {
		t.Fatalf("first publish: %v", err)
	}
	results, err := bus.PublishSync(context.Background(), event)
	if err != nil {
		t.Fatalf("second publish: %v", err)
	}
	if len(results) != 1 || !results[0].Skipped {
		t.Fatalf("expected one skipped result, got %+v", results)
	}
	if handled.Load() != 1 {
		t.Fatalf("handler ran %d times, want 1", handled.Load())
	}
	stats := bus.Stats()
	if stats.Delivered != 1 || stats.Skipped != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestSyncPublishResults(t *testing.T) {
	bus := testBus(t, WithDefaultRetry(NoRetry()))
	if _, err := bus.Subscribe("sync.demo", func(_ context.Context, _ Delivery) error {
		return nil
	}, WithName("ok")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if _, err := bus.Subscribe("sync.demo", func(_ context.Context, _ Delivery) error {
		return Permanent(errors.New("permanent failure"))
	}, WithName("bad")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	results, err := bus.PublishSync(context.Background(), NewEvent("sync.demo", nil))
	if err == nil {
		t.Fatal("expected an error from the failing subscriber")
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	var okCount, failCount int
	for _, result := range results {
		if result.Err == nil {
			okCount++
		} else {
			failCount++
		}
	}
	if okCount != 1 || failCount != 1 {
		t.Fatalf("unexpected results: %+v", results)
	}
}

func TestRequestReply(t *testing.T) {
	bus := testBus(t)
	if _, err := bus.Subscribe("inventory.check", func(ctx context.Context, delivery Delivery) error {
		sku, err := Decode[string](delivery.Event)
		if err != nil {
			return err
		}
		return bus.Respond(ctx, delivery.Event, "stock:"+sku)
	}, WithQueueGroup("inventory")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	response, err := bus.Request(ctx, "inventory.check", "sku-1")
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	value, err := Decode[string](response)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if value != "stock:sku-1" {
		t.Fatalf("response=%q", value)
	}
	if response.GetHeader(HeaderCorrelationID) == "" {
		t.Fatal("missing correlation ID on response")
	}
}

func TestRequestTimeout(t *testing.T) {
	bus := testBus(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := bus.Request(ctx, "nobody.listens", "x")
	if !errors.Is(err, ErrRequestTimeout) {
		t.Fatalf("err=%v, want ErrRequestTimeout", err)
	}
}

func TestConcurrentPublish(t *testing.T) {
	bus := testBus(t)
	var delivered atomic.Int64
	if _, err := bus.Subscribe("concurrent.demo", func(_ context.Context, _ Delivery) error {
		delivered.Add(1)
		return nil
	}, WithConcurrency(8), WithBufferSize(1024)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	const goroutines = 8
	const perGoroutine = 100
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				if err := bus.Publish(context.Background(), NewEvent("concurrent.demo", g*perGoroutine+i)); err != nil {
					t.Errorf("publish: %v", err)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	waitIdle(t, bus, 5*time.Second)
	if got := delivered.Load(); got != goroutines*perGoroutine {
		t.Fatalf("delivered=%d, want %d", got, goroutines*perGoroutine)
	}
	if stats := bus.Stats(); stats.Dropped != 0 || stats.Failed != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestValidation(t *testing.T) {
	bus := testBus(t)
	ctx := context.Background()

	if err := bus.Publish(ctx, NewEvent("", 1)); err == nil {
		t.Fatal("expected error for empty topic")
	}
	if err := bus.Publish(ctx, NewEvent("orders.*", 1)); err == nil {
		t.Fatal("expected error for wildcard publish topic")
	}
	if err := bus.Publish(ctx, Event{}); err == nil {
		t.Fatal("expected error for an event without a topic")
	}
	if _, err := bus.Subscribe("orders.#.paid", func(context.Context, Delivery) error { return nil }); err == nil {
		t.Fatal("expected error for '#' in the middle")
	}
	if _, err := bus.Subscribe("orders", nil); err == nil {
		t.Fatal("expected error for nil handler")
	}
	if _, err := bus.Subscribe("orders", func(context.Context, Delivery) error { return nil }, WithDurable("d")); err == nil {
		t.Fatal("expected error for durable subscription without a store")
	}

	store := NewMemoryStore()
	t.Cleanup(func() { _ = store.Close() })
	durableBus := testBus(t, WithStore(store))
	if _, err := durableBus.Subscribe("orders", func(context.Context, Delivery) error { return nil }, WithDurable("d")); err != nil {
		t.Fatalf("durable subscribe: %v", err)
	}
	if _, err := durableBus.Subscribe("orders", func(context.Context, Delivery) error { return nil }, WithDurable("d")); err == nil {
		t.Fatal("expected duplicate durable name error")
	}
	if _, err := durableBus.Subscribe("orders", func(context.Context, Delivery) error { return nil }, WithName("n")); err != nil {
		t.Fatalf("named subscribe: %v", err)
	}
	if _, err := durableBus.Subscribe("orders", func(context.Context, Delivery) error { return nil }, WithName("n")); err == nil {
		t.Fatal("expected duplicate name error")
	}
}

func TestAutoIDDoesNotCollideWithNames(t *testing.T) {
	bus := testBus(t)
	if _, err := bus.Subscribe("ids.demo", func(context.Context, Delivery) error { return nil }, WithName("sub-2")); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	sub, err := bus.Subscribe("ids.demo", func(context.Context, Delivery) error { return nil })
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if sub.Name() == "sub-2" {
		t.Fatalf("auto-generated id collided with an existing name: %s", sub.Name())
	}
}

func TestDecode(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}
	event := NewEvent("decode.demo", payload{Name: "x"})
	decoded, err := Decode[payload](event)
	if err != nil || decoded.Name != "x" {
		t.Fatalf("typed decode: %+v %v", decoded, err)
	}

	rawEvent := NewEvent("decode.demo", []byte(`{"name":"y"}`))
	decoded, err = Decode[payload](rawEvent)
	if err != nil || decoded.Name != "y" {
		t.Fatalf("bytes decode: %+v %v", decoded, err)
	}

	rawMessage := NewEvent("decode.demo", json.RawMessage(`{"name":"z"}`))
	if decoded, err := Decode[payload](rawMessage); err != nil || decoded.Name != "z" {
		t.Fatalf("raw message decode: %+v %v", decoded, err)
	}

	if _, err := Decode[payload](NewEvent("decode.demo", nil)); err == nil {
		t.Fatal("expected error decoding nil payload")
	}
}

func TestPublishDoesNotMutateOrRetainCallerEvent(t *testing.T) {
	bus := testBus(t)
	received := make(chan Event, 4)
	if _, err := bus.Subscribe("ownership.demo", func(_ context.Context, delivery Delivery) error {
		time.Sleep(10 * time.Millisecond)
		received <- delivery.Event
		return nil
	}, WithBufferSize(4)); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	caller := Event{Topic: "ownership.demo"}.WithHeader("tag", "original")
	if err := bus.Publish(context.Background(), caller); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if caller.ID != "" || !caller.Timestamp.IsZero() {
		t.Fatalf("Publish mutated the caller event: %+v", caller)
	}

	// These changes happen after Publish returned. The delivery copy must be
	// unaffected, and the original event must remain usable by the caller.
	caller = caller.WithHeader("tag", "mutated")
	caller.ID = "mutated-id"

	delivered := waitValue(t, received, time.Second)
	if delivered.ID == "" || delivered.ID == "mutated-id" {
		t.Fatalf("unexpected delivered ID %q", delivered.ID)
	}
	if tag := delivered.GetHeader("tag"); tag != "original" {
		t.Fatalf("delivered header=%q, want original", tag)
	}
}

func TestPublishDuringRegistryChurn(t *testing.T) {
	bus := testBus(t)
	var delivered atomic.Int64
	handler := func(_ context.Context, _ Delivery) error {
		delivered.Add(1)
		return nil
	}

	stop := make(chan struct{})
	var churn sync.WaitGroup
	churn.Add(1)
	go func() {
		defer churn.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			sub, err := bus.Subscribe(fmt.Sprintf("churn.%d", i%5), handler,
				WithBufferSize(64), WithConcurrency(1))
			if err != nil {
				continue
			}
			sub.Unsubscribe()
		}
	}()

	for i := 0; i < 300; i++ {
		if err := bus.Publish(context.Background(), NewEvent("churn.1", i)); err != nil {
			// A subscriber may be removed between plan and enqueue; that is the
			// exact race this test exercises, not a publish bug.
			if errors.Is(err, ErrSubscriptionClosed) {
				continue
			}
			close(stop)
			churn.Wait()
			t.Fatalf("publish: %v", err)
		}
	}
	close(stop)
	churn.Wait()
	waitIdle(t, bus, 2*time.Second)

	// A final stable subscriber must still receive events after the churn.
	got := make(chan struct{}, 1)
	if _, err := bus.Subscribe("churn.1", func(_ context.Context, _ Delivery) error {
		select {
		case got <- struct{}{}:
		default:
		}
		return nil
	}); err != nil {
		t.Fatalf("subscribe after churn: %v", err)
	}
	if err := bus.Publish(context.Background(), NewEvent("churn.1", -1)); err != nil {
		t.Fatalf("publish after churn: %v", err)
	}
	waitValue(t, got, time.Second)
	if bus.Closed() {
		t.Fatal("bus closed during churn")
	}
}
