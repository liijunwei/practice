package eventbus

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestHeadersAreImmutable(t *testing.T) {
	base := Headers{}.With("a", "1")
	next := base.With("a", "2").With("b", "3")

	if got := base.Value("a"); got != "1" {
		t.Fatalf("base was mutated: a=%q", got)
	}
	if base.Len() != 1 {
		t.Fatalf("base length=%d, want 1", base.Len())
	}
	if got := next.Value("a"); got != "2" {
		t.Fatalf("next a=%q, want 2", got)
	}
	if got := next.Value("b"); got != "3" {
		t.Fatalf("next b=%q, want 3", got)
	}

	all := next.All()
	all[0].Value = "mutated"
	if got := next.Value("a"); got != "2" {
		t.Fatalf("All returned a shared slice: a=%q", got)
	}

	without := next.Without("a")
	if got := without.Value("a"); got != "" {
		t.Fatalf("without still has a=%q", got)
	}
	if got := next.Value("a"); got != "2" {
		t.Fatalf("Without mutated the receiver: a=%q", got)
	}

	raw, err := json.Marshal(next)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded Headers
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.Value("a") != "2" || decoded.Value("b") != "3" {
		t.Fatalf("roundtrip=%v", decoded.All())
	}
}

func TestEventWithReturnsCopy(t *testing.T) {
	base := NewEvent("orders.created", map[string]int{"id": 1})
	changed := base.
		WithID("evt-1").
		WithKey("customer-1").
		WithHeader("tenant", "acme").
		WithAttempt(3)

	if base.ID == "evt-1" || base.Key != "" || base.GetHeader("tenant") != "" || base.Attempt != 0 {
		t.Fatalf("base was mutated: %+v", base)
	}
	if changed.ID != "evt-1" || changed.Key != "customer-1" ||
		changed.GetHeader("tenant") != "acme" || changed.Attempt != 3 {
		t.Fatalf("unexpected changed event: %+v", changed)
	}

	raw, err := json.Marshal(changed)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded Event
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.ID != changed.ID || decoded.GetHeader("tenant") != "acme" {
		t.Fatalf("unexpected decoded event: %+v", decoded)
	}
	if !decoded.Timestamp.Equal(changed.Timestamp) {
		t.Fatalf("timestamp changed: %v != %v", decoded.Timestamp, changed.Timestamp)
	}
}

func TestDecideRetry(t *testing.T) {
	policy := RetryPolicy{
		MaxAttempts:    3,
		InitialBackoff: 10 * time.Millisecond,
		MaxBackoff:     100 * time.Millisecond,
		Multiplier:     2,
	}
	failure := errors.New("boom")

	first := decideRetry(policy, 1, failure, 0)
	if !first.Retry || first.Delay != 10*time.Millisecond {
		t.Fatalf("first decision=%+v", first)
	}
	second := decideRetry(policy, 2, failure, 0)
	if !second.Retry || second.Delay != 20*time.Millisecond {
		t.Fatalf("second decision=%+v", second)
	}
	if third := decideRetry(policy, 3, failure, 0); third.Retry {
		t.Fatalf("third decision should not retry: %+v", third)
	}
	if permanent := decideRetry(policy, 1, Permanent(failure), 0); permanent.Retry {
		t.Fatal("permanent error must not retry")
	}
	if noError := decideRetry(policy, 1, nil, 0); noError.Retry {
		t.Fatal("nil error must not retry")
	}

	filtered := policy
	filtered.RetryIf = func(error) bool { return false }
	if decision := decideRetry(filtered, 1, failure, 0); decision.Retry {
		t.Fatal("RetryIf=false must not retry")
	}
}

func TestRetryDelay(t *testing.T) {
	policy := RetryPolicy{
		InitialBackoff: 100 * time.Millisecond,
		MaxBackoff:     250 * time.Millisecond,
		Multiplier:     2,
		Jitter:         0.5,
	}
	if got := policy.delay(1, -1); got != 50*time.Millisecond {
		t.Fatalf("negative jitter delay=%v, want 50ms", got)
	}
	if got := policy.delay(1, 1); got != 150*time.Millisecond {
		t.Fatalf("positive jitter delay=%v, want 150ms", got)
	}
	if got := policy.delay(5, 0); got != 250*time.Millisecond {
		t.Fatalf("cap delay=%v, want 250ms", got)
	}

	tiny := RetryPolicy{InitialBackoff: time.Nanosecond, MaxBackoff: time.Nanosecond, Multiplier: 1}
	if got := tiny.delay(1, 0); got != time.Millisecond {
		t.Fatalf("floor delay=%v, want 1ms", got)
	}
}

