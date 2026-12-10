package main

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultProtocolVersion = 2

// Connection state is per client because concurrent clients may negotiate different RESP versions.
type connectionState struct {
	// RESP2 is the default; HELLO 3 changes this only for the current connection.
	protocolVersion int
}

func newConnectionState() *connectionState {
	return &connectionState{protocolVersion: defaultProtocolVersion}
}

// commandContext is an immutable request snapshot; mutable dependencies are passed separately.
type commandContext struct {
	args            []value
	persist         bool
	protocolVersion int
}

type commandHandler func(*server, *connectionState, commandContext) value

var commandHandlers = map[string]commandHandler{
	"PING":         handlePing,
	"SET":          handleSet,
	"GET":          handleGet,
	"DEL":          handleDel,
	"EXISTS":       handleExists,
	"EXPIRE":       handleExpire,
	"PEXPIREAT":    handlePExpireAt,
	"TTL":          handleTTL,
	"HSET":         handleHSet,
	"HGET":         handleHGet,
	"HGETALL":      handleHGetAll,
	"HELLO":        handleHello,
	"BGREWRITEAOF": handleBGRewriteAOF,
}

// executeCommand dispatches one command with the state of its client connection.
func (s *server) executeCommand(args []value, persist bool, connection *connectionState) value {
	command, ok := parseCommand(args)
	if !ok {
		return value{Typ: "error", Str: "ERR invalid command"}
	}

	handler, ok := commandHandlers[command]
	if !ok {
		return value{Typ: "error", Str: "ERR unknown command"}
	}
	return handler(s, connection, commandContext{
		args:            args,
		persist:         persist,
		protocolVersion: connection.protocolVersion,
	})
}

func parseCommand(args []value) (string, bool) {
	if len(args) == 0 || args[0].Typ != "bulk" {
		return "", false
	}
	return strings.ToUpper(args[0].Bulk), true
}

func hasBulkArguments(args []value, count int) bool {
	if len(args) != count {
		return false
	}
	for _, arg := range args {
		if arg.Typ != "bulk" {
			return false
		}
	}
	return true
}

func handlePing(_ *server, _ *connectionState, ctx commandContext) value {
	args := ctx.args
	if len(args) > 2 {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'ping' command"}
	}
	if len(args) == 2 {
		if args[1].Typ != "bulk" {
			return value{Typ: "error", Str: "ERR invalid argument"}
		}
		return value{Typ: "bulk", Bulk: args[1].Bulk}
	}
	return value{Typ: "string", Str: "PONG"}
}

func handleSet(s *server, _ *connectionState, ctx commandContext) value {
	args := ctx.args
	if !hasBulkArguments(args, 3) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'set' command"}
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.persist(args, ctx.persist); err != nil {
		return value{Typ: "error", Str: "ERR persistence failed"}
	}
	s.store.set(args[1].Bulk, args[2].Bulk)
	return value{Typ: "string", Str: "OK"}
}

func handleGet(s *server, _ *connectionState, ctx commandContext) value {
	args := ctx.args
	if !hasBulkArguments(args, 2) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'get' command"}
	}

	storedValue, ok, err := s.store.get(args[1].Bulk)
	if err != nil {
		return wrongTypeReply()
	}
	if !ok {
		return value{Typ: "null"}
	}
	return value{Typ: "bulk", Bulk: storedValue}
}

func handleDel(s *server, _ *connectionState, ctx commandContext) value {
	if len(ctx.args) < 2 || !hasBulkArguments(ctx.args, len(ctx.args)) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'del' command"}
	}
	keys := bulkStrings(ctx.args[1:])

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	now := time.Now()
	if ctx.persist && s.store.exists(keys, now) > 0 {
		if err := s.persist(ctx.args, ctx.persist); err != nil {
			return value{Typ: "error", Str: "ERR persistence failed"}
		}
	}
	return value{Typ: "integer", Num: s.store.del(keys)}
}

func handleExists(s *server, _ *connectionState, ctx commandContext) value {
	if len(ctx.args) < 2 || !hasBulkArguments(ctx.args, len(ctx.args)) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'exists' command"}
	}
	return value{Typ: "integer", Num: s.store.exists(bulkStrings(ctx.args[1:]), time.Now())}
}

