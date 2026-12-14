# Event Sourcing 设计说明

本文说明 Java 版事件溯源部分的模型、事务边界和取舍。它对应 Go 项目的：

```text
internal/eventsourcing/
├── event.go
├── event_registry.go
├── state_machine.go
├── aggregate.go
├── aggregate_loader.go / aggregate_saver.go
├── event_store.go / repository.go
├── eventstore/event_store.go
├── eventstore/repository.go
├── eventstore/transaction.go
└── example/domain/...
```

## 1. 目标与非目标

目标：

- 领域事件不可变，事件流是聚合状态的唯一事实来源。
- 聚合只通过一个 `apply` 方法改变状态，实时写入与历史重放共用该路径。
- 事件按聚合流有序，版本连续，写入具有乐观并发保护。
- 事件追加与读模型投影在同一个事务边界内。
- 核心包不绑定 Spring，便于单元测试和替换基础设施。

非目标（原 Go 项目也没有）：

- 全局事件订阅 / 事件总线 / outbox。
- 快照、事件升级（upcasting）、事件归档。
- 跨聚合的最终一致投影重建任务。
- 事件的全局单调位置。

## 2. 核心模型

### 2.1 EventType 与 DomainEvent

`EventType` 是持久化的稳定名称，而不是 Java 类名：

```java
public record EventType(String value) { ... }
```

`DomainEvent` 只描述领域事实，建议实现为 record：

```java
public interface DomainEvent {
    EventType eventType();
}

public record AccountCreated(BigDecimal initialBalance) implements AccountEvent {
    public static final EventType EVENT_TYPE = EventType.of("account.created");
    @Override public EventType eventType() { return EVENT_TYPE; }
}
```

事件自身不携带 `version`、`createdAt` 这类基础设施元数据。和 Go 的 `BaseEvent` 相比，Java 将二者拆开：

- **payload**：只包含领域字段，存入 `events.payload`。
- **metadata**：`EventEnvelope` 持有，存入独立列。

这样做的好处是事件可以保持纯粹且不可变，基础设施也能统一设置版本和时间；代价是 `apply` 需要同时接收 payload 和信封（例如 `updatedAt` 用事件发生时间）。

### 2.2 EventEnvelope

```java
public record EventEnvelope(
    String aggregateType,
    UUID aggregateId,
    int version,          // 每个聚合从 1 开始递增
    UUID parentId,        // 可选：导致此事件的另一个聚合
    EventType eventType,
    DomainEvent payload,
    Instant createdAt) { ... }
```

构造时会校验 `eventType` 与 `payload.eventType()` 一致；版本必须为正。

`parentId` 在 debit_hold 上指向账户，便于审计“这笔冻结由哪个账户的操作引起”。它只作为关联元数据；`DebitHoldCreated` 仍显式携带 `accountId`，保证事件自身可独立解释。

### 2.3 EventRegistry

持久化事件用名称存储，因此读回时需要把名称解析成具体 Java 类型：

```java
EventRegistry registry = EventRegistry.builder()
    .register(AccountCreated.EVENT_TYPE, AccountCreated.class)
    .register(BalanceChanged.EVENT_TYPE, BalanceChanged.class)
    .register(DebitHoldCreated.EVENT_TYPE, DebitHoldCreated.class)
    // ...
    .build();
```

注册表是显式白名单：未注册的类型会以 `EventNotRegisteredException` 失败，而不是让 Jackson 任意实例化类。重复类型或重复类也会被拒绝。

与 Go 的一个差异：Go 通过状态机的 `Transitions` 来构造注册表，而 `Account` 没有实现 `GetTransitions()`，导致其注册表为空；Java 直接注册领域事件类，使 `account` 也能从事件存储完整重放。

## 3. 聚合根

`AggregateRoot` 是基类：

```java
public abstract class AggregateRoot {
    public final UUID aggregateId();
    public final int version();
    public final List<EventEnvelope> pendingChanges();
    public final boolean hasUncommittedChanges();

    public abstract String aggregateType();
    protected abstract void apply(DomainEvent event, EventEnvelope envelope);

    protected final void emit(DomainEvent event);
    protected final void emit(DomainEvent event, UUID parentId);

    public final void applyHistory(EventEnvelope envelope);
    public final void markChangesCommitted();
}
```

### 3.1 emit

`emit` 做四件事：

1. 以 `version + 1` 构造信封；
2. 调用同一套 `apply(event, envelope)` 改变内存状态；
3. 更新 `version`；
4. 把信封放进 `pendingChanges`，等待仓储持久化。

如果 `apply` 抛异常，版本和 pending 列表都不会改变。

### 3.2 applyHistory

重放时：

- 先校验聚合 id、聚合类型与版本必须连续（不能跳过版本）；
- 调用同一个 `apply`；
- 只更新 `version`，不记录 pending change。

这样不会出现“创建时一套逻辑、加载时另一套逻辑”的漂移问题。

### 3.3 投影加载

