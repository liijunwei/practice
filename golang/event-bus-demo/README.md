# eventbus — 可靠的进程内事件总线（Go）

一个零第三方依赖的 Go 事件总线：支持通配符主题、队列组、按 Key 有序消费、同步/异步发布、重试与退避、死信队列、请求/响应、幂等去重，以及基于 WAL 的 durable 订阅与崩溃恢复。

实现采用 **functional core / imperative shell**：事件与订阅快照不可变，路由/重试/WAL 编解码是纯函数，goroutine、channel、文件、时钟、随机数和计数器全部收缩到边沿。详见 [ARCHITECTURE.md](ARCHITECTURE.md)。

代码位于 `event-bus-demo/`，模块名 `eventbus`，只使用标准库。

```bash
make run          # 运行完整 demo（订单流水线 + 崩溃恢复）
make test         # 单元测试
make race         # 竞态检测
make bench        # 基准测试
```

---

## 为什么是“可靠”的？

| 机制 | 行为 |
| --- | --- |
| 至少一次投递 | 事件成功进入订阅队列后，handler 返回 `nil` 才算确认；失败会按策略重试 |
| 重试退避 | 指数退避 + 抖动 + 最大间隔；`Scheduled` 值 + 可注入 `Clock`；可配置哪些错误值得重试 |
| 永久错误 | `Failure{Kind: FailurePermanent}`（`eventbus.Permanent`）立即进入死信，不再重试 |
| panic 隔离 | handler panic 被 recover 成 `PanicError`，转死信，不影响其它订阅者与总线 |
| 死信队列 | 重试耗尽的事件进入 DLQ，可查看、重放、清空；Store 支持时与 WAL 共用日志，否则退回有界内存队列 |
| Durable 订阅 | 发布时先写 WAL 再投递；每个 durable 目标单独 ack；进程崩溃后 `Recover` 重放 |
| 优雅关闭 | 停止接收新事件，排空已入队事件；超时后取消 handler 的 context |
| 背压显式化 | 队列满时可选择阻塞（默认）、丢弃（`ErrDropped`）或报错（`ErrBackpressure`） |
| 幂等消费 | `WithDedupe` 在时间窗口内按 event ID 去重，缓解至少一次投递的重复 |
| 可观测 | 总线/订阅级原子计数：发布、成功、失败、重试、死信、丢弃、过滤、积压、待调度重试 |
| 内部不变量 | 始终开启的 `assert` + `InvariantError`；用户输入/I/O 仍返回 error |

**边界（重要）**：

- 这是**进程内**总线，不是跨进程消息队列；跨进程请使用 NATS JetStream / Kafka / Redis Streams 等。
- 语义是 **at-least-once**，不是 exactly-once；handler 需要幂等。
- 当配置的 Store 实现 `DeadLetterStore` 时，死信与 durable pending 共用同一条 WAL，可跨重启保留；否则退回内存 DLQ（有界）。事件进入 DLQ 后 durable store 即视为已确认。
- 使用 durable 订阅时 payload 必须可 JSON 序列化；`Publish` 在路由/入队前预检，失败直接返回 error。推荐 `NewJSONEvent`。从 `FileStore` 恢复后 payload 是 `json.RawMessage`（`MemoryStore` 保留原值），请统一用 `eventbus.Decode[T]` 解码。
- `Pause` 期间发布的事件不会补投；`Unsubscribe` 会放弃尚未投递的队列（durable 事件仍留在 WAL，可恢复）。
- handler 必须尊重 `ctx` 取消，否则强制关闭可能一直等待；不要在 handler 内调用 `Shutdown` / `Unsubscribe`。

---

## 特性一览

