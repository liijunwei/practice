# Account Event Sourcing

一个只聚焦 Event Sourcing 的 Spring Boot 示例项目，包含三部分：

1. **事件溯源核心框架**：聚合、事件、事件存储、事件注册与 JSON 编解码、状态机、事件发布。
2. **一个完整的例子**：`account` / `debit_hold`，展示账户事件流、跨聚合事务、读模型投影。
3. **一个最小 HTTP 接口**：`/api/account` 和 `/api/debit-hold`，用来运行和观察效果。

原先 Greenlight 的 movies、users、tokens、permissions、认证、限流、邮件、CORS 等无关代码已经删除。数据库访问使用 **MyBatis**，事件处理使用 Spring Boot/Spring 的方式（`@Transactional`、`ApplicationEventPublisher`、`@EventListener`）。

## 技术栈

- Java 17
- Spring Boot 3.5
- MyBatis 3.0.5（`mybatis-spring-boot-starter`）
- PostgreSQL 17（可用 `POSTGRES_IMAGE` 覆盖为其他版本）
- Flyway
- JUnit 5 + MockMvc + Testcontainers

## 快速开始

```sh
docker compose up -d
mvn spring-boot:run
```

服务默认监听 `http://localhost:4000`。

如果本机无法拉取 `postgres:17`，可以在项目根目录的 `.env` 中覆盖镜像，例如：

```sh
POSTGRES_IMAGE=postgres:15
```

默认数据库配置：

```text
URL:      jdbc:postgresql://localhost:55432/account_event_sourcing
username: account
password: 123
```

Flyway 启动时创建 `events` 和 `accounts` 两张表。

## 运行示例

创建账户（不传 body 时初始余额为 10000）：

```sh
ACCOUNT_ID=$(curl -s -X POST http://localhost:4000/api/account \
  -H 'Content-Type: application/json' \
  -d '{"initial_balance":"100"}' | jq -r .id)

curl -s "http://localhost:4000/api/account?id=$ACCOUNT_ID" | jq
```

账户和冻结的响应时间字段统一为 `ctime` / `utime` 的 Unix timestamp（秒）。

创建一个 30 的 `debit_hold`：

```sh
HOLD_ID=$(curl -s -X POST http://localhost:4000/api/debit-hold \
  -H 'Content-Type: application/json' \
  -d "{\"account_id\":\"$ACCOUNT_ID\",\"amount\":\"30\"}" | jq -r .id)

curl -s "http://localhost:4000/api/debit-hold?id=$HOLD_ID" | jq
curl -s "http://localhost:4000/api/account?id=$ACCOUNT_ID" | jq
```

第二个请求之后账户应该变成：

```text
balance   = 100
available = 70
pending   = 30
version   = 2
```

查看事件流：

```sh
docker compose exec -T postgres psql -U account -d account_event_sourcing -c \
  "SELECT aggregate_type, aggregate_id, version, parent_id, event_type, payload
   FROM events
   ORDER BY ctime, version;"
```

## 工作方式

一次保存的路径：

```text
command
  -> aggregate.emit(event)                     # 只修改内存状态并记录 pending change
  -> EventSourcedRepository.save(aggregate)    # 在事务中执行
       -> MyBatisEventStore.append(events)     # INSERT INTO events
       -> ApplicationEventPublisher.publishEvent(envelope)
            -> AccountProjection @EventListener  # 同步更新 accounts 读模型
       -> aggregate.markChangesCommitted()
  -> transaction commit
```

关键点：

- `events` 表是事实来源，`accounts` 表只是由事件投影出来的读模型。
- `(aggregate_id, version)` 是事件表主键，也是乐观并发控制；版本冲突时不会重复写入。
- 聚合的实时创建/修改与历史重放走同一个 `apply(...)`。
- 聚合实现 `EventSourcedAggregate` 接口；接口默认方法 `emit(...)` / `applyHistory(...)` 是 Template Method，聚合只实现 `apply(...)` 这个 hook，并通过组合的 `AggregateState` 保存 id、version 和 pending changes。
- 事件持久化成功后，通过 Spring 的 `ApplicationEventPublisher` 发布 `EventEnvelope`。
- `AccountProjection` 使用 `@EventListener` 在**同一个事务内**同步更新读模型；如果它抛出异常，事件写入也会回滚。
- 如果某个副作用必须在事务提交后才做（例如调用外部服务），应使用 `@TransactionalEventListener(phase = AFTER_COMMIT)`。
- `@Transactional` 放在应用服务和事件仓储方法上；没有自定义事务抽象，也没有 Loader/Saver 接口。
- `Account` 每次命令都从事件流重放，读接口从 `accounts` 投影读取；`DebitHold` 没有投影，所有读取都重放事件。
- 跨聚合的 `debit_hold` 用例中，先用 `SELECT ... FOR UPDATE` 锁定账户投影行，再重放账户、追加冻结事件和余额变动事件，全部在同一事务提交。

