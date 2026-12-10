# Redis server demo

A small Redis-compatible server built while following
https://www.build-redis-from-scratch.dev/en/introduction.

It currently supports `PING [message]`, `SET key value`, `GET key`,
`DEL key [key ...]`, `EXISTS key [key ...]`, `EXPIRE key seconds`,
`PEXPIREAT key milliseconds`, `TTL key`, `HSET hash field value`,
`HGET hash field`, `HGETALL hash`, and `BGREWRITEAOF`. Successful writes are
stored in `database.aof` and replayed when the server starts again.

```sh
make run
redis-cli -p 6378 PING
redis-cli -p 6378 SET admin ahmed
redis-cli -p 6378 GET admin
redis-cli -p 6378 EXPIRE admin 60
redis-cli -p 6378 TTL admin
redis-cli -p 6378 HSET users u1 Ahmed
redis-cli -p 6378 HGETALL users
redis-cli -p 6378 BGREWRITEAOF
```

Choose a different AOF path with `-aof`:

```sh
go run . -aof /tmp/redis-server-demo.aof
```

Pass an empty path to disable persistence:

```sh
go run . -aof ""
```

`BGREWRITEAOF` synchronously rewrites the file as the minimum set of
`SET`/`HSET`/`PEXPIREAT` commands needed to reconstruct the current data,
including absolute expirations.

### Redis serialization protocol (RESP)

https://redis.io/docs/latest/develop/reference/protocol-spec/

The RESP reader and writer support every RESP2 and RESP3 data type, attributes,
streamed strings, streamed arrays/sets/maps, pipelining, and inline commands
with quoted and escaped arguments. Connections can negotiate RESP2 or RESP3
with `HELLO 2` / `HELLO 3`.

Protocol behavior is covered by property-based tests using Go's `testing/quick`
plus fuzz tests:

```sh
go test ./...
go test -fuzz=FuzzRESPDecoder -fuzztime=5s
go test -fuzz=FuzzRESPInlineCommand -fuzztime=3s
```
