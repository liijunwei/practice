package main

import (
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

type commandContext struct {
	server     *server
	args       []value
	persist    bool
	connection *connectionState
}

type commandHandler func(commandContext) value

var commandHandlers = map[string]commandHandler{
	"PING":    handlePing,
	"SET":     handleSet,
	"GET":     handleGet,
	"HSET":    handleHSet,
	"HGET":    handleHGet,
	"HGETALL": handleHGetAll,
	"HELLO":   handleHello,
}

// executeCommand dispatches one command with the state of its client connection.
func (s *server) executeCommand(args []value, persist bool, connection *connectionState) value {
	if len(args) == 0 || args[0].Typ != "bulk" {
		return value{Typ: "error", Str: "ERR invalid command"}
	}

	command := strings.ToUpper(args[0].Bulk)
	handler, ok := commandHandlers[command]
	if !ok {
		return value{Typ: "error", Str: "ERR unknown command"}
	}
	return handler(commandContext{
		server:     s,
		args:       args,
		persist:    persist,
		connection: connection,
	})
}

func handlePing(ctx commandContext) value {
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

func handleSet(ctx commandContext) value {
	args := ctx.args
	if len(args) != 3 || args[1].Typ != "bulk" || args[2].Typ != "bulk" {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'set' command"}
	}

	ctx.server.writeMu.Lock()
	defer ctx.server.writeMu.Unlock()
	if err := ctx.server.persist(args, ctx.persist); err != nil {
		return value{Typ: "error", Str: "ERR persistence failed"}
	}
	ctx.server.store.set(args[1].Bulk, args[2].Bulk)
	return value{Typ: "string", Str: "OK"}
}

func handleGet(ctx commandContext) value {
	args := ctx.args
	if len(args) != 2 || args[1].Typ != "bulk" {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'get' command"}
	}

	storedValue, ok, err := ctx.server.store.get(args[1].Bulk)
	if err != nil {
		return wrongTypeReply()
	}
	if !ok {
		return value{Typ: "null"}
	}
	return value{Typ: "bulk", Bulk: storedValue}
}

func handleHSet(ctx commandContext) value {
	args := ctx.args
	if len(args) != 4 || args[1].Typ != "bulk" || args[2].Typ != "bulk" || args[3].Typ != "bulk" {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'hset' command"}
	}

	ctx.server.writeMu.Lock()
	defer ctx.server.writeMu.Unlock()
	if err := ctx.server.store.checkHash(args[1].Bulk); err != nil {
		return wrongTypeReply()
	}
	if err := ctx.server.persist(args, ctx.persist); err != nil {
		return value{Typ: "error", Str: "ERR persistence failed"}
	}
	added, err := ctx.server.store.hset(args[1].Bulk, args[2].Bulk, args[3].Bulk)
	if err != nil {
		return wrongTypeReply()
	}
	if added {
		return value{Typ: "integer", Num: 1}
	}
	return value{Typ: "integer", Num: 0}
}

func handleHGet(ctx commandContext) value {
	args := ctx.args
	if len(args) != 3 || args[1].Typ != "bulk" || args[2].Typ != "bulk" {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'hget' command"}
	}

	storedValue, ok, err := ctx.server.store.hget(args[1].Bulk, args[2].Bulk)
	if err != nil {
		return wrongTypeReply()
	}
	if !ok {
		return value{Typ: "null"}
	}
	return value{Typ: "bulk", Bulk: storedValue}
}

func handleHGetAll(ctx commandContext) value {
	args := ctx.args
	if len(args) != 2 || args[1].Typ != "bulk" {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'hgetall' command"}
	}

	storedValues, err := ctx.server.store.hgetall(args[1].Bulk)
	if err != nil {
		return wrongTypeReply()
	}
	values := make([]value, 0, len(storedValues))
	for _, storedValue := range storedValues {
		values = append(values, value{Typ: "bulk", Bulk: storedValue})
	}
	return value{Typ: "array", Array: values}
}

func handleHello(ctx commandContext) value {
	args := ctx.args
	if len(args) > 2 {
		return value{Typ: "error", Str: "ERR wrong number of arguments for 'hello' command"}
	}

	version := ctx.connection.protocolVersion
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
	ctx.connection.protocolVersion = version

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

func wrongTypeReply() value {
	return value{Typ: "error", Str: "WRONGTYPE Operation against a key holding the wrong kind of value"}
}

func (s *server) persist(args []value, persist bool) error {
	if !persist || s.aof == nil {
		return nil
	}
	return s.aof.write(args)
}