## 新增事件与状态迁移

这是扩展本项目时最重要的部分。事件通过 package 分组，而不是通过中间事件接口划分；每个聚合的事件放在该聚合下的独立 `events` 包中，`DomainEvent` 是唯一的公共事件契约。

- 账户事件在 `src/main/java/dev/example/account/events/`。
- 冻结事件在 `src/main/java/dev/example/account/debithold/events/`。

每个事件包中都有一个实现 `EventType` 的枚举：`AccountEventType` 和 `DebitHoldEventType`。枚举同时保存持久化用的显式 `code` 和展示用的 `name`；`code` 是写入 `events.event_type` 的值，不能依赖枚举的 `name()` 或 `ordinal()`。

### 新增 account 事件

以新增 `account.closed` 为例：

1. 在 `AccountEventType` 中增加枚举项：

   ```java
   ACCOUNT_CLOSED("account.closed", "账户已关闭");
   ```

2. 在 `src/main/java/dev/example/account/events/` 新建事件 record，实现 `DomainEvent`，并引用该枚举项：

   ```java
   public record AccountClosed(long ctime) implements DomainEvent {
       public static final AccountEventType EVENT_TYPE = AccountEventType.ACCOUNT_CLOSED;

       @Override
       public EventType eventType() {
           return EVENT_TYPE;
       }
   }
   ```

3. 在 `src/main/java/dev/example/config/EventSourcingConfiguration.java` 的 `eventRegistry()` 中注册：

   ```java
   .register(AccountEventType.ACCOUNT_CLOSED, AccountClosed.class)
   ```

4. 在 `Account.java` 的 `apply(DomainEvent, EventEnvelope)` 中处理该事件，修改账户状态。
5. 如果该事件改变 `accounts` 读模型，在 `AccountProjection.java` 的 `on(EventEnvelope)` 中增加处理。
6. 在 `Account` 上增加相应的命令方法（通过 `emit(...)` 产生事件）。
7. 添加测试。`ExampleEventRegistrationTest` 会扫描 `dev.example.account` 包中实现 `DomainEvent` 的类，检查它们是否都已在注册表中登记；忘记第 2/3 步会失败。

### 新增 debit_hold 事件和状态迁移

以新增 `EXPIRED` 状态为例，涉及四个位置：

1. **状态**：在 `src/main/java/dev/example/account/debithold/DebitHoldStatus.java` 增加枚举值。
2. **事件**：在 `DebitHoldEventType` 中增加枚举项，并在 `src/main/java/dev/example/account/debithold/events/` 新建事件 record，实现 `DomainEvent`、声明 `EVENT_TYPE`。
3. **注册**：在 `EventSourcingConfiguration.eventRegistry()` 中注册事件类型。
4. **状态迁移**：在 `src/main/java/dev/example/account/debithold/DebitHold.java` 的 `TRANSITIONS` 中增加边：

   ```java
   new Transition<>(
       DebitHoldStatus.CREATED,
       DebitHoldStatus.EXPIRED,
       DebitHoldExpired.EVENT_TYPE)
   ```

5. **事件处理**：在 `DebitHold.apply(...)` 中处理该事件。状态校验已经由下面这行统一完成：

   ```java
   DebitHoldStatus next = StateTransitionResolver.nextState(this, event.eventType());
   ```

   如果没有声明对应的 `Transition`，会抛 `NoTransitionException`。
6. 如果该状态需要命令入口，在 `DebitHold` 上增加类似 `returnHold()` / `releaseHold()` 的方法。
7. 添加测试，参考 `DebitHoldTest`。

