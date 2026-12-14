# Event Sourcing 设计说明

这是一个围绕事件溯源的小型 Spring Boot 项目。它只保留三部分：

- 可复用的事件溯源核心；
- 一个账户 / 冻结（account / debit_hold）示例；
- 暴露示例的最小 HTTP API。

数据库访问使用 MyBatis，事务使用 Spring 的 `@Transactional`，事件发布和消费使用 Spring 的 `ApplicationEventPublisher` / `@EventListener`。它不是 Go 版本接口的逐行翻译。

事件溯源相关异常统一放在 `dev.example.eventsourcing.exception` 包中。

## 1. 目标

- 事件流是聚合状态的唯一事实来源。
- 事件不可变，事件流按聚合有序，版本连续。
- 实时命令和历史重放使用同一个 `apply` 方法。
- 事件追加具有乐观并发保护。
- 事件持久化和基于事件的读模型更新在同一个事务边界内。
- 新增事件和状态迁移的位置明确、容易发现。

不在当前项目范围内：

- 全局事件订阅、事件总线、outbox；
- 快照、事件升级（upcasting）、归档；
- 跨聚合的异步最终一致投影；
- 事件全局位置编号。

## 2. 核心模型

### 2.1 EventType 与 DomainEvent

`EventType` 是持久化事件类型的契约：`code()` 是写入事件表的稳定值，`displayName()` 只用于展示，`eventClass()` 指向对应的事件类：

```java
public interface EventType {
    String code();
    String displayName();
    Class<? extends DomainEvent> eventClass();
}
```

每个聚合在 `events` 包中定义自己的枚举实现它：

```java
public enum AccountEventType implements EventType {
    ACCOUNT_CREATED("account.created", "账户已创建", AccountCreated.class),
    BALANCE_CHANGED("account.balance_changed", "余额已变更", BalanceChanged.class);
    ...
}
```

持久化只能使用显式的 `code`，不能使用 `Enum.name()` 或 `ordinal()`。由于 `Enum.name()` 已经是 final 方法，人类可读名称的访问器叫 `displayName()`。

`DomainEvent` 只描述领域事实，实现类使用不可变 record。事件 payload 通过 Jackson 多态类型读取：

```java
@JsonTypeInfo(use = JsonTypeInfo.Id.NAME, property = "event_type")
public interface DomainEvent {
    @JsonIgnore
    EventType eventType();
}
```

每个事件 record 直接返回事件类型枚举项：

```java
public record AccountCreated(BigDecimal initialBalance) implements DomainEvent {
    @Override
    public EventType eventType() {
        return AccountEventType.ACCOUNT_CREATED;
    }
}
```

事件按 package 分组，不再为每个聚合定义中间事件接口；每个聚合的事件放在该聚合下的独立 `events` 包中，`DomainEvent` 是唯一的公共事件契约。`eventType()` 不参与普通属性序列化，类型字段由 Jackson 的 `@JsonTypeInfo` 写入。

### 2.2 EventEnvelope

领域事件和基础设施元数据分开：

```java
public record EventEnvelope(
        String aggregateType,
        UUID aggregateId,
        int version,          // 每个聚合从 1 开始连续递增
        UUID parentId,        // 可选：导致该事件的另一个聚合
        EventType eventType,
        DomainEvent payload,
        long ctime) { ... }
```

只有 `payload` 被序列化到 `events.payload`；`version`、`parent_id`、`ctime` 等由事件存储列保存。`ctime`/`utime` 都是 Unix timestamp，单位为秒。

构造信封时会校验 `eventType` 与 `payload.eventType()` 一致。`parentId` 用于审计上下文，例如 `debit_hold.created` 指向对应账户；领域事件本身仍携带业务字段。

### 2.3 Jackson 多态与 JSON 编解码

事件类到 JSON subtype 的映射由事件类型枚举提供，不再维护单独的 `EventRegistry`。`EventSourcingConfiguration` 遍历每个事件类型枚举的 `values()`，把 `eventClass()` 和 `code()` 注册给 Jackson：

```java
SimpleModule subtypes = new SimpleModule("domain-event-subtypes");
for (EventType type : AccountEventType.values()) {
    subtypes.registerSubtypes(new NamedType(type.eventClass(), type.code()));
}
eventMapper.registerModule(subtypes);
```