| 能力 | API |
| --- | --- |
| 不可变事件 | `Event` / `Headers` 值语义，`With*` 返回副本 |
| 显式 payload 契约 | `NewJSONEvent` 在构造时验证 JSON；`Decode` / `DecodeInto` 解码 |
| 投递关系值 | `Delivery{Event, Attempt, SubscriptionID, SubscriptionName}` |
| 路由快照 | `routerState`（registry + status + cursors）+ 纯 `buildPlan` |
| 时间调度 | `Scheduled{ID,Delivery,DueAt}` + 可取消 scheduler + 可 stop `Timer` + 可注入 `Clock` |
| 死信持久化 | `DeadLetterStore`（FileStore 与 durable pending 共用 WAL） |
| 主题通配符 | `orders.*`（一段）、`orders.#`（任意后缀） |
| 队列组（竞争消费） | `WithQueueGroup("validators")` |
| 按 Key 有序 + 并发 | `WithConcurrency(4)` + `WithOrdered(true)`（默认）+ `Event.WithKey` |
| 同步发布 | `PublishSync` 返回每个订阅者的 `DeliveryResult` |
| 异步发布 | `Publish`（仅等待入队/store 写入） |
| 过滤 | `WithFilter(func(Event) bool)` |
| 中间件 | `WithMiddleware` / `WithSubscriptionMiddleware` |
| 单次 handler 超时 | `WithHandlerTimeout` |
| 重试策略 | `WithRetry(RetryPolicy)` / `WithDefaultRetry` |
| 死信 | `DeadLetters` / `ReplayDeadLetter` / `PurgeDeadLetters` |
| Durable + 恢复 | `WithDurable(name)` + `WithStore(store)` + `Recover` |
| WAL | `OpenFileStore`、`WithStoreSync`、`Compact` |
| 请求/响应 | `Request` / `Respond`，默认 5s 超时 |
| 去重 | `WithDedupe(window, capacity)` |
| 背压 | `WithBackpressure(BackpressureBlock/Drop/Error)`、`WithBufferSize` |
| 生命周期 | `Pause` / `Resume` / `Unsubscribe` / `Shutdown` / `Close` |
| 指标 | `bus.Stats()` / `sub.Stats()` |
| 日志 | `WithLogger(*slog.Logger)` |

---

## 快速开始

```go
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"eventbus"
)

type Order struct {
	ID     string `json:"id"`
	Amount int64  `json:"amount_cents"`
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	store := eventbus.NewMemoryStore()
	bus := eventbus.New(
		eventbus.WithLogger(logger),
		eventbus.WithStore(store),
		eventbus.WithDeadLetterCapacity(128),
		eventbus.WithDefaultRetry(eventbus.DefaultRetryPolicy()),
	)
	defer bus.Close()

	// 1) 队列组：3 个 worker 竞争消费
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("validator-%d", i)
		_, err := bus.Subscribe("orders.created",
			func(_ context.Context, delivery eventbus.Delivery) error {
				order, err := eventbus.Decode[Order](delivery.Event)
				if err != nil {
					return eventbus.Permanent(err) // 数据坏了，不重试
				}
				if order.Amount <= 0 {
					return eventbus.Permanentf("金额非法: %d", order.Amount)
				}
				fmt.Println(name, "validated", order.ID)
				return nil
			},
			eventbus.WithName(name),
			eventbus.WithQueueGroup("validators"),
			eventbus.WithRetry(eventbus.RetryPolicy{
				MaxAttempts:    4,
				InitialBackoff: 20 * time.Millisecond,
				MaxBackoff:     time.Second,
				Multiplier:     2,
				Jitter:         0.2,
			}),
		)
		if err != nil {
			panic(err)
		}
	}

	// 2) 需要崩溃恢复的订阅
	sub, err := bus.Subscribe("orders.created", func(_ context.Context, delivery eventbus.Delivery) error {
		order, _ := eventbus.Decode[Order](delivery.Event)
		fmt.Println("charged", order.ID)
		return nil
	}, eventbus.WithDurable("payment"), eventbus.WithName("payment"))
	if err != nil {
		panic(err)
	}
	_ = sub

	// 3) 同步发布 + 逐订阅结果
	order := Order{ID: "ord-1", Amount: 9900}
	results, err := bus.PublishSync(context.Background(),
		eventbus.NewEvent("orders.created", order).WithKey(order.ID))
	if err != nil {
		fmt.Println("publish failed:", err) // 包含 DeadLetter 的 handler 错误
	}
	for _, result := range results {
		fmt.Printf("%s delivered=%v attempts=%d err=%v\n",
			result.SubscriptionName, result.Delivered, result.Attempts, result.Err)
	}

	// 4) 死信检查与重放
	for _, letter := range bus.DeadLetters() {
		fmt.Println("dead:", letter.SubscriptionName, letter.Attempts, letter.Error)
		if err := bus.ReplayDeadLetter(context.Background(), letter.ID); err != nil {
			fmt.Println("replay failed:", err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := bus.Shutdown(ctx); err != nil {
		fmt.Println("shutdown:", err)
	}
}
```