func handleTTL(s *server, _ *connectionState, ctx commandContext) value {
	if !hasBulkArguments(ctx.args, 2) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'ttl' command"}
	}

	now := time.Now()
	exists, expiresAt := s.store.ttl(ctx.args[1].Bulk, now)
	if !exists {
		return value{Typ: "integer", Num: -2}
	}
	if expiresAt.IsZero() {
		return value{Typ: "integer", Num: -1}
	}
	return value{Typ: "integer", Num: ttlSeconds(expiresAt.Sub(now))}
}

func handleExpire(s *server, _ *connectionState, ctx commandContext) value {
	if !hasBulkArguments(ctx.args, 3) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'expire' command"}
	}
	seconds, err := strconv.ParseInt(ctx.args[2].Bulk, 10, 64)
	if err != nil {
		return value{Typ: "error", Str: "ERR invalid expire time"}
	}
	now := time.Now()
	expiresAt, ok := expirationTime(now, seconds)
	if !ok {
		return value{Typ: "error", Str: "ERR invalid expire time"}
	}
	persist := bulkCommand("PEXPIREAT", ctx.args[1].Bulk, strconv.FormatInt(expiresAt.UnixMilli(), 10))
	return setKeyExpiration(s, ctx, ctx.args[1].Bulk, expiresAt, persist.Array)
}

func handlePExpireAt(s *server, _ *connectionState, ctx commandContext) value {
	if !hasBulkArguments(ctx.args, 3) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'pexpireat' command"}
	}
	milliseconds, err := strconv.ParseInt(ctx.args[2].Bulk, 10, 64)
	if err != nil {
		return value{Typ: "error", Str: "ERR invalid expire time"}
	}
	expiresAt := time.UnixMilli(milliseconds)
	return setKeyExpiration(s, ctx, ctx.args[1].Bulk, expiresAt, ctx.args)
}

func setKeyExpiration(s *server, ctx commandContext, key string, expiresAt time.Time, persistCommand []value) value {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	now := time.Now()
	exists, _ := s.store.ttl(key, now)
	if !exists {
		return value{Typ: "integer"}
	}
	if ctx.persist {
		if err := s.persist(persistCommand, true); err != nil {
			return value{Typ: "error", Str: "ERR persistence failed"}
		}
	}
	s.store.expireAt(key, expiresAt, now)
	return value{Typ: "integer", Num: 1}
}

func expirationTime(now time.Time, seconds int64) (time.Time, bool) {
	if seconds <= 0 {
		return now, true
	}
	if seconds > math.MaxInt64/int64(time.Second) {
		return time.Time{}, false
	}
	return now.Add(time.Duration(seconds) * time.Second), true
}

func ttlSeconds(remaining time.Duration) int64 {
	if remaining <= 0 {
		return 0
	}
	seconds := remaining / time.Second
	if remaining%time.Second >= 500*time.Millisecond {
		seconds++
	}
	return int64(seconds)
}

func handleHSet(s *server, _ *connectionState, ctx commandContext) value {
	args := ctx.args
	if !hasBulkArguments(args, 4) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'hset' command"}
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.store.checkHash(args[1].Bulk); err != nil {
		return wrongTypeReply()
	}
	if err := s.persist(args, ctx.persist); err != nil {
		return value{Typ: "error", Str: "ERR persistence failed"}
	}
	added, err := s.store.hset(args[1].Bulk, args[2].Bulk, args[3].Bulk)
	if err != nil {
		return wrongTypeReply()
	}
	if added {
		return value{Typ: "integer", Num: 1}
	}
	return value{Typ: "integer", Num: 0}
}

func handleHGet(s *server, _ *connectionState, ctx commandContext) value {
	args := ctx.args
	if !hasBulkArguments(args, 3) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'hget' command"}
	}

	storedValue, ok, err := s.store.hget(args[1].Bulk, args[2].Bulk)
	if err != nil {
		return wrongTypeReply()
	}
	if !ok {
		return value{Typ: "null"}
	}
	return value{Typ: "bulk", Bulk: storedValue}
}

func handleHGetAll(s *server, _ *connectionState, ctx commandContext) value {
	args := ctx.args
	if !hasBulkArguments(args, 2) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'hgetall' command"}
	}

	storedValues, err := s.store.hgetall(args[1].Bulk)
	if err != nil {
		return wrongTypeReply()
	}
	return bulkArrayReply(storedValues)
}

