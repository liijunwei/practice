# 架构：不可变数据 + 纯函数核心 + 边沿状态

这份文档解释重构后的组织方式。目标有三个：

1. **更容易理解**：数据是什么、谁改状态、一次投递在哪里结束，都能一眼找到。
2. **更容易维护**：决策逻辑是纯函数，可以不起 goroutine、不碰文件直接测试。
3. **push state to edges**：可变状态、I/O、时钟、随机数、goroutine 全部收缩到边沿；核心只做值变换。

---

## 1. 分层

```text
                         ┌─────────────────────────────────────┐
   Publish(Event)  ────▶ │  edge: normalize (ID / clock)       │
                         │  pure: registry.matching(topic)     │
                         │  edge: filter / queue group / order │
                         │  edge: WAL append (durable targets) │
                         │  edge: enqueue immutable jobs       │
                         └──────────────┬──────────────────────┘
                                        │
                    ┌───────────────────▼───────────────────┐
                    │ worker: handler attempt loop          │
                    │ pure decisions: decideRetry / delay   │
                    │ value result: deliveryOutcome         │
                    └───────────────────┬───────────────────┘
                                        │
                         ┌──────────────▼──────────────────────┐
                         │ edge: Bus.complete                  │
                         │  metrics / WAL ack / DLQ / tracker  │
                         └─────────────────────────────────────┘
```

### 纯核心（无 I/O、无 goroutine、无全局状态）

| 文件 | 内容 |
| --- | --- |
| `event.go` | 不可变 `Event`、`Headers`；`With*` 返回副本；`Decode` |
| `topic.go` | 通配符校验与 `matchTopic` |
| `retry.go` | `RetryPolicy`、`decideRetry`、`delay`（jitter 作为参数传入） |
| `registry.go` | 不可变订阅快照：`add` / `remove` / `matching` |
| `wal.go` 中的编解码 | `encodeWALRecord`、`decodeWAL`、`foldWAL` |
| `store.go` 中的值操作 | `mergeTargets`、`withoutTarget`、`sortPending` |

纯函数的特点：相同输入必得相同输出，不读时钟、不读随机数、不写文件。`retry.delay` 的随机抖动由调用方以 `jitter` 参数传入；WAL 解码只看 `[]byte`。

### 边沿（状态与副作用）

| 位置 | 状态 | 同步方式 |
| --- | --- | --- |
| `Bus.registry` | 当前订阅快照 | `atomic.Pointer[registry]`，写时复制 |
| `Bus.lifecycle` | closed 标志、publish WaitGroup | `sync.RWMutex` 仅保护“开始发布 / 关闭”握手 |
| `Subscription` | worker、队列、暂停/活跃标志 | channel + `atomic.Bool` |
| `Subscription.stats` | 每订阅计数 | `atomic` |
| `Bus.stats` | 总线计数 | `atomic` |
| `groupCounter` | 队列组轮询位置 | `sync.Mutex` + `atomic` |
| `deadLetterQueue` | 有界死信环形队列 | `sync.Mutex` |
| `FileStore` | pending 索引、文件 offset | `sync.Mutex` |
| `dedupeCache` | TTL 去重集合 | `sync.Mutex` |
| `runCtx` / `stopCh` / `workerStop` | 生命周期信号 | channel / context |

**已入队投递的唯一状态提交点是 `Bus.complete`。** worker 只计算 `deliveryOutcome`，不碰计数、WAL、死信或同步等待者；入队失败则由 `recordRejected` 单独结算。

---

## 2. 数据流

### 发布

1. `Publish` 接收 `Event` **值**。调用方之后修改自己的副本不会影响总线。
2. 补齐空 ID / 零时间戳（边沿时钟）。
3. `registry.Load()` 取不可变快照；`matching` 是纯匹配。
4. 边沿策略：过滤 panic 保护、跳过 paused/inactive、队列组轮询、优先级排序。
5. 若目标含 durable 订阅，先把事件追加到 Store（WAL）。
6. 对每个目标创建不可变 `job` 并入队；失败走 `recordRejected`。
7. 同步发布等待 `deliveryTracker`；异步发布到此返回。

