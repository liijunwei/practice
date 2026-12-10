# TODO

- [ ] **In progress: Redis key type semantics**
  - Use one keyspace for strings and hashes.
  - `SET` overwrites a key of any type.
  - `GET`, `HSET`, `HGET`, and `HGETALL` return `WRONGTYPE` on a type mismatch.
  - Rejected writes must not mutate memory or the AOF.
  - Cover direct storage, command, and AOF replay behavior.
- [ ] Add graceful server shutdown and listener lifecycle management.
- [ ] Add connection read/write deadlines and bounded request sizes.
- [ ] Add AOF rewrite/compaction and make the AOF path configurable.
- [ ] Add the next Redis command set, starting with `DEL`, `EXISTS`, and TTL.
- [ ] Support multiple field-value pairs in `HSET`.
- [ ] Implement optional `HELLO AUTH` and `HELLO SETNAME` handling.
- [ ] Split command registration from `main.go` when the command set grows.