这样新增事件只需要在 `AccountEventType` 中增加枚举项，带上事件类即可；不需要再维护另一张中心注册表。事件 payload 序列化后自带类型字段，例如：

```json
{"event_type":"account.created","initial_balance":100}
```

读取时 `JacksonEventPayloadCodec` 直接调用 `objectMapper.readValue(payload, DomainEvent.class)`，由 Jackson 根据 `event_type` 选择 subtype。数据库的 `events.event_type` 列仍保存同一个 code，MyBatis 事件存储会在读取时校验列值与 payload 类型一致。`V3__add_event_type_to_payload.sql` 为旧事件补齐了 payload 中的类型字段。

`JacksonEventPayloadCodec` 使用独立配置的 `ObjectMapper`，事件字段命名固定在事件基础设施中，不依赖 Web 层 Jackson 设置。`ExampleEventTypeTest` 会扫描 `dev.example.account` 包，检查每个事件类是否都被某个 `EventType` 枚举项引用。

## 3. 聚合接口与 Template Method

聚合不再继承抽象类，而是直接实现 `EventSourcedAggregate` 接口：

```java
public interface EventSourcedAggregate {
    AggregateState state();

    default UUID aggregateId() { ... }
    default String aggregateType() { ... }
    default int version() { ... }
    default List<EventEnvelope> pendingChanges() { ... }
    default boolean hasUncommittedChanges() { ... }
    default void markChangesCommitted() { ... }

    // Template hook
    void apply(DomainEvent event, EventEnvelope envelope);

    // Template methods
    default void emit(DomainEvent event) { emit(event, null); }
    default void emit(DomainEvent event, UUID parentId) {
        EventEnvelope envelope = state().nextEnvelope(event, parentId);
        apply(event, envelope);
        state().record(envelope);
    }
    default void applyHistory(EventEnvelope envelope) {
        state().validateHistory(envelope);
        apply(envelope.payload(), envelope);
        state().advanceHistory(envelope);
    }
}
```

这里固定的流程就是 Template Method：

```text
emit / applyHistory
  -> 创建或校验 EventEnvelope
  -> 调用聚合实现的 apply(...) 钩子
  -> 推进版本 / 记录 pending change
```

聚合只需要实现两个东西：

- `state()`：返回聚合组合的 `AggregateState`
- `apply(...)`：实现该事件对领域状态的具体修改

`AggregateState` 是普通组合对象，保存所有聚合共有的运行时数据：

```java
public final class AggregateState {
    private final UUID aggregateId;
    private final String aggregateType;
    private final Clock clock;
    private final List<EventEnvelope> pendingChanges;
    private int version;
}
```

这样 `Account`、`DebitHold` 都不再继承聚合基类。`DebitHold` 直接实现两个接口，也没有类继承：

```java
public final class DebitHold
        implements EventSourcedAggregate, StateMachine<DebitHoldStatus> { ... }
```

需要注意一个 Java 语言的限制：接口方法不能声明为 `protected`，所以 `apply(...)` 作为模板钩子必须是 `public`。它在语义上是框架回调，业务命令应调用 `emit(...)`，不要直接调用 `apply(...)`。这是放弃抽象类后换取“无继承 + 接口默认模板方法”的代价。

### 3.1 emit

`emit` 的过程：

1. 用 `version + 1` 创建信封；
2. 调用 `apply(event, envelope)` 修改内存状态；
3. 更新版本；
4. 把信封加入 `pendingChanges`。

如果 `apply` 抛出异常，版本和 pending 列表都不会改变。

### 3.2 applyHistory

重放时：

- 校验聚合 id、聚合类型和版本连续性；
- 调用同一个 `apply`；
- 只更新版本，不记录 pending change。

这保证“实时创建/修改”和“历史重放”不会出现两套状态计算逻辑。

## 4. 状态机

`StateMachine<S>`、`Transition<S>`、`StateTransitionResolver.nextState(...)` 定义合法的状态迁移：

```java
public interface StateMachine<S> {
    S currentState();
    List<Transition<S>> transitions();
}
```

`DebitHold` 的状态机：

```text
NEW --debit_hold.created--> CREATED
CREATED --debit_hold.returned--> RETURNED
CREATED --debit_hold.released--> RELEASED
```

迁移列表定义在 `DebitHold.TRANSITIONS`。`DebitHold.apply` 先调用：

