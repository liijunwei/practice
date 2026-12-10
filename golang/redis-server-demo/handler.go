package main

import (
	"sort"
	"strconv"
	"strings"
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
	if err := s.aof.rewrite(buildAOFCommands(s.store.snapshot())); err != nil {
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
	return commands
}

func bulkCommand(args ...string) value {
	items := make([]value, 0, len(args))
	for _, arg := range args {
		items = append(items, value{Typ: "bulk", Bulk: arg})
	}
	return value{Typ: "array", Array: items}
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