**一句话总结**：

- 新事件：事件类型枚举项 + 事件 record（实现 `DomainEvent`）+ `EventSourcingConfiguration.eventRegistry()` + 聚合的 `apply`，需要时再更新投影监听器。
- 新状态迁移：`DebitHoldStatus` + `DebitHold.TRANSITIONS`，并在同一聚合的 `apply` 中处理事件。
- 账户目前没有状态机；如果以后需要，给 `Account` 实现 `StateMachine<AccountStatus>`，方式与 `DebitHold` 相同。

## 数据库与 MyBatis

- `src/main/resources/db/migration/V1__event_sourcing.sql`
  - `events`：事件表，主键 `(aggregate_id, version)`。
  - `accounts`：账户读模型投影表。
- `src/main/java/dev/example/eventsourcing/mybatis/`
  - `EventMapper`、`MyBatisEventStore`、`EventRow`。
- `src/main/resources/mapper/eventsourcing/EventMapper.xml`
- `src/main/java/dev/example/account/persistence/`
  - `AccountMapper`、`AccountRow`。
- `src/main/resources/mapper/account/AccountMapper.xml`

事件 JSON payload 由 `JacksonEventPayloadCodec` 处理；事件类到 JSON 的字段名在 `EventSourcingConfiguration#eventPayloadCodec` 中固定，不跟随 Web 层 Jackson 配置变化。

## 测试

```sh
mvn test
```

- 单元测试不需要数据库，覆盖聚合、事件重放、事件注册、状态机、乐观并发、事件发布等。
- 集成测试用 Testcontainers 启动 PostgreSQL，覆盖 MyBatis 事件存储、投影、跨聚合事务和 HTTP 接口。
- 没有 Docker 时，集成测试会被跳过，其余测试仍会运行。
- 使用 Colima 时，Testcontainers 可能需要显式指定 Docker socket：

  ```sh
  export DOCKER_HOST=unix://$HOME/.colima/default/docker.sock
  mvn test
  ```

- 如果无法拉取默认的 `postgres:17`，可指定本地镜像：

  ```sh
  TEST_POSTGRES_IMAGE=postgres:15 mvn test
  ```

本机调试时如 Ryuk 容器无法启动，可临时设置 `TESTCONTAINERS_RYUK_DISABLED=true`。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `SERVER_PORT` | `4000` | HTTP 端口 |
| `SPRING_DATASOURCE_URL` | `jdbc:postgresql://localhost:55432/account_event_sourcing` | JDBC URL |
| `SPRING_DATASOURCE_USERNAME` | `account` | 数据库用户 |
| `SPRING_DATASOURCE_PASSWORD` | `123` | 数据库密码 |
| `POSTGRES_IMAGE` | `postgres:17` | 仅 Docker Compose 使用 |

## 项目结构

```text
src/main/java/dev/example/
├── AccountEventSourcingApplication.java
├── eventsourcing/                     # 事件溯源核心
│   ├── EventType / DomainEvent / EventEnvelope / EventRegistry
│   ├── EventSourcedAggregate / AggregateState
│   ├── EventStore / EventSourcedRepository
│   ├── StateMachine / Transition / StateTransitionResolver
│   ├── exception/                     # 事件溯源异常
│   ├── jackson/                       # 事件 JSON 编解码
│   ├── mybatis/                       # MyBatis 事件存储实现
│   └── inmemory/                      # 内存事件存储（测试用）
├── account/                           # 唯一示例领域
│   ├── Account
│   ├── events/                         # AccountEventType / AccountCreated / BalanceChanged
│   ├── AccountProjection               # 读取账户事件并更新读模型
│   ├── AccountRepository / AccountService
│   ├── persistence/                    # AccountMapper / AccountRow
│   ├── debithold/                      # DebitHold 聚合 + 状态机
│   │   └── events/                     # DebitHoldEventType / Created / Returned / Released
│   └── web/                            # 最小 HTTP 接口
├── config/                             # Spring Bean 装配
└── web/                                # 异常到 HTTP 状态的映射
```

更完整的设计、事务语义和扩展说明见 [docs/event-sourcing-design.md](docs/event-sourcing-design.md)。
