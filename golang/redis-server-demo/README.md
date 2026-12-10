# Redis server demo

A small Redis-compatible server built while following
https://www.build-redis-from-scratch.dev/en/introduction.

It currently supports `PING [message]`, `SET key value`, `GET key`,
`HSET hash field value`, `HGET hash field`, and `HGETALL hash`. Data is kept in
memory and is lost when the server stops.

```sh
make run
redis-cli -p 6378 PING
redis-cli -p 6378 SET admin ahmed
redis-cli -p 6378 GET admin
```

### Redis serialization protocol (RESP)

https://redis.io/docs/latest/develop/reference/protocol-spec/