```java
DebitHoldStatus next = StateTransitionResolver.nextState(this, event.eventType());
```

再处理事件。因此非法事件不会修改聚合状态，并会抛出 `NoTransitionException`。新增状态迁移的完整步骤见第 9 节。

`Account` 目前没有状态机；账户只允许创建和余额变动事件。如果以后需要状态，可以像 `DebitHold` 一样实现 `StateMachine<AccountStatus>`。

## 5. 持久化

### 5.1 EventStore 接口

```java
public interface EventStore {
    List<EventEnvelope> load(UUID aggregateId, int fromVersion);
    void append(String aggregateType, List<EventEnvelope> events);
}
```

- `load` 按 `version` 升序返回，`fromVersion` 为包含式下界。
- `append` 只接受同一聚合的事件，版本必须从当前最大版本的下一个开始并连续递增。
- 写入具有原子性；版本冲突抛出 `EventVersionConflictException`。

### 5.2 MyBatis 事件存储

核心实现是 `MyBatisEventStore`：

- `EventMapper.findByAggregateId` 读取事件流；
- `EventMapper.selectCurrentVersion` 读取当前最大版本；
- `EventMapper.insert` 写入事件；
- SQL 在 `src/main/resources/mapper/eventsourcing/EventMapper.xml`。

表结构：

```sql
CREATE TABLE events (
    aggregate_type VARCHAR(100) NOT NULL,
    aggregate_id   UUID         NOT NULL,
    version        INTEGER      NOT NULL,
    parent_id      UUID,
    event_type     VARCHAR(100) NOT NULL,
    payload        JSONB        NOT NULL,
    ctime          BIGINT       NOT NULL,
    PRIMARY KEY (aggregate_id, version)
);
```

`append` 先读取当前最大版本，确认待写入版本从 `max + 1` 开始且连续；然后逐条插入。在并发写入时，主键 `(aggregate_id, version)` 和唯一键冲突提供最终的乐观并发保护。

`MyBatisEventStore.append` 自身也标注了 `@Transactional`，保证直接调用事件存储时整批 INSERT 仍然是原子的。但“事件发布 + 投影更新”的原子性依赖外层事务，因此仓储的 `save` 方法同样标注 `@Transactional`；应用服务在跨聚合命令上再提供一个更大的事务边界。

MyBatis 映射行模型（`EventRow`、`AccountRow`）使用显式 XML result map，UUID 列以字符串形式穿过 JDBC 边界，时间列使用 Unix timestamp（秒，BIGINT）并以 `Long` 映射，避免依赖隐式类型转换。

### 5.3 InMemoryEventStore

`InMemoryEventStore` 提供相同语义的内存实现，用于核心单元测试。它验证版本连续性和冲突，不需要数据库。

## 6. Spring 事务和事件

### 6.1 事务

事务由 Spring 管理：

- `AccountService` 的命令方法使用 `@Transactional`；
- `AccountRepository.save` 和 `DebitHoldRepository.save` 也标注 `@Transactional`，保证即使脱离应用服务直接调用仓储，事件写入和监听器更新仍然在同一事务中；
- `EventSourcedRepository.save` 本身不管理事务，文档和示例要求它必须在事务中调用。

没有自定义 `TransactionRunner`，也没有 `AggregateLoader` / `AggregateSaver`。事件的持久化由 `EventStore` 完成，读模型更新由 Spring 事件监听器完成。

### 6.2 事件发布

`EventSourcedRepository.save`：

```java
eventStore.append(aggregate.aggregateType(), changes);
for (EventEnvelope change : changes) {
    eventPublisher.publishEvent(change);
}
aggregate.markChangesCommitted();
```

`ApplicationEventPublisher` 是 Spring 的标准事件发布器。每个持久化成功的事件信封都会作为一个 Spring 事件发布。

`AccountProjection` 的监听方法：

```java
@EventListener
public void on(EventEnvelope event) {
    if (!Account.TYPE.equals(event.aggregateType())) {
        return;
    }
    // 处理 account.created / account.balance_changed
}
```

默认的 Spring 事件分发是同步的，所以监听器在发布者所在线程和同一事务中执行。监听器更新 `accounts` 投影：

- 监听器正常完成：事件和投影在同一个事务提交；
- 监听器抛异常：事务回滚，事件记录不会保留。

如果某个扩展需要事务提交后再执行（例如发送外部通知），应使用：

