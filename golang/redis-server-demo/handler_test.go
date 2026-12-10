package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseCommand(t *testing.T) {
	command, ok := parseCommand(bulkValues("sEt", "key", "value"))
	assert.True(t, ok)
	assert.Equal(t, "SET", command)

	_, ok = parseCommand(nil)
	assert.False(t, ok)

	_, ok = parseCommand([]value{{Typ: "string", Str: "PING"}})
	assert.False(t, ok)
}

func TestHasBulkArguments(t *testing.T) {
	assert.True(t, hasBulkArguments(bulkValues("SET", "key", "value"), 3))
	assert.False(t, hasBulkArguments(bulkValues("SET", "key"), 3))
	assert.False(t, hasBulkArguments([]value{
		{Typ: "bulk", Bulk: "SET"},
		{Typ: "string", Str: "key"},
	}, 2))
}

func TestHelloReplyUsesProtocolShape(t *testing.T) {
	resp2 := helloReply(2)
	assert.Equal(t, "array", resp2.Typ)
	assert.Contains(t, resp2.Array, value{Typ: "integer", Num: 2})

	resp3 := helloReply(3)
	assert.Equal(t, "map", resp3.Typ)
	assert.Contains(t, resp3.Array, value{Typ: "integer", Num: 3})
}

func TestBulkArrayReply(t *testing.T) {
	reply := bulkArrayReply([]string{"field", "value"})

	assert.Equal(t, value{Typ: "array", Array: []value{
		{Typ: "bulk", Bulk: "field"},
		{Typ: "bulk", Bulk: "value"},
	}}, reply)
}

func TestFailedHelloDoesNotChangeConnection(t *testing.T) {
	s := newServer("", 0)
	connection := newConnectionState()

	reply := s.executeCommand(bulkValues("HELLO", "4"), false, connection)

	require.Equal(t, "error", reply.Typ)
	assert.Equal(t, defaultProtocolVersion, connection.protocolVersion)
}

func TestBuildAOFCommandsIsDeterministic(t *testing.T) {
	commands := buildAOFCommands(storeSnapshot{
		stringValues: map[string]string{"z": "last", "a": "first"},
		hashes: map[string]map[string]string{
			"hash": {"b": "2", "a": "1"},
		},
	})

	assert.Equal(t, []value{
		bulkCommand("SET", "a", "first"),
		bulkCommand("SET", "z", "last"),
		bulkCommand("HSET", "hash", "a", "1"),
		bulkCommand("HSET", "hash", "b", "2"),
	}, commands)
}

func TestBGRewriteAOFRequiresPersistence(t *testing.T) {
	s := newServer("", 0)

	reply := executeTestCommand(s, bulkValues("BGREWRITEAOF"), false)

	assert.Equal(t, value{Typ: "error", Str: "ERR persistence disabled"}, reply)
}

func TestDelExistsAndTTLCommands(t *testing.T) {
	s := newServer("", 0)
	assert.Equal(t, value{Typ: "string", Str: "OK"}, executeTestCommand(s, bulkValues("SET", "key", "value"), false))

	assert.Equal(t, value{Typ: "integer", Num: 2}, executeTestCommand(s, bulkValues("EXISTS", "key", "missing", "key"), false))
	assert.Equal(t, value{Typ: "integer", Num: -1}, executeTestCommand(s, bulkValues("TTL", "key"), false))
	assert.Equal(t, value{Typ: "integer", Num: 1}, executeTestCommand(s, bulkValues("EXPIRE", "key", "10"), false))

	ttl := executeTestCommand(s, bulkValues("TTL", "key"), false)
	assert.Equal(t, "integer", ttl.Typ)
	assert.GreaterOrEqual(t, ttl.Num, int64(9))
	assert.LessOrEqual(t, ttl.Num, int64(10))

	assert.Equal(t, value{Typ: "integer", Num: 1}, executeTestCommand(s, bulkValues("DEL", "key", "key"), false))
	assert.Equal(t, value{Typ: "integer", Num: -2}, executeTestCommand(s, bulkValues("TTL", "key"), false))
	assert.Equal(t, value{Typ: "integer", Num: 0}, executeTestCommand(s, bulkValues("EXISTS", "key"), false))
}

func TestExpireInPastDeletesKey(t *testing.T) {
	s := newServer("", 0)
	executeTestCommand(s, bulkValues("HSET", "hash", "field", "value"), false)

	assert.Equal(t, value{Typ: "integer", Num: 1}, executeTestCommand(s, bulkValues("EXPIRE", "hash", "-1"), false))
	assert.Equal(t, value{Typ: "integer", Num: -2}, executeTestCommand(s, bulkValues("TTL", "hash"), false))
	assert.Equal(t, value{Typ: "integer", Num: 0}, executeTestCommand(s, bulkValues("EXISTS", "hash"), false))
}

func TestPExpireAtSupportsAbsoluteExpiry(t *testing.T) {
	s := newServer("", 0)
	executeTestCommand(s, bulkValues("SET", "key", "value"), false)
	future := time.Now().Add(10 * time.Second).UnixMilli()

	assert.Equal(t, value{Typ: "integer", Num: 1}, executeTestCommand(s, bulkValues(
		"PEXPIREAT",
		"key",
		strconv.FormatInt(future, 10),
	), false))
	ttl := executeTestCommand(s, bulkValues("TTL", "key"), false)
	assert.GreaterOrEqual(t, ttl.Num, int64(9))
}

func TestExpirationTimeRejectsOverflow(t *testing.T) {
	_, ok := expirationTime(time.Now(), int64(^uint64(0)>>1))
	assert.False(t, ok)
}

func TestTTLSecondsRoundsLikeRedis(t *testing.T) {
	assert.Equal(t, int64(1), ttlSeconds(1490*time.Millisecond))
	assert.Equal(t, int64(60), ttlSeconds(60*time.Second-1))
	assert.Equal(t, int64(0), ttlSeconds(400*time.Millisecond))
}