### 崩溃恢复

```go
store, _ := eventbus.OpenFileStore("/var/lib/myapp/events.wal")
bus := eventbus.New(eventbus.WithStore(store))

// 必须先注册 durable 订阅，再 Recover。
bus.Subscribe("billing.charge", chargeHandler, eventbus.WithDurable("billing"))

deliveries, err := bus.Recover(context.Background())
```

`Recover` 只会把事件投递给**同名 durable 订阅**；未注册的目标会继续留在 WAL 中并打印 warning。请在启动时调用一次。

> durable + 队列组：WAL 记录的是被选中的那个成员名。若要把两者组合使用，重启时必须注册同名成员，否则该事件会一直 pending。

### 请求 / 响应

```go
// 服务方
bus.Subscribe("inventory.check", func(ctx context.Context, delivery eventbus.Delivery) error {
	query, _ := eventbus.Decode[Query](delivery.Event)
	return bus.Respond(ctx, delivery.Event, Reply{Available: 42})
})

// 调用方
reply, err := bus.Request(ctx, "inventory.check", Query{SKU: "sku-1"})
if errors.Is(err, eventbus.ErrRequestTimeout) {
	// 超时（ctx 有 deadline 时以 ctx 为准，否则默认 5s）
}
```

---

## 核心语义

### 投递

- 每个匹配的订阅（或队列组中的一个成员）都会拿到一个不可变的 `Delivery` 值：它包含 `Event`、`Attempt`、订阅 ID/Name。`Attempt` 属于投递关系，不属于事件事实；`Headers` 通过 copy-on-write 共享内部数据。
- `Publish` 在事件进入每个目标队列后返回；返回 `error` 表示部分目标入队失败（`PublishError`，可用 `errors.Is` 检查 `ErrBackpressure` / `ErrDropped`）。
- `PublishSync` 等待所有目标 settle（成功/死信/丢弃/超时），返回逐订阅的 `DeliveryResult`；handler 失败也会通过聚合错误返回。
- `Publish` / `PublishSync` 接收 `Event` 值，调用方在返回后可以继续修改自己的副本，不会影响已入队的事件；payload 本身仍应视为不可变。
- 没有匹配订阅时返回 `nil`，并累加 `Stats().Unmatched`。

### 有序性

订阅默认开启有序。每个订阅有 `WithConcurrency(N)` 个 worker 和独立队列；事件按 `Event.Key` 的 FNV-1a 哈希固定到某个 worker，因此：

- 同一个 Key 的事件严格按入队顺序处理；
- 不同 Key 可并行；
- Key 为空时退化为轮询分配；
- 失败重试会阻塞该 Key 所在 worker（同 Key 后续事件等待），这是用吞吐换顺序的取舍。

### 时间与重试

- 失败 attempt 之后，`deliver` 不再 `time.Sleep`；它把 `Scheduled{Delivery, DueAt}` 交给 scheduler，等待 due channel。
- `Clock` 可注入（`WithClock`），测试可以推进虚拟时间，不需要真实等待。
- 严格 per-key 顺序会等待该 Key 的 retry due；scheduler 让这次等待成为可观察的状态，而不是栈里的 sleep。

### 路由状态

- `routerState` 是 registry + active/paused status + queue-group cursors 的不可变快照；`Subscription` 不持有 active/paused 真相。
- `buildPlan` 是纯函数：输入 matched/status/allowed/cursors，输出 targets 和新 cursors。
- 过滤器在 router 锁外执行；若状态在求值期间变化，plan 会重算，skipped metrics 只记录一次。