聚合可以从投影恢复，而不重放事件。例如 `Account.fromProjection(...)` 设置字段后调用 `restoreVersion(...)`。投影内容被信任为某个版本的完整状态；如果投影落后或损坏，下一次保存会因版本冲突失败，而不会覆盖事件流。

## 4. 状态机

`StateMachine<S>`、`Transition<S>`、`StateMachines.nextState(...)` 对应 Go 的 `StateMachine` / `Transition` / `TransistOnEvent`：

```java
public interface StateMachine<S> {
    S currentState();
    List<Transition<S>> transitions();
}

public final class StateMachines {
    public static <S> S nextState(StateMachine<S> machine, EventType eventType) {
        // 找到匹配当前状态和事件类型的 transition，否则 throw NoTransitionException
    }
}
```

`DebitHold` 的状态机：

```text
NEW --debit_hold.created--> CREATED
CREATED --debit_hold.returned--> RETURNED
CREATED --debit_hold.released--> RELEASED
```

状态机被放在 `apply` 内执行，因此重放历史事件也会经过状态校验。非法状态转换不会改变聚合状态。

`Account` 没有状态机限制（和 Go 示例一致）：账户只允许创建和余额变动两类事件。

## 5. 事件存储

接口：

```java
public interface EventStore {
    List<EventEnvelope> load(UUID aggregateId, int fromVersion);
    void append(String aggregateType, List<EventEnvelope> events);
}
```

约定：

- `load` 的结果按 `version` 升序，`fromVersion` 为包含式下界（`version >= fromVersion`）。
- `append` 只接受同一个聚合的事件，且版本必须连续。
- 任一事件写入失败，整批都不得生效。

### 5.1 PostgreSQL 实现

表结构（`V1__event_sourcing.sql`）：

```sql
CREATE TABLE events (
    aggregate_type VARCHAR(100) NOT NULL,
    aggregate_id   UUID         NOT NULL,
    version        INTEGER      NOT NULL,
    parent_id      UUID,
    event_type     VARCHAR(100) NOT NULL,
    payload        JSONB        NOT NULL,
    created_at     TIMESTAMPTZ  NOT NULL,
    PRIMARY KEY (aggregate_id, version)
);
```

`JdbcEventStore.append` 在一个事务里先读取当前最大版本，确认待写入批次从 `max + 1` 开始且内部连续（防止直接调用存储时写出空洞），再逐条 `INSERT`；捕获唯一键冲突（Spring `DuplicateKeyException`）并转换成 `EventVersionConflictException`。主键 `(aggregate_id, version)` 仍然是并发保护的最终来源，不依赖额外锁。

`load` 用 `payload::text` 取 JSON，经 `JacksonEventPayloadCodec` 用注册表还原成事件类；`version`、`created_at`、`parent_id` 等从列中恢复。

### 5.2 内存实现

`InMemoryEventStore` 使用 `Map<UUID, List<EventEnvelope>>` 并在追加时执行同样的版本连续性校验。它主要服务于：

- 核心单元测试；
- 不启动数据库时验证聚合行为。

### 5.3 全局位置

Go 版本没有全局事件位置，本移植也没有添加。当前仓储只按聚合加载。若后续需要订阅或重建投影，可以在 `events` 表加一个 `BIGSERIAL` 位置列，并新增按位置读取的接口；这不会影响现有聚合流的语义。

## 6. 仓储与事务

`AggregateRepository<A>` 保存时执行：

```java
List<EventEnvelope> changes = aggregate.pendingChanges();
if (changes.isEmpty()) return;

transactions.inTransaction(() -> {
    eventStore.append(aggregate.aggregateType(), changes);
    if (saver != null) {
        saver.save(aggregate);
    }
    return null;
});

transactions.afterCommit(aggregate::markChangesCommitted);
```

`TransactionRunner` 是宿主事务的端口：

- `inTransaction` 执行工作；
- `afterCommit` 在最终事务提交后执行清理。

Spring 适配器 `SpringTransactionRunner` 使用 `TransactionTemplate`，传播行为为 `REQUIRED`，所以多层 `save` 会加入外层服务事务。`afterCommit` 注册 `TransactionSynchronization`；若最终回滚，pending changes 不会被清空，调用方可以检查或重试。注意，事件冲突后的聚合已经处于新版本，正确恢复方式是重新加载聚合，而不是简单重试旧对象。

这一设计修复了 Go 实现中的两个细节：

1. Go 保存后没有清空 `uncommittedEvents`，对象无法再次安全保存；
2. Go 的 `Transaction(ctx, ...)` 对嵌套调用使用 pgx 的 savepoint 语义，Java 版则通过 Spring 的 `REQUIRED` 传播直接加入外层事务；两者都保证同一事务边界，但 Java 版额外把聚合 pending changes 的清理挂到最终 commit 上。

### 6.1 加载路径

`AggregateRepository.load(id)`：

- 配置了 `AggregateLoader`：直接从投影加载；
- 否则：`eventStore.load(id, 0)` 并按版本重放；
- 没有任何事件：`AggregateNotFoundException`。

