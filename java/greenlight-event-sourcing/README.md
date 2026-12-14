# greenlight-event-sourcing (Java)

这是 Go 项目 `greenlight`（《Let's Go Further》练习项目）的 Java 移植版。项目保留了两条主线：

- **greenlight HTTP API**：movies、users、激活、登录令牌、权限、BCrypt 密码、分页过滤、CORS、限流。
- **Event Sourcing 核心**：框架无关的聚合/事件/事件存储/投影设计，以及原项目中的 `account` / `debit_hold` 示例领域。

事件溯源部分是本次移植的重点，详细设计见 [docs/event-sourcing-design.md](docs/event-sourcing-design.md)。

## 技术栈

- Java 17
- Spring Boot 3.5（只用于 Web、JDBC 和事务适配；`eventsourcing` 核心包不依赖 Spring）
- Spring JDBC + PostgreSQL 17
- Flyway
- JUnit 5 + MockMvc + Testcontainers

## 快速开始

```sh
docker compose up -d
mvn spring-boot:run
```

Compose 默认使用 `postgres:17`；如果本机已有其他版本或无法拉取 17，可以在项目根目录的 `.env` 中覆盖，例如：

```sh
POSTGRES_IMAGE=postgres:15
```

健康检查：

```sh
curl -s http://localhost:4000/v1/healthcheck | jq
```

也可以先构建再运行：

```sh
mvn package
java -jar target/greenlight-event-sourcing-0.1.0.jar
```

默认数据库连接为 `jdbc:postgresql://localhost:55432/greenlight`，用户名 `greenlight`，密码 `123`。Flyway 会在启动时创建全部表并初始化 `movies:read`、`movies:write` 权限。

## 注册、激活、登录

默认关闭真实邮件发送，注册响应会直接返回 `activation_token`（与 Go 版 `ENABLE_SEND_EMAIL != 1` 的行为一致）。

```sh
# 1. 注册（新用户自动获得 movies:read）
curl -s -X POST http://localhost:4000/v1/users \
  -H 'Content-Type: application/json' \
  -d '{"name":"Demo User","email":"demo@example.com","password":"pa55word"}' | jq

# 2. 用响应中的 activation_token 激活
curl -s -X PUT http://localhost:4000/v1/users/activated \
  -H 'Content-Type: application/json' \
  -d '{"token":"<activation_token>"}' | jq

# 3. 登录，拿到 authentication_token
curl -s -X POST http://localhost:4000/v1/tokens/authentication \
  -H 'Content-Type: application/json' \
  -d '{"email":"demo@example.com","password":"pa55word"}' | jq
```

写操作需要 `movies:write`。示例项目给了 `movies:read`，可以用 SQL 给演示用户补权限：

```sh
docker compose exec -T postgres psql -U greenlight -d greenlight -c \
  "INSERT INTO user_permissions (user_id, permission_id)
   SELECT u.id, p.id FROM users u, permissions p
   WHERE u.email = 'demo@example.com' AND p.code = 'movies:write'
   ON CONFLICT DO NOTHING;"
```

然后创建电影：

```sh
curl -s -X POST http://localhost:4000/v1/movies \
  -H 'Authorization: Bearer <authentication_token>' \
  -H 'Content-Type: application/json' \
  -d '{"title":"The Matrix","year":1999,"runtime":136,"genres":["sci-fi","action"]}' | jq
```

## HTTP 接口

| 方法 | 路径 | 权限 | 说明 |
| --- | --- | --- | --- |
| GET | `/v1/healthcheck` | 公开 | 环境与版本信息 |
| POST | `/v1/users` | 公开 | 注册用户，返回激活令牌（邮件关闭时） |
| PUT | `/v1/users/activated` | 公开 | 用激活令牌激活账号 |
| POST | `/v1/tokens/authentication` | 公开 | 邮箱密码换取 24 小时认证令牌 |
| GET | `/v1/movies` | `movies:read` | 列表；支持 `title`、`genres`、`page`、`page_size`、`sort` |
| GET | `/v1/movies/{id}` | `movies:read` | 单个电影 |
| POST | `/v1/movies` | `movies:write` | 创建电影 |
| PUT | `/v1/movies/{id}` | `movies:write` | 更新电影（基于 version 乐观并发） |
| DELETE | `/v1/movies/{id}` | `movies:write` | 删除电影 |

事件溯源示例接口（与 Go 示例对应的 `/api/account`、`/api/debit-hold`）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/account` | 创建账户；默认初始余额 10000，也接受 `{"initial_balance":"100"}` |
| GET | `/api/account?id={uuid}` | 通过 accounts 投影读取账户 |
| POST | `/api/debit-hold` | `{"account_id":"...","amount":"30"}`，跨两个聚合一笔事务 |
| GET | `/api/debit-hold?id={uuid}` | 重放 debit_hold 事件并返回当前状态 |

示例：

```sh
ACCOUNT=$(curl -s -X POST http://localhost:4000/api/account \
  -H 'Content-Type: application/json' \
  -d '{"initial_balance":"100"}' | jq -r .id)

