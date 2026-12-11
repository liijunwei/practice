package eventbus

import (
	"context"
	"testing"
)

type benchPayload struct {
	ID     string `json:"id"`
	Amount int64  `json:"amount"`
}

func BenchmarkPublishNoSubscribers(b *testing.B) {
	bus := New(WithDefaultRetry(NoRetry()))
	defer func() { _ = bus.Close() }()
	event := NewEvent("bench.none", benchPayload{ID: "x", Amount: 1})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := bus.Publish(context.Background(), event); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPublishSubscribe(b *testing.B) {
	bus := New(WithDefaultRetry(NoRetry()))
	defer func() { _ = bus.Close() }()
	if _, err := bus.Subscribe("bench.deliver", func(context.Context, Delivery) error {
		return nil
	}, WithConcurrency(4), WithBufferSize(1<<15)); err != nil {
		b.Fatal(err)
	}
	event := NewEvent("bench.deliver", benchPayload{ID: "x", Amount: 1})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := bus.Publish(context.Background(), event); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPublishSync(b *testing.B) {
	bus := New(WithDefaultRetry(NoRetry()))
	defer func() { _ = bus.Close() }()
	if _, err := bus.Subscribe("bench.sync", func(context.Context, Delivery) error {
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	event := NewEvent("bench.sync", benchPayload{ID: "x", Amount: 1})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := bus.PublishSync(context.Background(), event); err != nil {
			b.Fatal(err)
		}
	}
}
