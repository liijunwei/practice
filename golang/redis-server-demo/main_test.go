package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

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

	assert.Equal(t, value{Typ: "integer", Num: 1}, executeTestCommand(s, bulkValues("HSET", "users", "u1", "Ahmed"), false))
	assert.Equal(t, value{Typ: "integer", Num: 0}, executeTestCommand(s, bulkValues("HSET", "users", "u1", "Ahmed"), false))
	assert.Equal(t, value{Typ: "bulk", Bulk: "Ahmed"}, executeTestCommand(s, bulkValues("HGET", "users", "u1"), false))
	assert.Equal(t, value{Typ: "null"}, executeTestCommand(s, bulkValues("HGET", "users", "missing"), false))

	all := executeTestCommand(s, bulkValues("HGETALL", "users"), false)
	assert.Equal(t, "array", all.Typ)
	assert.Len(t, all.Array, 2)
	assert.Contains(t, all.Array, value{Typ: "bulk", Bulk: "u1"})
	assert.Contains(t, all.Array, value{Typ: "bulk", Bulk: "Ahmed"})
}

func TestHandleWrongTypeCommands(t *testing.T) {
	s := newServer("", 0)

	assert.Equal(t, value{Typ: "string", Str: "OK"}, executeTestCommand(s, bulkValues("SET", "shared", "text"), false))
	assert.Equal(t, wrongTypeReply(), executeTestCommand(s, bulkValues("HGET", "shared", "field"), false))
	assert.Equal(t, wrongTypeReply(), executeTestCommand(s, bulkValues("HGETALL", "shared"), false))
	assert.Equal(t, wrongTypeReply(), executeTestCommand(s, bulkValues("HSET", "shared", "field", "value"), false))
	assert.Equal(t, value{Typ: "bulk", Bulk: "text"}, executeTestCommand(s, bulkValues("GET", "shared"), false))

	assert.Equal(t, value{Typ: "integer", Num: 1}, executeTestCommand(s, bulkValues("HSET", "hash", "field", "value"), false))
	assert.Equal(t, wrongTypeReply(), executeTestCommand(s, bulkValues("GET", "hash"), false))
	assert.Equal(t, value{Typ: "bulk", Bulk: "value"}, executeTestCommand(s, bulkValues("HGET", "hash", "field"), false))

	assert.Equal(t, value{Typ: "string", Str: "OK"}, executeTestCommand(s, bulkValues("SET", "hash", "replacement"), false))
	assert.Equal(t, wrongTypeReply(), executeTestCommand(s, bulkValues("HGETALL", "hash"), false))
	assert.Equal(t, value{Typ: "bulk", Bulk: "replacement"}, executeTestCommand(s, bulkValues("GET", "hash"), false))
}

func TestHandleInlineCommand(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	done := make(chan error, 1)
	go func() {
		done <- newServer("", 0).handleConnection(serverConn)
	}()

	_, err := clientConn.Write([]byte("PING\r\n"))
	require.NoError(t, err)
	reply, err := bufio.NewReader(clientConn).ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "+PONG\r\n", reply)

	require.NoError(t, clientConn.Close())
	require.NoError(t, <-done)
}

func TestHandlePipelinedCommands(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	handleDone := make(chan error, 1)
	go func() {
		handleDone <- newServer("", 0).handleConnection(serverConn)
	}()

	writeDone := make(chan error, 1)
	go func() {
		_, err := clientConn.Write([]byte(
			"*1\r\n$4\r\nPING\r\n" +
				"*2\r\n$3\r\nGET\r\n$7\r\nmissing\r\n",
		))
		writeDone <- err
	}()

	reader := bufio.NewReader(clientConn)
	first, err := reader.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "+PONG\r\n", first)

	second, err := reader.ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "$-1\r\n", second)

	require.NoError(t, <-writeDone)
	require.NoError(t, clientConn.Close())
	require.NoError(t, <-handleDone)
}

func TestRESP3HandshakeAndNullReply(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	handleDone := make(chan error, 1)
	go func() {
		handleDone <- newServer("", 0).handleConnection(serverConn)
	}()

	client := newResp(clientConn)
	require.NoError(t, writeRESPCommand(clientConn, "HELLO", "3"))
	hello, err := client.read()
	require.NoError(t, err)
	assert.Equal(t, "map", hello.Typ)
	assert.Contains(t, hello.Array, value{Typ: "integer", Num: 3})

	require.NoError(t, writeRESPCommand(clientConn, "GET", "missing"))
	missing, err := client.read()
	require.NoError(t, err)
	assert.Equal(t, value{Typ: "null", NullKind: "resp3"}, missing)

	require.NoError(t, writeRESPCommand(clientConn, "HELLO", "2"))
	hello, err = client.read()
	require.NoError(t, err)
	assert.Equal(t, "array", hello.Typ)

	require.NoError(t, writeRESPCommand(clientConn, "GET", "missing"))
	missing, err = client.read()
	require.NoError(t, err)
	assert.Equal(t, value{Typ: "null", NullKind: "bulk"}, missing)

	require.NoError(t, clientConn.Close())
	require.NoError(t, <-handleDone)
}

func TestListenAddress(t *testing.T) {
	assert.Equal(t, "localhost:6378", listenAddress("localhost", 6378))
	assert.Equal(t, "[::1]:6378", listenAddress("::1", 6378))
}

func TestParseConfig(t *testing.T) {
	cfg, err := parseConfig(nil)
	require.NoError(t, err)
	assert.Equal(t, "database.aof", cfg.aofPath)

	cfg, err = parseConfig([]string{"-aof", "/tmp/redis-test.aof"})
	require.NoError(t, err)
	assert.Equal(t, "/tmp/redis-test.aof", cfg.aofPath)

	cfg, err = parseConfig([]string{"-aof", ""})
	require.NoError(t, err)
	assert.Empty(t, cfg.aofPath)
}

func TestServerStopsOnContextCancellation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	s := newServer("", 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- s.serve(ctx, listener)
	}()

	conn, err := net.Dial("tcp", listener.Addr().String())
	require.NoError(t, err)
	defer conn.Close()

	require.NoError(t, writeRESPCommand(conn, "PING"))
	reply, err := bufio.NewReader(conn).ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "+PONG\r\n", reply)

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("server did not stop after context cancellation")
	}
}

func bulkValues(args ...string) []value {
	values := make([]value, 0, len(args))
	for _, arg := range args {
		values = append(values, value{Typ: "bulk", Bulk: arg})
	}
	return values
}

func executeTestCommand(s *server, args []value, persist bool) value {
	return s.executeCommand(args, persist, newConnectionState())
}

func writeRESPCommand(conn net.Conn, args ...string) error {
	var command strings.Builder
	fmt.Fprintf(&command, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&command, "$%d\r\n%s\r\n", len(arg), arg)
	}
	_, err := conn.Write([]byte(command.String()))
	return err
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
