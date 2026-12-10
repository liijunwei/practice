package main

import (
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAOFPersistsAndReplaysCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database.aof")

	first, err := newAOF(path)
	require.NoError(t, err)
	s1 := newServer("", 0)
	s1.aof = first
	assert.Equal(t, value{Typ: "string", Str: "OK"}, executeTestCommand(s1, bulkValues("SET", "admin", "ahmed"), true))
	assert.Equal(t, value{Typ: "integer", Num: 1}, executeTestCommand(s1, bulkValues("HSET", "users", "u1", "Ahmed"), true))
	require.NoError(t, first.close())

	second, err := newAOF(path)
	require.NoError(t, err)
	defer second.close()

	s2 := newServer("", 0)
	require.NoError(t, second.read(s2.applyRequest))
	assert.Equal(t, value{Typ: "bulk", Bulk: "ahmed"}, executeTestCommand(s2, bulkValues("GET", "admin"), false))
	assert.Equal(t, value{Typ: "bulk", Bulk: "Ahmed"}, executeTestCommand(s2, bulkValues("HGET", "users", "u1"), false))
}

func TestAOFPersistFailureDoesNotChangeMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database.aof")
	aof, err := newAOF(path)
	require.NoError(t, err)
	require.NoError(t, aof.close())

	s := newServer("", 0)
	s.aof = aof
	reply := executeTestCommand(s, bulkValues("SET", "admin", "ahmed"), true)

	assert.Equal(t, "error", reply.Typ)
	assert.Equal(t, value{Typ: "null"}, executeTestCommand(s, bulkValues("GET", "admin"), false))
}

func TestAOFReplaysTypeOverwriteAndSkipsRejectedWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database.aof")
	aof, err := newAOF(path)
	require.NoError(t, err)

	s1 := newServer("", 0)
	s1.aof = aof
	assert.Equal(t, value{Typ: "integer", Num: 1}, executeTestCommand(s1, bulkValues("HSET", "shared", "field", "value"), true))
	assert.Equal(t, value{Typ: "string", Str: "OK"}, executeTestCommand(s1, bulkValues("SET", "shared", "text"), true))
	assert.Equal(t, wrongTypeReply(), executeTestCommand(s1, bulkValues("HSET", "shared", "ignored", "value"), true))
	require.NoError(t, aof.close())

	replayed, err := newAOF(path)
	require.NoError(t, err)
	defer replayed.close()
	s2 := newServer("", 0)
	require.NoError(t, replayed.read(s2.applyRequest))
	assert.Equal(t, value{Typ: "bulk", Bulk: "text"}, executeTestCommand(s2, bulkValues("GET", "shared"), false))
	assert.Equal(t, wrongTypeReply(), executeTestCommand(s2, bulkValues("HGETALL", "shared"), false))
}

func TestConcurrentWritesMatchAOFReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database.aof")
	aof, err := newAOF(path)
	require.NoError(t, err)

	s1 := newServer("", 0)
	s1.aof = aof
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(value int) {
			defer wg.Done()
			executeTestCommand(s1, bulkValues("SET", "counter", strconv.Itoa(value)), true)
		}(i)
	}
	wg.Wait()
	require.NoError(t, aof.close())

	replayed, err := newAOF(path)
	require.NoError(t, err)
	defer replayed.close()
	s2 := newServer("", 0)
	require.NoError(t, replayed.read(s2.applyRequest))

	memoryValue := executeTestCommand(s1, bulkValues("GET", "counter"), false)
	replayedValue := executeTestCommand(s2, bulkValues("GET", "counter"), false)
	assert.Equal(t, memoryValue, replayedValue)
}

func TestValidateReplayRequest(t *testing.T) {
	command, err := validateReplayRequest(value{Typ: "array", Array: bulkValues("set", "key", "value")})
	require.NoError(t, err)
	assert.Equal(t, "SET", command)

	_, err = validateReplayRequest(value{Typ: "array", Array: bulkValues("GET", "key")})
	require.Error(t, err)

	_, err = validateReplayRequest(value{Typ: "array"})
	require.Error(t, err)
}