### 队列组

同 pattern + 同 group 的订阅组成竞争组，每个事件只会进入其中一个成员的队列（轮询选择，跳过 paused/inactive）。组内成员应使用相同的 filter，否则可能出现“选中后被过滤”的情况。

### 通配符

- `*` 匹配恰好一个 segment：`orders.*` 匹配 `orders.created`。
- `#` 匹配零个或多个尾部 segment，必须位于末尾：`orders.#` 匹配 `orders`、`orders.created.v2`。
- 发布主题不允许包含通配符。

### 重试与死信

- `RetryPolicy.MaxAttempts` 是总尝试次数（含首次），`1` 表示不重试。
- 退避按 `InitialBackoff * Multiplier^(attempt-1)` 增长，上限 `MaxBackoff`，可加 ±`Jitter`。
- `Permanent`、`PanicError` 跳过重试；`RetryIf` 可做更细的错误分类。
- 重试耗尽或遇到永久错误 → `DeadLetter{Event, SubscriptionName, Attempts, Error, Time}`；若 Store 实现 `DeadLetterStore`，死信与 durable pending 共用同一条 WAL。
- DLQ 默认容量 1024，满了淘汰最旧的一条（并计数）；`WithDeadLetterHandler` 可在入队时同步做外部持久化/告警。

### Durable 与 WAL

- durable 订阅要求 `WithStore`。发布时，若目标里含 durable 订阅，事件先写入 store，再入队。
- 每个 durable 目标独立 ack；所有目标都 settle 后事件才会从 WAL 消失。
- FileStore 是 append-only JSONL：
  ```json
  {"op":"put","event":{...},"targets":["payment"]}
  {"op":"ack","id":"...","target":"payment"}
  ```
- 默认每条记录 fsync；可用 `WithStoreSync(false)` 换取吞吐。
- 重启时自动重放 WAL；写到一半的尾部记录会被识别为 torn write 并截断，不会阻止启动。
- `Compact()` 用临时文件 + rename 重写，只保留 pending 记录。
- 同一个 WAL 文件只应由一个进程使用（没有跨进程文件锁）。
- ack 以 tombstone 形式追加；长期运行请定期调用 `Compact()`（例如低峰定时任务），否则 WAL 会持续增长，启动重放也会读取整个文件。

### 关闭

`Shutdown(ctx)`：

1. 标记关闭并拒绝新的 `Publish`（返回 `ErrBusClosed`）；
2. 等待正在发布/写 WAL 的调用结束；
3. 关闭 worker 的停止信号，排空队列；
4. `ctx` 到期则取消 `runCtx`，handler 通过 `ctx.Done()` 退出；
5. 最后关闭 store。未确认的 durable 事件留在 WAL，下次 `Recover` 继续。

`Close()` 是 30s 超时的 `Shutdown`。可以重复调用，返回第一次的结果。

### 背压

每个订阅的总缓冲为 `WithBufferSize`，按 worker 均分（至少 1）。队列满时：

- `BackpressureBlock`（默认）：发布方阻塞，直到有空间或 ctx/总线结束；
- `BackpressureDrop`：丢弃当前订阅的这次投递，返回 `ErrDropped`；
- `BackpressureError`：返回 `ErrBackpressure`。

非 Key 事件在队列满时会先尝试订阅内其它空闲 worker；带 Key 的有序事件固定到一个 worker，以保证顺序。

durable 订阅因队列满/超时未能入队时，事件仍保留在 WAL，可在之后调用 `Recover` 重新投递；只有 `BackpressureDrop` 被视为显式丢弃并 ack。

---

## Demo

`examples/demo` 是一个订单处理流水线，覆盖：通配符审计、3 成员队列组校验、durable 支付重试、金额过滤通知、风控 panic 隔离、按 Key 有序、请求/响应与超时、幂等去重、死信重放、优雅关闭，以及 60ms 强制关闭后的 WAL 恢复。

