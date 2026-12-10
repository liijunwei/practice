package main

import (
	"context"
	"fmt"
	"time"

	"eventbus"
)

func section(title string) {
	fmt.Printf("\n== %s ==\n", title)
}

func info(format string, args ...any) {
	fmt.Printf("  "+format+"\n", args...)
}

func check(name string, ok bool) bool {
	if ok {
		fmt.Printf("  [PASS] %s\n", name)
	} else {
		fmt.Printf("  [FAIL] %s\n", name)
	}
	return ok
}

func waitIdle(ctx context.Context, bus *eventbus.Bus, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if bus.Stats().InFlight == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	stats := bus.Stats()
	return fmt.Errorf("等待总线空闲超时: in_flight=%d queued=%d", stats.InFlight, stats.Queued)
}

func mustSubscribe(bus *eventbus.Bus, topic string, handler eventbus.HandlerFunc, opts ...eventbus.SubscriptionOption) *eventbus.Subscription {
	sub, err := bus.Subscribe(topic, handler, opts...)
	if err != nil {
		panic(fmt.Sprintf("订阅 %s 失败: %v", topic, err))
	}
	return sub
}

func short(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}
