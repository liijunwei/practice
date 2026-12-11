# agent.md — event-bus-demo 架构契约

本文件是修改本目录的**硬约束**；`ARCHITECTURE.md` 解释原因，本文件规定边界。
如果一次改动必须偏离这里，先在 commit message 里说明理由，并同步修改本文件，不要静默偏离。

## 一句话架构

**不可变值 + 纯函数核心 + 边沿状态。**
一次投递只经过一个状态提交点：`deliveryOutcome → settlement → Bus.apply`。

## 不可偏离的不变量

1. **Event / Headers / Delivery 是值。**
   - `With*` 返回副本，绝不原地修改接收者。
   - `Headers` 内部切片不导出；`All` 返回副本。
   - `Publish` 接收值，调用方返回后可以继续修改自己的副本。
   - `Payload` 是共享引用，handler 与发布方都不得原地修改它。

2. **Attempt 属于 Delivery，不属于 Event。**
   - handler 接收 `Delivery`；业务逻辑只读 `delivery.Event`。
   - 业务 handler 不应根据 `delivery.Attempt` 改变领域行为；重试是传输策略。

3. **路由真相只有 `routerState`。**
   - registry、pause/active 状态、queue-group cursors 一起放进不可变快照。
   - `Subscription` 不持有 active/paused 真相；它只持有运行时资源。
   - `buildPlan` 是纯函数；过滤器在锁外求值，plan 提交串行化。

4. **时间是值。**
   - retry 使用 `Scheduled{ID, Delivery, DueAt}`。
   - scheduler 必须支持按 ID 取消；`Clock` 必须提供可 stop 的 timer。
   - 投递循环里禁止 `time.Sleep`；等待由 scheduler 的 due/canceled channel 表达。
   - 有序分区的 retry 可以等待 due；这是顺序换吞吐的已知取舍。

5. **同步发布是边沿适配器。**
   - job 只携带数值 `waiter` id，不携带调用方的 mutex/channel。
   - `PublishSync` 用 waiter 注册表关联 outcome；不要再把 tracker 指针塞回 job。

6. **WAL 是封闭 sum type；死信与 durable pending 共用一条日志。**
   - 只允许 `put/ack/dead/undead/purge-dead`；每类记录只带自己的字段。
   - Store 实现 `DeadLetterStore` 时，WAL 同时记录 `put/ack/dead/undead/purge-dead`。
   - Store 支持 `DeadLetterStore` 时只用 store；否则只用内存 DLQ。
   - store 写失败不静默 fallback；durable 条目保持 pending，留给 Recover。
   - 不引入第三个死信 sink。
   - 死信进入 DLQ 即视为已确认 durable 条目。

7. **用户错误返回 error，内部不变量用 assert。**
   - topic、handler、JSON、重复 name、I/O、closed 状态 → error。
   - 数据形状、状态机、计数器下溢等库内部 bug → `assert` → `InvariantError`。
   - assert 永远开启；不要用 assert 替代类型设计，也不要把正常竞态变成 panic。

8. **零第三方依赖。**
   - 只使用标准库；新增依赖必须在 commit 里单独论证。

## 分层与所有权

| 层 / 文件 | 责任 |
| --- | --- |
| `event.go`, `delivery.go` | 不可变值、构造、Validate、Decode |
| `topic.go`, `retry.go`, `registry.go`, `router.go` | 纯匹配 / 纯重试决策 / 不可变快照 / 纯 plan |
| `assert.go`, `errors.go` | 不变量、FailureKind |
| `wal.go` 编解码部分 | 纯 WAL 记录编解码与 fold |
| `bus.go` | 协调边沿：publish/Recover/Shutdown |
| `lifecycle.go` | closed、publisher/worker 握手 |
| `scheduler.go`, `clock.go` | 时间与 retry 调度 |
| `subscription.go` | worker、队列、attempt 循环 |
| `settle.go` | outcome/settlement/apply/waiter |
| `deadletters.go`, `dlq.go` | 单一死信 sink 选择（store 或 memory） |
| `store.go`, `wal.go` 文件部分 | durable pending / dead letter 持久化 |
| `request.go` | Request/Reply 适配器，不属于核心路由 |

## 修改流程

1. 先读 `ARCHITECTURE.md` 和本文件。
2. 一次只做一个阶段；一个阶段一个 commit。
3. 每阶段必须跑：
   - `go test ./... -count=1`
   - `go test -race ./... -count=1`
   - `go run ./examples/demo`（12/12 PASS）
4. 新增状态、锁、抽象前先问：**它是否删除了至少两个旧状态/分支？** 不能回答就放回边沿或暂缓。
5. 新增/修改不变量时，同时更新本文件、`ARCHITECTURE.md` 和相关测试。
6. 新 API 必须有迁移说明；破坏性变更在 commit body 写清楚。

## 明确不做（避免过度设计）

- 不做 schema registry / codec 注册表；除非出现第二个真实消费者。
- 不做 effect system / IO monad；`settlement + apply` 已足够。
- 不做泛型事件框架；当前 `any + Decode/DecodeInto` 是边界取舍。
- 不做跨进程 broker、分布式协调、自动分片。
- 不为单一调用点引入 interface/泛型/中间层。
- 不添加“看起来更函数式”但增加实体数量的包装。
- 不同时保留两套配置路径；机制参数只保留一组 option。
- 不把 `PublishSync` 重写成大适配器，除非同步发布成为主要用例。

## 当前已知取舍

- `Payload` 仍是 `any`；durable 场景推荐 `NewJSONEvent`，`Publish` 在路由/入队前预检 JSON。
- 有序 retry 会等待 due，阻塞该分区；非阻塞 per-key gate 暂不做。
- 死信在 Store 支持时持久化，否则使用有界内存 sink；持久化失败不 fallback。
- Request/Reply 仍通过私有 `_reply.` topic；它是适配器，不要继续侵入核心。