```bash
go run ./examples/demo
go run ./examples/demo -scenario pipeline
go run ./examples/demo -scenario recovery -v   # -v 打开库日志
```

输出节选：

```text
== 阶段 1 · 发布订阅 / 通配符 / 队列组 / 过滤 / 重试 ==
  总线已创建：内存 durable store + 死信队列(32) + 默认重试(3 次)
  已发布 6 个订单事件
  audit（orders.#）收到 6 个事件
  validators 队列组校验通过 5 单，分配: validator-1=2, validator-2=1, validator-3=2
  payment 重试后成功 5 单，累计重试 10 次
  notifier 过滤后只通知高额订单: 2 单
  仓储离线，发货请求进入死信队列（当前 4 条）

== 阶段 2 · 同步发布：收集每个订阅者的投递结果 ==
  PublishSync 等到 5 个订阅者全部确认:
    audit          delivered  attempts=1
    fraud          delivered  attempts=1
    notifier       delivered  attempts=1
    payment        delivered  attempts=3
    validator-1    delivered  attempts=1
...
== 阶段 8 · 崩溃恢复（WAL + Recover） ==
  模拟崩溃（60ms 强制关闭）: eventbus: draining deliveries: context deadline exceeded
  重启后从 WAL 读到未确认事件: 3 条
  Recover 重新投递 3 条，成功处理 3 条: [ord-2001 ord-2002 ord-2003]
  确认后 WAL 待处理事件: 0 条
  WAL 压缩（清理已确认记录）: 980 -> 0 字节
  [PASS] 强制关闭保留了 3 条未确认事件
  [PASS] Recover 重新投递并确认 3 条事件
```

所有断言读数为 PASS 时进程退出码为 0；任一断言失败返回非 0。

---

## 不可变性与 DOP 落点

| 旧问题 | 现在的做法 |
| --- | --- |
| `Publish` 持有调用方 `*Event`，调用方改 header 可能 data race | `Event` 是值；`Headers` 内部切片不导出，`With/Without` 返回副本 |
| `Attempt` 混在事件事实里 | `Delivery{Event, Attempt, SubscriptionID, SubscriptionName}`；handler 接收 Delivery |
| 订阅变更要清 route cache、维护 epoch | `routerState` 是不可变快照，registry/status/cursors 一起替换 |
| pause 与 group cursor 散落在 runtime 原子量/Map | 统一进 `routerState`；`buildPlan` 是纯函数 |
| 计数、WAL ack、死信、tracker 分散在 bus/subscription/job | `deliveryOutcome → settlement → Bus.apply` 单一路径 |
| `time.Sleep` 把重试时间藏在栈里 | `Scheduled` 值 + 可注入 `Clock` + 单 timer scheduler |
| 同步发布把 tracker 指针塞进 job | job 只带 `waiter` id；`waiterSet` 是边沿注册表 |
| 重试决策和 jitter 混在循环里 | `decideRetry` / `delay` 是纯函数，随机数由边沿传入 |
| durable pending 与内存 DLQ 是两份真相 | `DeadLetterStore`：Store 支持时同一 WAL 记录 pending/dead |
| WAL 解析和文件写入耦合 | `encodeWALRecord` / `decodeWAL` / `foldWAL` 只处理 `[]byte` 与记录值 |

细节见 [ARCHITECTURE.md](ARCHITECTURE.md)。

---

## API 速查

