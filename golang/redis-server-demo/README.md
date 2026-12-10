# Redis server demo

A small Redis-compatible server built while following
https://www.build-redis-from-scratch.dev/en/introduction.

It currently supports `PING [message]`, `SET key value`, `GET key`,
`HSET hash field value`, `HGET hash field`, and `HGETALL hash`. Successful
writes are stored in `database.aof` and replayed when the server starts again.

```sh
make run
redis-cli -p 6378 PING
redis-cli -p 6378 SET admin ahmed
redis-cli -p 6378 GET admin
redis-cli -p 6378 HSET users u1 Ahmed
redis-cli -p 6378 HGETALL users
```

Delete `database.aof` to reset the in-memory data on the next restart.

### Redis serialization protocol (RESP)

https://redis.io/docs/latest/develop/reference/protocol-spec/