```java
@TransactionalEventListener(phase = TransactionPhase.AFTER_COMMIT)
```

这种 AFTER_COMMIT 监听器属于另一个一致性语义：它不在原事务中，读模型更新也可能与事件提交存在短暂窗口。需要强一致读模型时继续使用同步 `@EventListener`。

`EventStore` 始终是事实来源；Spring 事件只是进程内通知机制，不能替代事件流的持久化。

### 6.3 pending changes 的清理

`EventSourcedRepository.save` 在事件写入和同步监听器都成功返回后调用 `aggregate.markChangesCommitted()`。如果事件写入失败或同步监听器抛出异常，pending changes 会保留。

聚合实例应视为一次用例/请求内的对象，不要在事务回滚后继续依赖它的内存状态。

## 7. 示例：Account 和 DebitHold

### 7.1 Account

账户事件：

- `account.created`：初始余额；
- `account.balance_changed`：`available_delta` 和 `pending_delta`。

账户的读取路径：

- 命令侧 `AccountRepository.load` 总是从事件流重放；
- 查询侧 `AccountProjection.findById` 从 `accounts` 读模型读取；
- 创建账户后，事件监听器同步插入 `accounts` 行，所以同一用例可以立即查询到投影。

`AccountProjection` 同时提供 `lock(accountId)`，执行 `SELECT ... FOR UPDATE`，为跨聚合命令锁定账户读模型行。

### 7.2 DebitHold

`DebitHold` 事件：

- `debit_hold.created`：`account_id`、`amount`，并把 `parent_id` 设为账户 id；
- `debit_hold.returned`：冻结返回；
- `debit_hold.released`：冻结释放。

`DebitHold` 没有投影表，读取时重放事件流。

### 7.3 跨聚合命令

`AccountService.createDebitHold` 在一个 `@Transactional` 方法中执行：

```text
transaction
  1. accountProjection.lock(accountId)           // SELECT ... FOR UPDATE
  2. account = accountRepository.load(accountId)  // 重放 account 事件
  3. 检查 available >= amount
  4. hold = DebitHold.create(...)
     debitHoldRepository.save(hold)               // 写入 debit_hold.created
  5. account.moveAvailableToPending(amount)
     accountRepository.save(account)              // 写入 account.balance_changed
  6. AccountProjection 监听器更新 accounts 表
commit
```

如果第 3 步失败，抛出 `NotEnoughBalanceException`；如果任何写入失败，整个事务回滚，不会留下“冻结存在但余额未变”的半状态。

## 8. MyBatis 分层

| 位置 | 职责 |
| --- | --- |
| `eventsourcing/mybatis/EventMapper.java` | 事件表 CRUD 的 MyBatis 接口 |
| `resources/mapper/eventsourcing/EventMapper.xml` | 事件表 SQL |
| `eventsourcing/mybatis/MyBatisEventStore.java` | 实现 EventStore，处理版本校验与编解码 |
| `account/persistence/AccountMapper.java` | 账户投影表 MyBatis 接口 |
| `resources/mapper/account/AccountMapper.xml` | 账户投影 SQL，包括 `FOR UPDATE` 和余额增量更新 |
| `account/AccountProjection.java` | 监听事件并调用 AccountMapper |
| `account/AccountView.java` | 读模型 DTO |

MyBatis 只负责数据库映射；事件类型解析、版本规则和聚合行为仍留在事件溯源核心中。

## 9. 扩展指南：新增事件、状态迁移和聚合

### 9.1 新增 account 事件

1. 在 `AccountEventType` 中新增枚举项，并带上事件类，例如 `ACCOUNT_CLOSED("account.closed", "账户已关闭", AccountClosed.class)`。
2. 在 `src/main/java/dev/example/account/events/` 中新增 record，实现 `DomainEvent`，并让 `eventType()` 返回该枚举项。
3. 在 `Account.apply(DomainEvent, EventEnvelope)` 中处理事件并修改状态。
4. 在 `Account` 中增加命令方法，用 `emit(...)` 发出该事件。
5. 如果它改变 `accounts` 读模型，在 `AccountProjection.on(...)` 中增加相应分支。
6. 添加测试。`ExampleEventTypeTest` 会扫描包中实现 `DomainEvent` 的事件类并与事件类型枚举比对。

示例：