```go
// 总线
func New(opts ...BusOption) *Bus
func WithClock(clock Clock) BusOption
func (b *Bus) Subscribe(topic string, h HandlerFunc, opts ...SubscriptionOption) (*Subscription, error)
func (b *Bus) Publish(ctx context.Context, event Event) error
func (b *Bus) PublishSync(ctx context.Context, event Event) ([]DeliveryResult, error)
func (b *Bus) Recover(ctx context.Context) (int, error)
func (b *Bus) Request(ctx context.Context, topic string, payload any, opts ...RequestOption) (Event, error)
func (b *Bus) Respond(ctx context.Context, request Event, payload any) error
func (b *Bus) Shutdown(ctx context.Context) error
func (b *Bus) Close() error
func (b *Bus) Stats() BusStats
func (b *Bus) Subscriptions() []*Subscription
func (b *Bus) DeadLetters() []DeadLetter
func (b *Bus) ReplayDeadLetter(ctx context.Context, id string) error

// 事件 / 投递
func NewEvent(topic string, payload any) Event
func NewJSONEvent(topic string, payload any) (Event, error)
func Decode[T any](event Event) (T, error)
func (e Event) Validate() error
func (e Event) DecodeInto(target any) error
func Permanent(err error) error
func Permanentf(format string, args ...any) error
func KindOf(err error) FailureKind

type Delivery struct {
	Event
	Attempt          int
	SubscriptionID   string
	SubscriptionName string
}
type HandlerFunc func(ctx context.Context, delivery Delivery) error

// 时间 / 运行时策略
type Scheduled struct { ID ScheduleID; Delivery Delivery; DueAt time.Time }
type Clock interface { Now() time.Time; NewTimer(time.Duration) Timer }
type RuntimePolicy struct { Concurrency, BufferSize int; Backpressure BackpressurePolicy }

// 事件值
func (e Event) WithID(id string) Event
func (e Event) WithKey(key string) Event
func (e Event) WithHeader(name, value string) Event
func (h Headers) Get(name string) (string, bool)
func (h Headers) With(name, value string) Headers
func (h Headers) All() []Header

// 订阅
func WithRuntimePolicy(policy RuntimePolicy) SubscriptionOption
func (s *Subscription) Pause()
func (s *Subscription) Resume()
func (s *Subscription) Unsubscribe()
func (s *Subscription) Stats() SubscriptionStats

// Store
func NewMemoryStore() *MemoryStore
func OpenFileStore(path string, opts ...StoreOption) (*FileStore, error)
type DeadLetterStore interface {
	AppendDeadLetter(letter DeadLetter) error
	PendingDeadLetters(ctx context.Context) ([]DeadLetter, error)
	GetDeadLetter(id string) (DeadLetter, bool)
	RemoveDeadLetter(id string) error
	PurgeDeadLetters() (int, error)
	CountDeadLetters() int
}
```

完整选项见 [options.go](options.go)。

---

## 目录

```text
event-bus-demo/
├── event.go             # 不可变 Event / Headers、Decode
├── topic.go             # 纯通配符匹配
├── retry.go             # RetryPolicy、纯 decideRetry / delay、BackpressurePolicy
├── assert.go            # 始终开启的内部不变量断言 + InvariantError
├── delivery.go          # Delivery 值（Event + Attempt + Subscription）
├── registry.go          # 不可变订阅快照与匹配
├── router.go            # routerState（含 pause/cursors）+ 纯 buildPlan
├── scheduler.go         # Scheduled 值、定时堆、单 timer 边沿
├── clock.go             # 可注入 Clock
├── bus.go               # 协调边沿：发布、Recover、Shutdown
├── request.go           # Request/Reply 适配器
├── lifecycle.go         # closed/publisher/worker 握手
├── deadletters.go       # 死信 disposition（store-backed / memory fallback）
├── subscription.go      # worker、重试循环、投递结果
├── settle.go            # deliveryOutcome → settlement → apply、waiters
├── wal.go               # WAL 编解码（纯）+ FileStore（边沿）
├── store.go             # Store / DeadLetterStore 接口、MemoryStore
├── dlq.go               # 内存死信环形队列（fallback）
├── dedupe.go            # TTL 去重缓存
├── options.go           # 配置项
├── middleware.go        # Handler / Middleware / Chain
├── metrics.go           # 指标快照
├── errors.go            # 错误类型
├── doc.go               # 包文档与架构说明
├── ARCHITECTURE.md      # 分层、数据流、状态清单、不变量
├── *_test.go            # 68 个测试（含纯函数/调度器/计划/断言测试）+ 3 个 benchmark
└── examples/demo/       # 可运行 demo
```

---

## 测试与基准