func TestRegistryIsImmutableSnapshot(t *testing.T) {
	first := &Subscription{spec: subscriptionSpec{
		id: "s1", seq: 1, topic: "orders.created", name: "first", durable: "d1",
	}}
	second := &Subscription{spec: subscriptionSpec{
		id: "s2", seq: 2, topic: "orders.*", name: "second",
	}}

	empty := newRegistry()
	one := empty.add(first)
	two := one.add(second)

	if got := len(empty.snapshot()); got != 0 {
		t.Fatalf("empty snapshot has %d subs", got)
	}
	if got := len(one.snapshot()); got != 1 {
		t.Fatalf("one snapshot has %d subs", got)
	}
	if got := len(two.snapshot()); got != 2 {
		t.Fatalf("two snapshot has %d subs", got)
	}
	if one.durableByName("d1") != first {
		t.Fatal("durable lookup failed")
	}
	if !two.hasName("first") || !two.hasName("second") {
		t.Fatal("names were not registered")
	}

	matched := two.matching("orders.created")
	if len(matched) != 2 {
		t.Fatalf("matching=%d, want 2", len(matched))
	}
	if got := len(two.matching("payments.created")); got != 0 {
		t.Fatalf("unexpected matches: %d", got)
	}

	removed := two.remove(first)
	if got := len(two.snapshot()); got != 2 {
		t.Fatalf("remove mutated the original snapshot: %d", got)
	}
	if got := len(removed.snapshot()); got != 1 {
		t.Fatalf("removed snapshot=%d, want 1", got)
	}
	if removed.durableByName("d1") != nil {
		t.Fatal("durable entry survived removal")
	}
}

func TestWALCodecRoundTrip(t *testing.T) {
	event := NewEvent("orders.created", map[string]int{"id": 7}).
		WithID("evt-7").
		WithKey("customer-7").
		WithHeader("tenant", "acme")
	stored, err := newStoredEvent(event)
	if err != nil {
		t.Fatalf("stored event: %v", err)
	}

	put := walRecord{Op: "put", Event: stored, Targets: []string{"a", "b"}}
	raw, err := encodeWALRecord(put)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	state, err := decodeWAL(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if state.truncateAt != -1 || state.addNewline {
		t.Fatalf("unexpected state: %+v", state)
	}
	if len(state.records) != 1 {
		t.Fatalf("records=%d, want 1", len(state.records))
	}

	index := foldWAL(state.records)
	record, ok := index["evt-7"]
	if !ok {
		t.Fatal("event missing from folded index")
	}
	if len(record.Targets) != 2 {
		t.Fatalf("targets=%v", record.Targets)
	}
	if record.Event.Topic != "orders.created" || record.Event.Key != "customer-7" {
		t.Fatalf("event=%+v", record.Event)
	}
	if record.Event.GetHeader("tenant") != "acme" {
		t.Fatalf("headers=%v", record.Event.Headers.All())
	}
	if payload, err := Decode[map[string]int](record.Event); err != nil || payload["id"] != 7 {
		t.Fatalf("payload=%v err=%v", payload, err)
	}

	ack := walRecord{Op: "ack", ID: "evt-7", Target: "a"}
	index = foldWAL([]walRecord{put, ack})
	if got := index["evt-7"].Targets; len(got) != 1 || got[0] != "b" {
		t.Fatalf("targets after ack=%v", got)
	}
}

func TestDecodeWALTornTail(t *testing.T) {
	event := NewEvent("torn.demo", nil).WithID("evt-torn")
	stored, err := newStoredEvent(event)
	if err != nil {
		t.Fatalf("stored event: %v", err)
	}
	valid, err := encodeWALRecord(walRecord{Op: "put", Event: stored, Targets: []string{"a"}})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	data := append(append([]byte(nil), valid...), []byte(`{"op":"put","event":{"id":"partial`)...)

	state, err := decodeWAL(data)
	if err != nil {
		t.Fatalf("decode torn tail: %v", err)
	}
	if state.truncateAt != int64(len(valid)) {
		t.Fatalf("truncateAt=%d, want %d", state.truncateAt, len(valid))
	}
	if len(state.records) != 1 {
		t.Fatalf("records=%d, want 1", len(state.records))
	}

	if _, err := decodeWAL(append(append([]byte(nil), valid...), []byte("{bad}\n")...)); err == nil {
		t.Fatal("expected corrupt complete record to fail")
	}
}

func TestDecodeWALMissingNewline(t *testing.T) {
	event := NewEvent("newline.demo", nil).WithID("evt-newline")
	stored, err := newStoredEvent(event)
	if err != nil {
		t.Fatalf("stored event: %v", err)
	}
	line, err := encodeWALRecord(walRecord{Op: "put", Event: stored, Targets: []string{"a"}})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	state, err := decodeWAL(line[:len(line)-1])
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !state.addNewline || len(state.records) != 1 {
		t.Fatalf("unexpected state: %+v", state)
	}
}