```java
public record AccountFrozen(long ctime) implements DomainEvent {
    @Override
    public EventType eventType() {
        return AccountEventType.ACCOUNT_FROZEN;
    }
}
```

同一聚合内新增事件不需要改动中心配置；Jackson subtype 由 `AccountEventType.values()` 自动注册。只有新增一个事件类型枚举（通常是新增聚合）时，才需要在 `EventSourcingConfiguration` 的 subtype 注册代码中加入该枚举。

### 9.2 新增 debit_hold 事件和状态迁移

状态迁移只有一个定义位置：`DebitHold.TRANSITIONS`；事件处理位置是 `DebitHold.apply`。

完整步骤如下：

1. **新状态**：在 `DebitHoldStatus` 中增加枚举值，例如 `EXPIRED`。
2. **新事件**：在 `DebitHoldEventType` 中新增带事件类的枚举项，并在 `src/main/java/dev/example/account/debithold/events/` 新增 record，实现 `DomainEvent`。
3. **声明迁移**：在 `DebitHold.TRANSITIONS` 中添加边：

   ```java
   new Transition<>(
           DebitHoldStatus.CREATED,
           DebitHoldStatus.EXPIRED,
           DebitHoldEventType.DEBIT_HOLD_EXPIRED)
   ```

4. **处理事件**：在 `DebitHold.apply(...)` 中增加事件分支；状态校验由已有的 `StateTransitionResolver.nextState(this, event.eventType())` 自动完成。如果事件没有对应迁移，会抛 `NoTransitionException`。
5. **命令方法**：如果需要从业务代码触发，在 `DebitHold` 上新增方法，在方法中 `emit(...)`。参考现有的 `returnHold()`、`releaseHold()`。
6. **测试**：现有 `DebitHoldTest` 展示如何验证合法迁移和非法迁移。

### 9.3 新增一个聚合

1. 在该聚合下的 `events` 包定义事件类型枚举，实现 `EventType`，为每个事件提供显式 `code`、`displayName` 和 `eventClass`。
2. 定义事件 record，实现 `DomainEvent`，引用枚举项并实现 `eventType()`。
3. 在 `EventSourcingConfiguration` 的 subtype 注册处加入该事件类型枚举的 `values()`。
4. 编写聚合类，实现 `EventSourcedAggregate` 接口，提供 `state()` 和 `apply(...)`；需要状态约束时再实现 `StateMachine`。在构造函数中创建 `new AggregateState(aggregateId, TYPE, clock)`。
5. 提供创建方法（如 `open(...)`）和用于重放的工厂方法（如 `rehydrate(...)`）。
6. 创建仓储，包装 `EventSourcedRepository<A>`；保存方法加 `@Transactional`。
7. 如果需要读模型，创建投影监听器（`@EventListener` 或 `@TransactionalEventListener`），并用 MyBatis 更新对应表。
8. 如果需要新的数据库表，在 `src/main/resources/db/migration/` 增加 Flyway 迁移。
9. 添加事件类型完整性测试和领域/集成测试。

### 9.4 新增投影/副作用监听器

- 需要与事件提交强一致的读模型：使用 `@EventListener`，并在同一事务中通过 MyBatis 更新投影。
- 需要在事务提交后执行的外部通知或日志：使用 `@TransactionalEventListener(phase = AFTER_COMMIT)`。
- 监听器应通过 `aggregateType()` 或 payload 类型过滤自己关心的事件；当前 `AccountProjection` 就是示例。

## 10. 设计取舍和后续方向

- **没有快照**：当前每次命令都重放完整事件流。事件流变长后可增加快照。
- **没有全局位置和订阅**：当前仅按聚合加载事件。若需要异步投影或集成，可在 `events` 表增加全局位置列并扩展 EventStore。
- **没有事件 ID**：流位置由 `(aggregateId, version)` 确定。
- **没有事件升级机制**：新增字段应保持 Jackson 反序列化兼容，或后续引入 upcasting。
- **没有异步投影**：当前投影在事务内同步更新，读模型强一致；这换来了更简单的失败语义。
- **事件类型通过枚举与 Jackson subtype 注册**：持久化 code 与 Java 类名解耦，事件类由事件类型枚举显式提供；`ExampleEventTypeTest` 检查事件类与枚举映射完整。
- **MyBatis 行模型显式映射**：SQL 和 UUID/时间/金额转换都在 mapper XML 中清晰可见。
