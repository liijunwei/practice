package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"eventbus"
)

type Charge struct {
	OrderID string `json:"order_id"`
	Amount  int64  `json:"amount_cents"`
}

func runRecovery(ctx context.Context, logger *slog.Logger) error {
	section("阶段 8 · 崩溃恢复（WAL + Recover）")
	dir, err := os.MkdirTemp("", "eventbus-recovery-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	walPath := filepath.Join(dir, "billing.wal")
	info("WAL 文件: %s", walPath)

	store1, err := eventbus.OpenFileStore(walPath)
	if err != nil {
		return fmt.Errorf("打开 WAL 失败: %w", err)
	}
	bus1 := eventbus.New(
		eventbus.WithStore(store1),
		eventbus.WithLogger(logger),
		eventbus.WithDefaultRetry(eventbus.NoRetry()),
	)

	started := make(chan struct{}, 8)
	if _, err := bus1.Subscribe("billing.charge", func(handlerCtx context.Context, _ eventbus.Delivery) error {
		select {
		case started <- struct{}{}:
		default:
		}
		// 模拟一个永远完成不了的外部调用，只能被 ctx 取消。
		<-handlerCtx.Done()
		return handlerCtx.Err()
	}, eventbus.WithDurable("billing"), eventbus.WithName("billing")); err != nil {
		return fmt.Errorf("订阅失败: %w", err)
	}

	for i := 1; i <= 3; i++ {
		event := eventbus.NewEvent("billing.charge", Charge{
			OrderID: fmt.Sprintf("ord-%d", 2000+i),
			Amount:  int64(1000 * i),
		})
		event.ID = fmt.Sprintf("evt-charge-%d", i)
		if err := bus1.Publish(ctx, event); err != nil {
			return fmt.Errorf("发布扣款事件失败: %w", err)
		}
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		return errors.New("handler 未能开始处理")
	}
	info("第一次启动：发布 3 个扣款事件，handler 阻塞在外部调用上")

	crashCtx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	shutdownErr := bus1.Shutdown(crashCtx)
	cancel()
	info("模拟崩溃（60ms 强制关闭）: %v", shutdownErr)
	if shutdownErr == nil {
		return errors.New("预期强制关闭返回超时错误，实际为 nil")
	}
	if !errors.Is(shutdownErr, context.DeadlineExceeded) {
		return fmt.Errorf("预期 context deadline exceeded，实际: %w", shutdownErr)
	}

	store2, err := eventbus.OpenFileStore(walPath)
	if err != nil {
		return fmt.Errorf("重新打开 WAL 失败: %w", err)
	}
	pending, err := store2.Pending(ctx)
	if err != nil {
		return fmt.Errorf("读取 WAL 失败: %w", err)
	}
	info("重启后从 WAL 读到未确认事件: %d 条", len(pending))
	if len(pending) != 3 {
		_ = store2.Close()
		return fmt.Errorf("未确认事件=%d，期望 3", len(pending))
	}

	bus2 := eventbus.New(
		eventbus.WithStore(store2),
		eventbus.WithLogger(logger),
		eventbus.WithDefaultRetry(eventbus.NoRetry()),
	)
	defer func() { _ = bus2.Close() }()

	var mu sync.Mutex
	var recovered []string
	if _, err := bus2.Subscribe("billing.charge", func(_ context.Context, delivery eventbus.Delivery) error {
		charge, err := eventbus.Decode[Charge](delivery.Event)
		if err != nil {
			return eventbus.Permanent(err)
		}
		mu.Lock()
		recovered = append(recovered, charge.OrderID)
		mu.Unlock()
		return nil
	}, eventbus.WithDurable("billing"), eventbus.WithName("billing")); err != nil {
		return fmt.Errorf("重新注册 durable 订阅失败: %w", err)
	}

	count, err := bus2.Recover(ctx)
	if err != nil {
		return fmt.Errorf("Recover 失败: %w", err)
	}
	if err := waitIdle(ctx, bus2, 3*time.Second); err != nil {
		return err
	}
	mu.Lock()
	recoveredCount := len(recovered)
	recoveredIDs := append([]string(nil), recovered...)
	mu.Unlock()
	info("Recover 重新投递 %d 条，成功处理 %d 条: %v", count, recoveredCount, recoveredIDs)
	if count != 3 || recoveredCount != 3 {
		return fmt.Errorf("恢复投递=%d 成功=%d，期望 3/3", count, recoveredCount)
	}
	info("确认后 WAL 待处理事件: %d 条", store2.Len())
	if store2.Len() != 0 {
		return fmt.Errorf("恢复后仍有 %d 条未确认事件", store2.Len())
	}

	secondShutdownCtx, cancelSecond := context.WithTimeout(context.Background(), 3*time.Second)
	if err := bus2.Shutdown(secondShutdownCtx); err != nil {
		cancelSecond()
		return fmt.Errorf("第二次关闭失败: %w", err)
	}
	cancelSecond()
	info("第二次启动优雅关闭完成（所有事件都已确认）")

	before, err := os.Stat(walPath)
	if err != nil {
		return err
	}
	store3, err := eventbus.OpenFileStore(walPath)
	if err != nil {
		return fmt.Errorf("打开 WAL 失败: %w", err)
	}
	if err := store3.Compact(); err != nil {
		_ = store3.Close()
		return fmt.Errorf("压缩 WAL 失败: %w", err)
	}
	if err := store3.Close(); err != nil {
		return err
	}
	after, err := os.Stat(walPath)
	if err != nil {
		return err
	}
	info("WAL 压缩（清理已确认记录）: %d -> %d 字节", before.Size(), after.Size())

	ok := true
	ok = check("强制关闭保留了 3 条未确认事件", len(pending) == 3) && ok
	ok = check("Recover 重新投递并确认 3 条事件", count == 3 && recoveredCount == 3 && after.Size() == 0) && ok
	if !ok {
		return errors.New("恢复场景断言失败")
	}
	return nil
}