```bash
make test    # go test ./... -count=1
make race    # go test -race ./... -count=1 -timeout 300s
make bench   # go test -run '^$' -bench . -benchmem
```

覆盖点包括：通配符匹配、队列组均摊、按 Key 有序、pause/resume、unsubscribe、中间件顺序、
重试成功/耗尽、永久错误、panic 隔离、两种背压、handler 超时、优雅关闭排空、强制关闭 + WAL 恢复、
WAL 重开/压缩/损坏检测/torn tail/短写回滚/幂等 ack、请求响应与超时、去重、并发发布（race）、
调用方事件所有权、注册表并发 churn、Delivery 语义、纯重试决策/延迟、可注入时钟、纯路由计划、waiter/settlement、不可变 Headers、WAL 编解码/fold、死信持久化、内部不变量断言、指标等。当前语句覆盖率约 81%。

在 Apple M4 上的参考结果（仅代表本机）：

```text
BenchmarkPublishNoSubscribers-10    53.5 ns/op    32 B/op    2 allocs/op
BenchmarkPublishSubscribe-10        392.0 ns/op    88 B/op    6 allocs/op
BenchmarkPublishSync-10             880.2 ns/op   424 B/op   11 allocs/op
```

---

## 从旧 API 迁移

| 旧 | 新 |
| --- | --- |
| `func(ctx, *eventbus.Event)` | `func(ctx, eventbus.Delivery)` |
| `ev.Attempt` | `delivery.Attempt`（Attempt 已移出 Event） |
| `NewEvent(...) *Event` | `NewEvent(...) Event`（值） |
| `ev.SetHeader(k, v)` | `ev = ev.WithHeader(k, v)` |
| `ev.Clone()` | 直接传值（不需要 Clone） |
| `bus.Request(...) (*Event, error)` | `bus.Request(...) (Event, error)` |
| `bus.Respond(ctx, *Event, payload)` | `bus.Respond(ctx, Event, payload)` |
| `Store.Append(*Event, targets)` | `Store.Append(Event, targets)` |
| `eventbus.Decode[T](*Event)` | `eventbus.Decode[T](Event)` |

`Event` 的导出字段可以直接读；需要派生新事件时使用 `WithID` / `WithKey` / `WithHeader` / `WithPayload` / `WithTimestamp`。`Headers` 是不可变类型，`Get` / `All` / `With` / `Without` 都不修改原值。`Delivery` 是“事件 + 投递关系”的不可变值；业务代码应使用 `delivery.Event`。

---

## 设计取舍

- **单进程、无 broker**：换来零依赖、低延迟、启动即用；代价是不能跨进程/跨机器。
- **每 worker 独立队列**：让 per-key 有序与并发兼得，也简化了背压；代价是缓冲按 worker 切分。
- **retry 由 scheduler 管理，但有序分区仍等待 due**：`Scheduled` 有 ID 可取消，timer 可 stop；保证同 Key 顺序。非阻塞重试需要 per-key gate，属于后续阶段。
- **WAL 记录 durable pending 与 dead letter**：非 durable 的成功投递不入盘；dead letter 在 Store 支持时持久化。
- **Payload 仍是 `any`**：它是应用边界；durable 场景推荐 `NewJSONEvent`（构造时校验 JSON），`Publish` 会在 store 前预检；handler 用 `Decode`/`DecodeInto` 显式解码。完全 schema 化需要 typed event families 或 codec 注册表。
- **路由提交有一个短锁**：过滤器在锁外，plan 提交串行化；换取单一 routerState 和可测试的纯 plan。
- **不变量用 assert，不用 error**：assert 永远开启，违反即 panic（`InvariantError`），表示库的 bug；topic/handler/JSON 等用户输入仍然返回 error。
- **死信视为已确认**：避免毒消息无限重放；Store 支持 `DeadLetterStore` 时自动持久化，否则可用 `WithDeadLetterHandler` 外置持久化。
- **JSON payload**：恢复后类型信息丢失，需要 `Decode[T]`；换来零依赖与可读的 WAL。
