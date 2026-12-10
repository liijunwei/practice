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
	assert.Equal(t, "+OK\r\n", roundTrip(t, clientConn, client, "SET", "admin", "ahmed"))
	assert.Equal(t, "$5\r\nahmed\r\n", roundTrip(t, clientConn, client, "GET", "admin"))
	assert.Equal(t, "$-1\r\n", roundTrip(t, clientConn, client, "GET", "missing"))
	assert.Equal(t, "-ERR unknown command\r\n", roundTrip(t, clientConn, client, "UNKNOWN"))

	require.NoError(t, clientConn.Close())
	require.NoError(t, <-done)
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
