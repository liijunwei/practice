# Redis server demo (Java)

这是 Go 版本 `redis-server-demo` 的 Java 27 移植。项目使用
`sealed interface + record + pattern switch` 表示 RESP 的互斥类型，
不依赖 Spring、Jackson 或其他运行时框架。

## 运行

需要 Maven 和 Java 27。构建前请确认 `mvn -version` 显示 Java 27：

```sh
mvn test
mvn package
java -jar target/redis-server-demo-0.1.0.jar
```

服务默认监听 `localhost:6378`，并把成功的写命令写入 `database.aof`：

```sh
redis-cli -p 6378 PING
redis-cli -p 6378 SET admin ahmed
redis-cli -p 6378 GET admin
redis-cli -p 6378 HSET users u1 Ahmed
redis-cli -p 6378 HGETALL users
redis-cli -p 6378 EXPIRE admin 60
redis-cli -p 6378 TTL admin
redis-cli -p 6378 BGREWRITEAOF
```

使用空路径关闭持久化：

```sh
java -jar target/redis-server-demo-0.1.0.jar -aof ""
```

也可以通过 `--aof /tmp/database.aof` 或 `--aof=/tmp/database.aof`
指定其他路径。

如果本机默认 `java` 不是 27，需要把 `JAVA_HOME` 和 `PATH` 指向 Java 27
后再运行 Maven 和 JAR。

## 支持范围

- 命令：`PING`、`SET`、`GET`、`DEL`、`EXISTS`、`EXPIRE`、
  `PEXPIREAT`、`TTL`、`HSET`、`HGET`、`HGETALL`、`HELLO`、
  `BGREWRITEAOF`
- RESP2 和 RESP3 全部数据类型、属性、流式字符串、流式聚合类型
- 多批量请求、内联命令、带引号和转义的参数、流水线
- 字符串/哈希类型检查，以及 `WRONGTYPE` 回复
- 进程重启后的 AOF 回放，以及同步、原子的 AOF 重写

协议字符串按 ISO-8859-1 一字节一字符映射，因此 SET/GET 可以逐字节
保留任意二进制载荷，而不会引入 UTF-8 替换字符。所有 RESP 值、属性和
聚合内容都由不可变 `record` 配合防御性拷贝表示。

数据库使用 `AtomicReference<ImmutableState>` 发布完整快照：读取不加锁，
写入通过 compare-and-set 安装新状态。过期键在逻辑上立即不可见；当前只在
键被再次访问或覆盖时释放其物理条目。

## 测试

```sh
mvn test
```

测试覆盖协议解析与编码、RESP3 协商、命令语义、并发 AOF 写入、AOF
重写与回放、TCP 流水线以及服务关闭。`jqwik` property-based tests 会随机
生成嵌套 RESP 值、内联命令参数、SET/HGET 操作和 AOF 写入序列，并检查
编码往返、最终值以及不可变快照隔离等性质。