curl -s -X POST http://localhost:4000/api/debit-hold \
  -H 'Content-Type: application/json' \
  -d "{\"account_id\":\"$ACCOUNT\",\"amount\":\"30\"}" | jq

curl -s "http://localhost:4000/api/account?id=$ACCOUNT" | jq
```

查看事件流：

```sh
docker compose exec -T postgres psql -U greenlight -d greenlight -c \
  "SELECT aggregate_type, aggregate_id, version, parent_id, event_type, payload,
          created_at
   FROM events
   ORDER BY created_at;"
```

## Event Sourcing 一览

核心包是 `dev.example.greenlight.eventsourcing`，不依赖 Spring：

| 概念 | 类 | 职责 |
| --- | --- | --- |
| 事件类型 | `EventType` | 持久化的稳定名称，如 `account.created` |
| 领域事件 | `DomainEvent` | 不可变事实，实现类是 record |
| 事件信封 | `EventEnvelope` | 领域事件 + aggregateId/version/parentId/createdAt |
| 事件注册表 | `EventRegistry` | 持久化名称 → Java 事件类，显式白名单 |
| 聚合根 | `AggregateRoot` | 唯一的状态变更入口 `apply`，以及 `emit` |
| 状态机 | `StateMachine` / `Transition` / `StateMachines` | 校验某个状态下事件是否合法 |
| 事件存储 | `EventStore` / `JdbcEventStore` / `InMemoryEventStore` | 按聚合流读取、原子追加 |
| 聚合仓储 | `AggregateRepository` | 加载（投影或重放）、保存（事件 + 投影） |
| 事务边界 | `TransactionRunner` / `SpringTransactionRunner` | 把事件追加和投影更新放进同一事务 |
| 投影 | `AggregateLoader` / `AggregateSaver` | 账户的可查询读模型；debit_hold 没有投影，直接重放 |

一次保存的路径：

```text
command
  -> aggregate.emit(event)            // 只改内存状态，记录 pending change
  -> repository.save(aggregate)
       -> transaction {
            eventStore.append(events)  // INSERT INTO events
            projection.save(aggregate) // INSERT ... ON CONFLICT account projection
          }
       -> afterCommit: clear pending changes
