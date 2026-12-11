# 架构：不可变值 + 纯函数核心 + 边沿状态

这份文档解释第 N 次重构后的组织方式。目标：

1. **事件是事实，投递是关系。** `Event` 不可变；`Attempt` 属于 `Delivery`。
2. **时间、路由、结算都是值。** retry 是 `Scheduled`，路由是 `routerState/routePlan`，结算是 `settlement`。
3. **状态与副作用只在边沿。** goroutine、channel、文件、时钟、随机数、计数器、waiter 都由 edge 服务持有。
4. **纯逻辑可以不起 runtime 直接测试。**

---

## 1. 分层

```text
Publish(Event)
  │
  ├─ edge:  normalize ID/timestamp (Clock)
  ├─ pure:  registry.matching(topic)
  ├─ edge:  user filters
  ├─ pure:  buildPlan(matched, status, allowed, cursors) -> routePlan
  ├─ edge:  commit routePlan cursors into routerState
  ├─ edge:  WAL append (durable targets)
  └─ edge:  enqueue job{Delivery, sub, waiterID}

worker
  ├─ edge:  handler(attempt) -> Delivery
  ├─ pure:  decideRetry / delay
  ├─ edge:  scheduler.Schedule(Scheduled{Delivery, DueAt})
  └─ value: deliveryOutcome
        │
        ▼
Bus.complete -> settlement (value)
        │
        ▼
Bus.apply (edge)
  ├─ metrics
  ├─ WAL ack
  ├─ deadLetterService
  ├─ waiterSet
  └─ InFlight-- (defer, last)
```

### 纯核心（无 I/O、无 goroutine、无全局状态）

| 文件 | 内容 |
| --- | --- |
| `event.go` | 不可变 `Event`、`Headers`、`Validate`、`Decode`、`DecodeInto` |
| `delivery.go` | 不可变 `Delivery`（Event + Attempt + Subscription 身份） |
| `topic.go` | 通配符校验与 `matchTopic` |
| `retry.go` | `RetryPolicy`、`decideRetry`、`delay`（jitter 参数化） |
| `registry.go` | 不可变订阅快照：add / remove / matching |
| `router.go` | `routerState`、`routePlan`、`buildPlan` |
| `errors.go` | `FailureKind` / `Failure` / `KindOf` |
| `assert.go` | 始终开启的内部不变量断言（`InvariantError`） |
| `wal.go` 编解码 | `put/ack/dead/undead/purge-dead` 封闭 sum type；`encodeWALRecord`、`decodeWAL`、`foldWAL` |
| `store.go` 值操作 | `mergeTargets`、`withoutTarget`、`sortPending`、`sortDeadLetters` |

### 边沿（状态与副作用）

| 组件 | 状态 | 同步方式 |
| --- | --- | --- |
| `lifecycle` | closed、publisher/worker WaitGroup、stop 信号 | RWMutex + atomic + channel |
| `routerState` (Bus.router) | 订阅、pause、group cursors | `atomic.Pointer` + `routerMu` 提交 |
| `Subscription` | workers、队列、stats | channel + atomic |
| `scheduler` | `Scheduled` 小顶堆、单 timer goroutine | mutex + channel |
| `Clock` | 时间来源 | 接口注入 |
| `waiterSet` | 同步发布的 waiter 注册表 | mutex |
| `deadLetterService` | 单一 sink：store-backed 或 memory | store mutex / queue mutex |
| `counters` | 总线/订阅指标 | atomic |
| `FileStore` | pending/dead 索引、文件 offset | mutex |

**已入队投递只有一个提交点：`Bus.complete` 构造 `settlement`，`Bus.apply` 应用它。** worker 不碰 metrics、WAL、DLQ 或 waiter。

---

## 2. 关键不变量

1. **Event 是事实。**
   - 值语义；`With*` 返回副本。
   - `Headers` 内部切片不导出，`With/Without` 复制，`All` 返回副本。
   - `Event.Validate` 检查 ID、timestamp、topic；`Publish` 在 normalize 后调用。
