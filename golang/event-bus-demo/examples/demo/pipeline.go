package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"eventbus"
)

type Order struct {
	ID       string   `json:"id"`
	Customer string   `json:"customer"`
	Amount   int64    `json:"amount_cents"`
	Items    []string `json:"items"`
}

type Shipment struct {
	OrderID string `json:"order_id"`
	Carrier string `json:"carrier"`
}

type InventoryQuery struct {
	SKU string `json:"sku"`
	Qty int    `json:"qty"`
}

type InventoryReply struct {
	SKU       string `json:"sku"`
	Available int    `json:"available"`
}

type SeqEvent struct {
	Key   string `json:"key"`
	Index int    `json:"index"`
}

// paymentGateway is a tiny domain-level fake: it fails the first two charges
// for each order. It deliberately does not look at delivery attempts.
type paymentGateway struct {
	mu    sync.Mutex
	calls map[string]int
}

func newPaymentGateway() *paymentGateway {
	return &paymentGateway{calls: make(map[string]int)}
}

func (g *paymentGateway) charge(order Order) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls[order.ID]++
	if g.calls[order.ID] < 3 {
		return fmt.Errorf("支付网关超时（第 %d 次调用，订单 %s）", g.calls[order.ID], order.ID)
	}
	return nil
}

func runPipeline(ctx context.Context, logger *slog.Logger) error {
	section("阶段 1 · 发布订阅 / 通配符 / 队列组 / 过滤 / 重试")
	store := eventbus.NewMemoryStore()
	bus := eventbus.New(
		eventbus.WithLogger(logger),
		eventbus.WithStore(store),
		eventbus.WithDeadLetterCapacity(32),
		eventbus.WithDefaultRetry(eventbus.RetryPolicy{
			MaxAttempts:    3,
			InitialBackoff: 20 * time.Millisecond,
			MaxBackoff:     200 * time.Millisecond,
			Multiplier:     2,
			Jitter:         0.2,
		}),
	)
	defer func() { _ = bus.Close() }()
	info("总线已创建：内存 durable store + 死信队列(32) + 默认重试(3 次)")

	var (
		mu                sync.Mutex
		audit             []string
		validatorCounts   = make(map[string]int, 3)
		paid              = make(map[string]int, 8)
		notified          []string
		sequences         = make(map[string][]int, 3)
		shippingDelivered int
	)
	var validationOK atomic.Int64
	var dedupeHandled atomic.Int64
	var shippingUp atomic.Bool

	// 通配符订阅：能看到所有订单事件。
	mustSubscribe(bus, "orders.#", func(_ context.Context, delivery eventbus.Delivery) error {
		mu.Lock()
		audit = append(audit, delivery.Event.ID)
		mu.Unlock()
		return nil
	}, eventbus.WithName("audit"), eventbus.WithPriority(100))

	// 队列组：3 个成员竞争同一批订单校验任务。
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("validator-%d", i)
		mustSubscribe(bus, "orders.created", func(_ context.Context, delivery eventbus.Delivery) error {
			order, err := eventbus.Decode[Order](delivery.Event)
			if err != nil {
				return eventbus.Permanent(err)
			}
			if order.Amount <= 0 {
				return eventbus.Permanentf("金额非法: %d", order.Amount)
			}
			if len(order.Items) == 0 {
				return eventbus.Permanentf("订单 %s 没有商品", order.ID)
			}
			validationOK.Add(1)
			mu.Lock()
			validatorCounts[name]++
			mu.Unlock()
			return nil
		}, eventbus.WithQueueGroup("validators"), eventbus.WithName(name))
	}

	// Durable 订阅 + 重试：外部支付网关前两次超时，第 3 次成功。
	// 注意：重试次数属于投递历史，不应进入业务 Event；这里让网关自己模拟不稳定。
	gateway := newPaymentGateway()
	mustSubscribe(bus, "orders.created", func(_ context.Context, delivery eventbus.Delivery) error {
		order, err := eventbus.Decode[Order](delivery.Event)
		if err != nil {
			return eventbus.Permanent(err)
		}
		if order.Amount <= 0 {
			return eventbus.Permanentf("拒绝扣款: 金额 %d", order.Amount)
		}
		if err := gateway.charge(order); err != nil {
			return err
		}
		mu.Lock()
		paid[order.ID]++
		mu.Unlock()
		return nil
	},
		eventbus.WithDurable("payment"),
		eventbus.WithName("payment"),
		eventbus.WithConcurrency(4),
		eventbus.WithRetry(eventbus.RetryPolicy{
			MaxAttempts:    4,
			InitialBackoff: 10 * time.Millisecond,
			MaxBackoff:     80 * time.Millisecond,
			Multiplier:     2,
			Jitter:         0.1,
		}),
	)

	// 过滤订阅：只有高额订单才通知。
	mustSubscribe(bus, "orders.created", func(_ context.Context, delivery eventbus.Delivery) error {
		order, err := eventbus.Decode[Order](delivery.Event)
		if err != nil {
			return eventbus.Permanent(err)
		}
		mu.Lock()
		notified = append(notified, order.ID)
		mu.Unlock()
		return nil
	},
		eventbus.WithName("notifier"),
		eventbus.WithQueueGroup("notifiers"),
		eventbus.WithConcurrency(2),
		eventbus.WithFilter(func(event eventbus.Event) bool {
			order, err := eventbus.Decode[Order](event)
			return err == nil && order.Amount >= 50000
		}),
	)

	// panic 隔离：风控遇到 mallory 直接 panic，不能影响其它订阅者。
	mustSubscribe(bus, "orders.created", func(_ context.Context, delivery eventbus.Delivery) error {
		order, err := eventbus.Decode[Order](delivery.Event)
		if err != nil {
			return eventbus.Permanent(err)
		}
		if order.Customer == "mallory" {
			panic("欺诈模型命中订单 " + order.ID)
		}
		return nil
	}, eventbus.WithName("fraud"), eventbus.WithRetry(eventbus.NoRetry()))

	// 用于演示死信重放：仓储离线时发货失败。
	mustSubscribe(bus, "shipments.requested", func(_ context.Context, delivery eventbus.Delivery) error {
		if !shippingUp.Load() {
			return errors.New("仓储系统离线")
		}
		shipment, err := eventbus.Decode[Shipment](delivery.Event)
		if err != nil {
			return eventbus.Permanent(err)
		}
		if shipment.OrderID == "" {
			return eventbus.Permanent(errors.New("缺少订单号"))
		}
		mu.Lock()
		shippingDelivered++
		mu.Unlock()
		return nil
	}, eventbus.WithName("shipping"), eventbus.WithRetry(eventbus.NoRetry()))

	// 按 key 有序、并发消费的序号订阅。
	mustSubscribe(bus, "seq.demo", func(_ context.Context, delivery eventbus.Delivery) error {
		seq, err := eventbus.Decode[SeqEvent](delivery.Event)
		if err != nil {
			return eventbus.Permanent(err)
		}
		time.Sleep(300 * time.Microsecond)
		mu.Lock()
		sequences[seq.Key] = append(sequences[seq.Key], seq.Index)
		mu.Unlock()
		return nil
	}, eventbus.WithName("order-seq"), eventbus.WithConcurrency(4), eventbus.WithOrdered(true))

	// 幂等订阅：同一个 event ID 在窗口内只处理一次。
	mustSubscribe(bus, "dedupe.demo", func(_ context.Context, _ eventbus.Delivery) error {
		dedupeHandled.Add(1)
		return nil
	}, eventbus.WithName("idempotent"), eventbus.WithDedupe(time.Minute, 128))

	// 请求/响应：inventory.check 的响应方。
	mustSubscribe(bus, "inventory.check", func(handlerCtx context.Context, delivery eventbus.Delivery) error {
		query, err := eventbus.Decode[InventoryQuery](delivery.Event)
		if err != nil {
			return eventbus.Permanent(err)
		}
		if query.SKU == "unknown" {
			return eventbus.Permanent(errors.New("未知 SKU"))
		}
		return bus.Respond(handlerCtx, delivery.Event, InventoryReply{
			SKU:       query.SKU,
			Available: 42 - query.Qty,
		})
	}, eventbus.WithName("inventory"), eventbus.WithRetry(eventbus.NoRetry()))

	// 发布一批订单：4 个正常、1 个非法金额、1 个触发风控 panic。
	orders := []Order{
		{ID: "ord-1001", Customer: "alice", Amount: 12000, Items: []string{"book"}},
		{ID: "ord-1002", Customer: "bob", Amount: 56000, Items: []string{"laptop"}},
		{ID: "ord-1003", Customer: "carol", Amount: 8800, Items: []string{"pen"}},
		{ID: "ord-1004", Customer: "dave", Amount: 79900, Items: []string{"monitor", "dock"}},
		{ID: "ord-bad", Customer: "eve", Amount: 0, Items: []string{"nothing"}},
		{ID: "ord-1005", Customer: "mallory", Amount: 43000, Items: []string{"usb"}},
	}
	for _, order := range orders {
		event := eventbus.NewEvent("orders.created", order).WithKey(order.ID)
		event.ID = "evt-" + order.ID
		event = event.WithHeader(eventbus.HeaderSource, "demo")
		if err := bus.Publish(ctx, event); err != nil {
			return fmt.Errorf("发布订单 %s 失败: %w", order.ID, err)
		}
	}
	info("已发布 %d 个订单事件", len(orders))
	if err := waitIdle(ctx, bus, 5*time.Second); err != nil {
		return err
	}

	mu.Lock()
	auditCount := len(audit)
	paidCount := len(paid)
	notifiedCount := len(notified)
	distribution := make([]string, 0, len(validatorCounts))
	for name, count := range validatorCounts {
		distribution = append(distribution, fmt.Sprintf("%s=%d", name, count))
	}
	mu.Unlock()
	sort.Strings(distribution)

	info("audit（orders.#）收到 %d 个事件", auditCount)
	info("validators 队列组校验通过 %d 单，分配: %s", validationOK.Load(), strings.Join(distribution, ", "))
	info("payment 重试后成功 %d 单，累计重试 %d 次", paidCount, bus.Stats().Retried)
	info("notifier 过滤后只通知高额订单: %d 单", notifiedCount)

	if err := bus.Publish(ctx, eventbus.NewEvent("shipments.requested",
		Shipment{OrderID: "ord-1002", Carrier: "SF"})); err != nil {
		return fmt.Errorf("发布发货请求失败: %w", err)
	}
	if err := waitIdle(ctx, bus, 2*time.Second); err != nil {
		return err
	}
	info("仓储离线，发货请求进入死信队列（当前 %d 条）", bus.DeadLetterCount())

	section("阶段 2 · 同步发布：收集每个订阅者的投递结果")
	syncOrder := Order{ID: "ord-1006", Customer: "frank", Amount: 65000, Items: []string{"keyboard"}}
	syncEvent := eventbus.NewEvent("orders.created", syncOrder).WithKey(syncOrder.ID)
	syncEvent.ID = "evt-" + syncOrder.ID
	results, err := bus.PublishSync(ctx, syncEvent)
	if err != nil {
		return fmt.Errorf("同步发布失败: %w", err)
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].SubscriptionName < results[j].SubscriptionName
	})
	info("PublishSync 等到 %d 个订阅者全部确认:", len(results))
	for _, result := range results {
		status := "delivered"
		switch {
		case result.Dropped:
			status = "dropped"
		case result.Skipped:
			status = "skipped"
		case result.Err != nil:
			status = "error"
		}
		info("  %-14s %-10s attempts=%d", result.SubscriptionName, status, result.Attempts)
	}

	section("阶段 3 · 按 Key 有序 + 并发消费")
	keys := []string{"alpha", "beta", "gamma"}
	const perKey = 8
	var wg sync.WaitGroup
	errCh := make(chan error, len(keys)*perKey)
	for _, key := range keys {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			for i := 0; i < perKey; i++ {
				event := eventbus.NewEvent("seq.demo", SeqEvent{Key: key, Index: i}).WithKey(key)
				if err := bus.Publish(ctx, event); err != nil {
					errCh <- err
				}
			}
		}(key)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		return fmt.Errorf("发布序号事件失败: %w", err)
	}
	if err := waitIdle(ctx, bus, 3*time.Second); err != nil {
		return err
	}
	ordered := true
	mu.Lock()
	for _, key := range keys {
		got := sequences[key]
		if len(got) != perKey {
			ordered = false
			info("%s: 只收到 %d/%d 个事件", key, len(got), perKey)
			continue
		}
		for i, index := range got {
			if index != i {
				ordered = false
				info("%s: 第 %d 位收到 %d（乱序）", key, i, index)
				break
			}
		}
		info("%s: %v", key, got)
	}
	mu.Unlock()

	section("阶段 4 · 请求/响应 + 超时")
	requestCtx, cancel := context.WithTimeout(ctx, time.Second)
	reply, err := bus.Request(requestCtx, "inventory.check", InventoryQuery{SKU: "sku-42", Qty: 2})
	cancel()
	if err != nil {
		return fmt.Errorf("库存请求失败: %w", err)
	}
	inventory, err := eventbus.Decode[InventoryReply](reply)
	if err != nil {
		return err
	}
	info("库存查询 sku-42 返回 available=%d，correlation=%s",
		inventory.Available, short(reply.GetHeader(eventbus.HeaderCorrelationID), 8))

	timeoutCtx, cancelTimeout := context.WithTimeout(ctx, 250*time.Millisecond)
	_, timeoutErr := bus.Request(timeoutCtx, "inventory.check", InventoryQuery{SKU: "unknown"})
	cancelTimeout()
	timeoutOK := errors.Is(timeoutErr, eventbus.ErrRequestTimeout)
	info("未知 SKU 的请求在 250ms 后返回: %v", timeoutErr)

	section("阶段 5 · 幂等消费（event ID 去重）")
	dedupeEvent := eventbus.NewEvent("dedupe.demo", map[string]string{"order": "ord-1001"})
	dedupeEvent.ID = "evt-dedupe-1"
	if _, err := bus.PublishSync(ctx, dedupeEvent); err != nil {
		return err
	}
	if _, err := bus.PublishSync(ctx, dedupeEvent); err != nil {
		return err
	}
	info("同一 event ID 连续发布两次，handler 实际执行 %d 次", dedupeHandled.Load())

	section("阶段 6 · 死信队列与重放")
	letters := bus.DeadLetters()
	info("当前死信 %d 条:", len(letters))
	for _, letter := range letters {
		info("  %-12s %-20s attempts=%d error=%s",
			letter.SubscriptionName, letter.Topic, letter.Attempts, short(letter.Error, 52))
	}
	shippingUp.Store(true)
	replayed := 0
	for _, letter := range letters {
		if letter.Topic != "shipments.requested" {
			continue
		}
		if err := bus.ReplayDeadLetter(ctx, letter.ID); err != nil {
			return fmt.Errorf("重放死信失败: %w", err)
		}
		replayed++
	}
	if err := waitIdle(ctx, bus, 2*time.Second); err != nil {
		return err
	}
	info("仓储恢复后重放 %d 条发货死信，成功投递 %d 条", replayed, shippingDelivered)

	section("阶段 7 · 指标 / 断言 / 优雅关闭")
	stats := bus.Stats()
	info("published=%d delivered=%d failed=%d retried=%d dead_lettered=%d dropped=%d skipped=%d unmatched=%d",
		stats.Published, stats.Delivered, stats.Failed, stats.Retried,
		stats.DeadLettered, stats.Dropped, stats.Skipped, stats.Unmatched)
	info("订阅=%d 死信=%d in_flight=%d store_pending=%d",
		stats.Subscriptions, stats.DeadLetters, stats.InFlight, store.Len())

	subscriptions := bus.Subscriptions()
	sort.Slice(subscriptions, func(i, j int) bool {
		return subscriptions[i].Name() < subscriptions[j].Name()
	})
	info("按订阅统计:")
	for _, sub := range subscriptions {
		subStats := sub.Stats()
		info("  %-14s delivered=%-3d failed=%-2d retried=%-2d dropped=%-2d dead=%-2d deduped=%d",
			subStats.Name, subStats.Delivered, subStats.Failed, subStats.Retried,
			subStats.Dropped, subStats.DeadLettered, subStats.Deduped)
	}

	mu.Lock()
	auditCount = len(audit)
	paidCount = len(paid)
	notifiedCount = len(notified)
	mu.Unlock()

	panicContained := false
	for _, letter := range bus.DeadLetters() {
		if letter.SubscriptionName == "fraud" && strings.Contains(letter.Error, "panicked") {
			panicContained = true
		}
	}

	ok := true
	ok = check("通配符订阅收到全部 7 个订单事件", auditCount == 7) && ok
	ok = check("队列组完成 6 单校验，负载分摊到 3 个成员", validationOK.Load() == 6 && len(validatorCounts) == 3) && ok
	ok = check("支付经过重试后成功 6 单", paidCount == 6 && stats.Retried > 0) && ok
	ok = check("过滤订阅只处理 3 个高额订单", notifiedCount == 3) && ok
	ok = check("每个 key 的事件严格按发布顺序处理", ordered) && ok
	ok = check("请求/响应返回 40 件可用库存", inventory.Available == 40) && ok
	ok = check("无响应请求按预期超时", timeoutOK) && ok
	ok = check("同一 event ID 只被处理一次", dedupeHandled.Load() == 1) && ok
	ok = check("发货死信重放后成功投递", shippingDelivered == 1) && ok
	ok = check("handler panic 被隔离并进入死信", panicContained && !bus.Closed()) && ok
	if !ok {
		return errors.New("部分演示断言失败")
	}

	start := time.Now()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	err = bus.Shutdown(shutdownCtx)
	cancelShutdown()
	if err != nil {
		return fmt.Errorf("优雅关闭失败: %w", err)
	}
	info("优雅关闭完成，耗时 %s，最终 in_flight=%d abandoned=%d",
		time.Since(start).Round(100*time.Microsecond), bus.Stats().InFlight, bus.Stats().Abandoned)
	return nil
}