### 投递

```text
worker
  └─ deliver(job) deliveryOutcome
        ├─ dedupe?                 -> skipped
        ├─ handler attempt         -> delivered
        ├─ decideRetry(...)        -> sleep -> attempt + 1
        ├─ retry exhausted/perm    -> dead-lettered
        └─ ctx/stop/workerStop     -> abandoned
  └─ Bus.complete(job, outcome)    <- 唯一状态提交点
```

`deliver` 的返回值和输入一样是值；它内部虽然会 `sleep`，但不修改任何总线状态。`complete` 负责：

- 成功：`Delivered++`、durable ack、tracker 结果；
- 去重跳过：`Skipped/Deduped++`、durable ack；
- 死信：`DeadLettered++`、写入 DLQ、durable ack、tracker 错误；
- 放弃：`Abandoned++`、**不** ack WAL（供下次 `Recover`）。

`InFlight` 在 `complete` 的 **defer** 中最后递减，因此 `InFlight == 0` 意味着“所有边沿效果都已落盘/入队/记录”，而不是“handler 刚返回”。

---

## 3. 关键不变量

1. **Event 一旦发布即视为不可变。**
   - `Event` 按值传递；`With*` 从不修改接收者。
   - `Headers` 内部切片不导出，`With/Without` 复制，`All` 返回副本。
   - `Payload` 仍是 `any`，可能指向 map/struct；约定 handler 与发布方不修改它。
2. **订阅快照不可变。**
   - 加/删订阅构造新 `registry`，再一次性替换指针。
   - Publish 读取快照期间不需要锁，也不会看到半更新状态。
3. **所有投递只结算一次。**
   - `job.once` + 单一 `complete` 路径，避免重复计数或重复 ack。
4. **WAL 先写后投。**
   - durable 目标先 `Append`，再入队；ack 只发生在 delivered / skipped / dead-lettered。
   - abandoned 不 ack，保证 `Recover` 能重放。
5. **死信是一个明确的状态。**
   - 进入 DLQ 即从 WAL 确认；DLQ 本身在内存中（见 README 边界）。

---

## 4. 为什么这样更好维护

- **测试纯逻辑不需要运行时**：`decideRetry`、`registry.add/remove`、`decodeWAL/foldWAL`、`Headers.With` 都有直接的表驱动测试。
- **状态改动只有一个入口**：排查“计数为什么不对”时只需看 `settle.go`，不用在 bus、subscription、job 之间跳转。
- **加/删订阅不再清 route cache**：旧实现的 `routeEpoch` + `sync.Map` + “epoch 不匹配就重建”被不可变快照替代，逻辑更短，也没有缓存泄漏。
- **Event 所有权不再靠文档约定**：值语义从类型上消除了“Publish 之后调用方改 header 导致 data race”的问题。
- **WAL 格式可单独验证**：编解码与文件写入分离，torn-tail / 短写回滚只是边沿策略。

---

## 5. 代价与取舍

- 每次 `Publish` 会拷贝一个 `Event` 值（几百字节以内，`Headers` 的底层切片共享，不是深拷贝）。
- 订阅变更时复制注册表（O(n)），对“订阅很少、发布很多”的典型场景更划算。
- `registry.matching` 每次发布线性扫描订阅；去掉了旧 route cache，减少状态与失效逻辑。订阅量特别大时可以再加**不可变**的匹配索引。
- `Payload` 仍是共享引用，无法用类型系统保证深不可变；durable 模式会 JSON 序列化，天然复制。
- goroutine 生命周期仍需要遵守文档（handler 尊重 ctx，不要在 handler 内 `Shutdown`）。