2. **Attempt 属于 Delivery。**
   - handler 接收 `Delivery`，不是 `Event`。
   - `delivery.Attempt` 是从 1 开始的投递尝试；业务 handler 不应据此改变业务语义（示例中的 flaky gateway 与 transport 重试解耦）。
3. **路由是一个值。**
   - `routerState` 包含 registry、active/paused status、group cursors；订阅/暂停/游标推进都产生新快照。
   - `buildPlan` 是纯函数；过滤器在锁外求值，状态变化时重算，不记录重复 metrics。
4. **内部不变量用断言，不用 error。**
   - `assert(cond, ...)` 永远开启；违反表示库的 bug，panic `InvariantError`。
   - 用户输入、I/O 错误、关闭状态仍然走 error，避免把正常失败变成崩溃。
5. **时间是值，且有身份。**
   - retry 变成 `Scheduled{ID, Delivery, DueAt}`，由单 timer goroutine 管理。
   - `Cancel(ScheduleID)` 可从 heap 移除；due/canceled channel 互斥。
   - `Clock` 提供可 stop 的 `Timer`，可注入；测试可以 `Advance`，不需要真实 sleep。
   - 严格 per-key 顺序仍要求 worker 等待 retry due；但等待的对象可观察、可取消，而不是 `time.Sleep`。
6. **结算是值。**
   - `deliveryOutcome` → `settlement` → `apply`。
   - `InFlight` 在 apply 的 defer 中最后递减，归零表示所有边沿效果已完成。
7. **工作日志只有一条。**
   - 当 Store 实现 `DeadLetterStore` 时，durable pending（`put`/`ack`）与 dead letter（`dead`/`undead`/`purge-dead`）共用同一个 WAL。
   - Store 支持 `DeadLetterStore` 时只用 store，否则只用内存 DLQ。
   - 持久化死信失败时不静默 fallback；durable 条目保持 pending。

---

## 3. 同步发布

`PublishSync` 不再把 `*deliveryTracker` 塞进 job。job 只携带数值 `waiter`：

```go
job{delivery: Delivery{...}, sub: sub, waiter: 42}
```

`waiterSet` 是边沿注册表：`add(targets)` 返回 ID，`complete`/`recordRejected` 调 `finish`，`apply` 完成后关闭 waiter。job 是值，worker 不知道调用方的 mutex/channel。

---

## 4. 为什么更好维护

- 新增 `Delivery` 后，`Event` 可以独立作为事实被存储/比较/传输；attempt、订阅身份不再污染事件。
- `routerState` 把“哪些订阅存在、哪些暂停、cursor 到哪”合并成一个值；`Pause`/`Unsubscribe` 是状态转换，不是隐藏 flag。
- `scheduler + Clock` 让 retry 时间可观察、可测试。
- `settlement + apply` 让“一次投递如何改变系统”只有一条路径。
- `waiterSet` 让同步发布成为边沿适配器，而不是 job 的字段。
- `DeadLetterStore` 让“未完成工作”和“死信”共享一条 append-only 日志，durable 与 DLQ 不再各说各话。
- 纯测试覆盖：topic、retry、plan、router transitions、WAL codec、settlement、waiter。

---

## 5. 代价与取舍

- 每次 publish 拷贝一个 `Event` 值；`Headers` 的底层切片共享（copy-on-write），不是深拷贝。
- 路由提交需要一个短 `routerMu` critical section；过滤器仍在锁外。相比旧的无锁 route cache，这是用少量串行换单一状态值和可测试性。
- 严格 per-key 顺序下，retry 会阻塞该分区等待 `Scheduled` due；非阻塞重试需要 per-key gate，属于下一阶段（如果愿意放松顺序）。
- `Payload` 仍是 `any`：这是应用边界，durable 模式要求 JSON；`Decode`/`DecodeInto` 是显式适配。完全 schema 化需要 typed event families 或 codec 注册表，未在本轮展开。
- `DeadLetterStore` 是可选能力；自定义 Store 不实现时使用内存 DLQ（容量有界，满了淘汰最旧）；实现时只有 store sink，失败不 fallback。