func handleBGRewriteAOF(s *server, _ *connectionState, ctx commandContext) value {
	if !hasBulkArguments(ctx.args, 1) {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'bgrewriteaof' command"}
	}
	if s.aof == nil {
		return value{Typ: "error", Str: "ERR persistence disabled"}
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.aof.rewrite(buildAOFCommands(s.store.snapshot(time.Now()))); err != nil {
		return value{Typ: "error", Str: "ERR AOF rewrite failed"}
	}
	return value{Typ: "string", Str: "OK"}
}

func buildAOFCommands(snapshot storeSnapshot) []value {
	stringKeys := make([]string, 0, len(snapshot.stringValues))
	for key := range snapshot.stringValues {
		stringKeys = append(stringKeys, key)
	}
	sort.Strings(stringKeys)

	hashKeys := make([]string, 0, len(snapshot.hashes))
	for key := range snapshot.hashes {
		hashKeys = append(hashKeys, key)
	}
	sort.Strings(hashKeys)

	commands := make([]value, 0, len(stringKeys)+len(hashKeys))
	for _, key := range stringKeys {
		commands = append(commands, bulkCommand("SET", key, snapshot.stringValues[key]))
	}
	for _, hash := range hashKeys {
		fields := make([]string, 0, len(snapshot.hashes[hash]))
		for field := range snapshot.hashes[hash] {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		for _, field := range fields {
			commands = append(commands, bulkCommand("HSET", hash, field, snapshot.hashes[hash][field]))
		}
	}
	expirationKeys := make([]string, 0, len(snapshot.expirations))
	for key := range snapshot.expirations {
		expirationKeys = append(expirationKeys, key)
	}
	sort.Strings(expirationKeys)
	for _, key := range expirationKeys {
		commands = append(commands, bulkCommand(
			"PEXPIREAT",
			key,
			strconv.FormatInt(snapshot.expirations[key].UnixMilli(), 10),
		))
	}
	return commands
}

func bulkCommand(args ...string) value {
	items := make([]value, 0, len(args))
	for _, arg := range args {
		items = append(items, value{Typ: "bulk", Bulk: arg})
	}
	return value{Typ: "array", Array: items}
}

func bulkStrings(values []value) []string {
	items := make([]string, 0, len(values))
	for _, item := range values {
		items = append(items, item.Bulk)
	}
	return items
}

func handleHello(_ *server, connection *connectionState, ctx commandContext) value {
	args := ctx.args
	if len(args) > 2 {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'hello' command"}
	}

	version := ctx.protocolVersion
	if len(args) == 2 {
		if args[1].Typ != "bulk" {
			return value{Typ: "error", Str: "ERR invalid protocol version"}
		}
		parsed, err := strconv.Atoi(args[1].Bulk)
		if err != nil || (parsed != 2 && parsed != 3) {
			return value{Typ: "error", Str: "NOPROTO unsupported protocol version"}
		}
		version = parsed
	}
	// Mutate only after validation so a failed HELLO leaves negotiation unchanged.
	connection.protocolVersion = version

	return helloReply(version)
}

func helloReply(version int) value {
	fields := []value{
		{Typ: "bulk", Bulk: "server"},
		{Typ: "bulk", Bulk: "redis-server-demo"},
		{Typ: "bulk", Bulk: "version"},
		{Typ: "bulk", Bulk: "0.1.0"},
		{Typ: "bulk", Bulk: "proto"},
		{Typ: "integer", Num: int64(version)},
		{Typ: "bulk", Bulk: "id"},
		{Typ: "integer", Num: 1},
		{Typ: "bulk", Bulk: "mode"},
		{Typ: "bulk", Bulk: "standalone"},
		{Typ: "bulk", Bulk: "role"},
		{Typ: "bulk", Bulk: "master"},
		{Typ: "bulk", Bulk: "modules"},
		{Typ: "array", Array: []value{}},
	}
	if version == 3 {
		return value{Typ: "map", Array: fields}
	}
	return value{Typ: "array", Array: fields}
}

func bulkArrayReply(values []string) value {
	items := make([]value, 0, len(values))
	for _, item := range values {
		items = append(items, value{Typ: "bulk", Bulk: item})
	}
	return value{Typ: "array", Array: items}
}

func wrongTypeReply() value {
	return value{Typ: "error", Str: "WRONGTYPE Operation against a key holding the wrong kind of value"}
}

func (s *server) persist(args []value, persist bool) error {
	if !persist || s.aof == nil {
		return nil
	}
	return s.aof.write(args)
}
