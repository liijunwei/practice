package main

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleConnectionCommands(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	done := make(chan error, 1)
	go func() {
		done <- newServer("", 0).handleConnection(serverConn)
	}()

	client := bufio.NewReader(clientConn)
	assert.Equal(t, "+PONG\r\n", roundTrip(t, clientConn, client, "PING"))
	assert.Equal(t, "$5\r\nhello\r\n", roundTrip(t, clientConn, client, "PING", "hello"))
	assert.Equal(t, "+OK\r\n", roundTrip(t, clientConn, client, "SET", "admin", "ahmed"))
	assert.Equal(t, "$5\r\nahmed\r\n", roundTrip(t, clientConn, client, "GET", "admin"))
	assert.Equal(t, "$-1\r\n", roundTrip(t, clientConn, client, "GET", "missing"))
	assert.Equal(t, "-ERR unknown command\r\n", roundTrip(t, clientConn, client, "UNKNOWN"))

	require.NoError(t, clientConn.Close())
	require.NoError(t, <-done)
}

func TestHandleHashCommands(t *testing.T) {
	s := newServer("", 0)

	assert.Equal(t, value{Typ: "integer", Num: 1}, s.handleCommand(bulkValues("HSET", "users", "u1", "Ahmed"), false))
	assert.Equal(t, value{Typ: "integer", Num: 0}, s.handleCommand(bulkValues("HSET", "users", "u1", "Ahmed"), false))
	assert.Equal(t, value{Typ: "bulk", Bulk: "Ahmed"}, s.handleCommand(bulkValues("HGET", "users", "u1"), false))
	assert.Equal(t, value{Typ: "null"}, s.handleCommand(bulkValues("HGET", "users", "missing"), false))

	all := s.handleCommand(bulkValues("HGETALL", "users"), false)
	assert.Equal(t, "array", all.Typ)
	assert.Len(t, all.Array, 2)
	assert.Contains(t, all.Array, value{Typ: "bulk", Bulk: "u1"})
	assert.Contains(t, all.Array, value{Typ: "bulk", Bulk: "Ahmed"})
}

func bulkValues(args ...string) []value {
	values := make([]value, 0, len(args))
	for _, arg := range args {
		values = append(values, value{Typ: "bulk", Bulk: arg})
	}
	return values
}

func roundTrip(t *testing.T, conn net.Conn, reader *bufio.Reader, args ...string) string {
	t.Helper()

	var command strings.Builder
	fmt.Fprintf(&command, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&command, "$%d\r\n%s\r\n", len(arg), arg)
	}

	_, err := conn.Write([]byte(command.String()))
	require.NoError(t, err)

	line, err := reader.ReadString('\n')
	require.NoError(t, err)
	if strings.HasPrefix(line, "$-1\r\n") || strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") {
		return line
	}

	data, err := reader.ReadString('\n')
	require.NoError(t, err)
	return line + data
}