```

关键保证：

- **事件是唯一事实来源**，投影可以随时通过重放事件重建。
- `(aggregate_id, version)` 是 `events` 表主键，也是乐观并发控制；并发写同一版本时只有一方能成功。
- 事件的 `payload` 只存领域字段，`parent_id`、`version`、`created_at` 等由基础设施提供。
- 聚合的实时 `emit` 与历史重放走同一个 `apply` 方法，避免两套状态计算逻辑。
- 采用**保存成功后才清空 pending changes**，并借助事务同步在最终提交后清理；这样跨聚合事务回滚后不会丢失待提交事件。
- `account` 使用 `SELECT ... FOR UPDATE` 锁定投影行，`debit_hold` 与账户余额变更在同一个事务内完成，避免透支和半写入。

更完整的模型、事务语义、扩展方式和 Go/Java 对照表见 [docs/event-sourcing-design.md](docs/event-sourcing-design.md)。

## 与 Go 版本的主要差异

1. **事件模型**：Go 用内嵌 `BaseEvent` 让事件自带元数据；Java 用 record 表示纯领域事件，元数据放在 `EventEnvelope` 中，仅 `payload` 序列化进 `payload` 列。
2. **事件注册**：Go 的 `Account` 没有覆盖 `GetTransitions()`，其注册表实际为空；Java 显式注册全部事件类，`account` 也可以从事件流重放。
3. **待提交事件清理**：Go 保存后不会清空 `changes`；Java 在事务提交后清理，并支持跨聚合事务回滚后重试。
4. **事件存储建表**：Go 在构造 Repository 时执行 `CREATE TABLE IF NOT EXISTS`；Java 统一交给 Flyway。`parent_id` 允许为 NULL，`accounts` 金额列使用无固定标度的 `NUMERIC`，避免读取时出现 32 位尾随 0。
5. **示例应用入口**：Go 的 account/debit-hold 示例是独立进程（端口 3000）；Java 版合并到同一个 Spring Boot 应用的 `/api/**` 下，共用数据库和 `events` 表。
6. **业务修正**：Go 的余额判断用 `Cmp(...) <= 0`，余额恰好等于扣款金额时也失败；Java 改为 `< 0`，允许恰好用完可用余额。
7. **greenlight API**：电影列表的过滤/分页/排序在 Go 中仍是 TODO，Java 已实现；电影详情响应键从 Go 的 `movies` 修正为 `movie`；`year`、`runtime` 返回数字而非字符串；CORS 响应头修正为 `Access-Control-Allow-Methods`；未知邮箱登录返回 401 而不是 404；删除不存在的电影返回 404；内部错误返回 500 而不是带堆栈的 503。
8. **未移植部分**：按本次需求，SSE 的 `/v1/dbstat` 没有移植；Go 的 expvar 指标接口 `/debug/vars` 也未移植。SSE 之外的主 API 和事件溯源能力均已实现。
9. **认证实现**：Go 使用中间件链；Java 用 `AuthenticationInterceptor` + `PermissionInterceptor`（注解 `@RequirePermission`），但令牌格式、SHA-256 存储、BCrypt cost 12、权限语义保持一致。

## 测试

```sh
mvn test
```

- 单元测试不依赖数据库，覆盖聚合、事件重放、乐观并发、状态机、事件注册表、令牌、校验和限流。
- 集成测试使用 Testcontainers 启动 PostgreSQL，覆盖事件存储、投影、跨聚合事务，以及完整 HTTP 流程。
- 没有 Docker 时，集成测试会被跳过（`@Testcontainers(disabledWithoutDocker = true)`），其余测试仍会运行。

本机使用 Colima 时，Testcontainers 不一定能自动读取 Docker context，可以这样运行：

```sh
export DOCKER_HOST=unix://$HOME/.colima/default/docker.sock
mvn test
```

如果无法拉取默认的 `postgres:17`，可以指定本地镜像：

```sh
TEST_POSTGRES_IMAGE=postgres:15 mvn test
```

如果 Ryuk 容器因网络受限无法启动，可在本机调试时设置 `TESTCONTAINERS_RYUK_DISABLED=true`。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `GREENLIGHT_PORT` | `4000` | HTTP 端口 |
| `GREENLIGHT_DB_URL` | `jdbc:postgresql://localhost:55432/greenlight` | JDBC URL |
| `GREENLIGHT_DB_USERNAME` | `greenlight` | 数据库用户 |
| `GREENLIGHT_DB_PASSWORD` | `123` | 数据库密码 |
| `GREENLIGHT_ENV` | `development` | healthcheck 中的环境名 |
| `GREENLIGHT_LIMITER_ENABLED` | `true` | 是否启用按 IP 限流 |
| `GREENLIGHT_LIMITER_RPS` | `2` | 每秒补充令牌数 |
| `GREENLIGHT_LIMITER_BURST` | `4` | 初始突发容量 |
| `GREENLIGHT_CORS_TRUSTED_ORIGINS` | `http://localhost:9000,http://localhost:9001` | 逗号分隔的可信来源 |
| `GREENLIGHT_MAIL_ENABLED` | `false` | true 时使用 SMTP 发送激活邮件；false 时注册响应返回令牌 |
| `GREENLIGHT_MAIL_SENDER` | `greenlight-admin@example.com` | 发件人 |
| `GREENLIGHT_SMTP_HOST` / `PORT` / `USERNAME` / `PASSWORD` | mailtrap 示例值 | SMTP 配置 |

## 项目结构

```text
src/main/java/dev/example/greenlight/
├── eventsourcing/                 # 框架无关的事件溯源核心
│   ├── example/account/           # Account 聚合 + 事件 + 投影
│   ├── example/debithold/         # DebitHold 聚合 + 状态机
│   ├── inmemory/                  # 内存事件存储（测试/演示）
│   ├── jackson/                   # 事件 payload JSON 编解码
│   ├── jdbc/                      # PostgreSQL 事件存储
│   └── spring/                    # Spring 事务适配
├── movies/                        # movies CRUD、过滤、分页
├── users/                         # 注册、激活、密码哈希
├── tokens/                        # 激活令牌和认证令牌
├── permissions/                   # 权限表与 @RequirePermission
├── auth/                          # 认证/授权拦截器
├── web/                           # 异常映射、CORS、限流、healthcheck
├── mail/                          # 日志 mailer / SMTP mailer
└── config/                        # Bean 装配与配置属性
src/main/resources/db/migration/   # V1 event sourcing / V2 greenlight
scripts/seed.sql                   # 示例电影数据
```

## 阶段提交

实现按阶段拆分提交：

1. `feat: add framework-free event sourcing core in Java`
2. `feat: persist events in PostgreSQL and port account example`
3. `feat: port greenlight REST API to Spring Boot`
4. 文档、Docker Compose、Makefile 与最终验证