`loadFromEventStore(id)` 始终重放，用于验证投影或重建读模型。账户使用投影加载，debit_hold 没有投影，因此总是重放。

### 6.2 投影失败

如果事件写入成功但投影更新失败，异常会令整个事务回滚，事件也不会保留；下一次事务会从一致状态重新开始。这要求投影更新使用同一个数据源并参与同一事务，示例中的 `AccountProjection` 正是如此。

## 7. 示例：账户与冻结

### 7.1 账户

`Account` 事件：

- `account.created`：初始余额；
- `account.balance_changed`：`available_delta` 与 `pending_delta`（`balance = available + pending`）。

`AccountProjection` 对应 `accounts` 表，既是 loader 也是 saver。`loadForUpdate` 使用 `SELECT ... FOR UPDATE`，供跨聚合操作锁定行。

### 7.2 debit_hold

`DebitHold` 事件：

- `debit_hold.created`：`account_id` 与 `amount`，同时把 `parent_id` 设为账户 id；
- `debit_hold.returned` / `debit_hold.released`：释放路径，示例服务里暂未暴露 HTTP 命令。

没有投影，读取时重放。

### 7.3 跨聚合事务

`EventsourcingExampleService.createDebitHold`：

```text
transaction
  1. account = accounts.loadLocked(accountId)  // SELECT ... FOR UPDATE
  2. if account.available < amount -> throw NotEnoughBalanceException
  3. hold = DebitHold.create(...)
     debitHolds.save(hold)                     // INSERT debit_hold.created
  4. account.moveAvailableToPending(amount)
     accounts.save(account)                    // INSERT account.balance_changed + upsert projection
commit
  afterCommit: 清理两个聚合的 pending changes
```

行锁使同一账户的余额变更串行化；事件存储的版本唯一约束提供第二层并发保护。任何一步失败都会回滚事件和投影，不会出现“冻结已写入但余额未扣减”的半状态。

与 Go 版本相比，余额判断修正为 `available < amount`，因此余额恰好等于扣款金额时可以成功。

## 8. 新增一个聚合的步骤

1. 定义事件 record，实现 `DomainEvent`，并声明 `EventType`。
2. 在 `EventRegistry` 中注册每个事件类型。
3. 编写聚合子类，实现 `aggregateType()` 与 `apply(...)`；必要时实现 `StateMachine`。
4. 提供创建方法和 `rehydrate` 工厂方法。
5. 创建 `AggregateRepository`，选择是否提供 `AggregateLoader` / `AggregateSaver`。
6. 如果使用投影，在同一事务里更新投影；为并发修改考虑行锁。
7. 需要 HTTP 时，把应用服务订单边界包在 `TransactionRunner.inTransaction` 中。
8. 在 `V*__*.sql` 里增加事件流之外的表（如果该聚合有投影），并在注册表里补上事件。

## 9. 与 Go 实现的对应表

| Go | Java |
| --- | --- |
| `Event` / `BaseEvent` | `DomainEvent` + `EventEnvelope` |
| `EventType` / `EventRegistry` | `EventType` / `EventRegistry`（显式类注册） |
| `Aggregate` / `BaseAggregate` | `AggregateRoot` |
| `StateMachine` / `Transition` / `TransistOnEvent` | `StateMachine<S>` / `Transition<S>` / `StateMachines.nextState` |
| `EventStore[T Aggregate]` | `EventStore` |
| `eventstore.EventStore` | `JdbcEventStore` |
| `AggregateRepository` | `AggregateRepository<A>` |
| `AggregateLoader` / `AggregateSaver` | 同名接口（`Optional` + 泛型） |
| `eventstore.Transaction(ctx, ...)` | `TransactionRunner` / `SpringTransactionRunner` |
| `EventModel` / `buildEventModel` | `EventEnvelope` + `JacksonEventPayloadCodec` |
| `NewAggregateRepository` 中 `name: "events"` 的建表 | Flyway `V1__event_sourcing.sql` |
| `eventstore.GetTx / WithTx` | Spring 事务同步，不再需要手工 context 传 tx |
| account / debit_hold 示例 | 同名领域，挂载在 `/api/**` |

## 10. 当前边界与后续工作

- 没有快照：没有投影的聚合每次加载都会重放完整事件流；长生命周期的流需要快照策略。
- 没有全局事件订阅：若需要异步读模型、通知或集成，应增加全局位置和投递机制。
- 没有事件版本升级策略：事件 schema 变更需要保持向后兼容或引入 upcasting。
- 每个事件没有单独的事件 id：流由 `(aggregateId, version)` 唯一确定；若跨系统集成需要全局事件 id，可在信封中增加。
- 投影重建工具尚未提供；但 `loadFromEventStore` 已能绕过投影重放，为后续构建重建任务保留了路径。
- 账号余额示例使用 `BigDecimal` 和 PostgreSQL `NUMERIC`，没有做货币舍入策略；真实金融场景需要明确精度与舍入规则。
