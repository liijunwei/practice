package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	aof, err := newAOF("database.aof")
	if err != nil {
		return err
	}
	defer aof.close()

	s := newServer("localhost", 6378)
	if err := aof.read(s.applyRequest); err != nil {
		return err
	}
	s.aof = aof
	return s.run()
}

type server struct {
	ip      string
	port    int
	quit    chan struct{}
	store   *store
	aof     *aof
	writeMu sync.Mutex
}

func newServer(ip string, port int) *server {
	return &server{
		ip:    ip,
		port:  port,
		quit:  make(chan struct{}),
		store: newStore(),
	}
}

func (s *server) run() error {
	addr := fmt.Sprintf("%s:%d", s.ip, s.port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	go s.acceptLoop(listener)
	fmt.Println("redis server started", addr)

	<-s.quit

	return nil
}

func (s *server) acceptLoop(listener net.Listener) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			fmt.Println("falied to accept request", err.Error())
			continue
		}

		fmt.Println("new connection to server", conn.RemoteAddr().String())

		go func(conn net.Conn) {
			defer conn.Close()

			if err := s.handleConnection(conn); err != nil {
				fmt.Println("falied to handle connection", err.Error())
			}
		}(conn)
	}
}

func (s *server) handleConnection(conn net.Conn) error {
	resp := newResp(conn)
	// Reuse this state for the lifetime of the TCP connection.
	connection := newConnectionState()

	for {
		request, err := resp.readRequest()
		if err != nil {
			if err == io.EOF {
				break
			}

			fmt.Println("failed to read message", conn.RemoteAddr(), err)
			return err
		}

		if len(request.Array) == 0 {
			if err := writeRESP(conn, value{Typ: "error", Str: "ERR empty command"}); err != nil {
				return err
			}
			continue
		}

		reply := s.executeCommand(request.Array, true, connection)
		if err := writeRESP(conn, adaptReply(reply, connection.protocolVersion)); err != nil {
			return err
		}
	}

	return nil
}

// adaptReply applies protocol-specific wire representations to semantic replies.
func adaptReply(reply value, protocolVersion int) value {
	if protocolVersion == 3 && reply.Typ == "null" {
		reply.NullKind = "resp3"
	}
	for i := range reply.Array {
		reply.Array[i] = adaptReply(reply.Array[i], protocolVersion)
	}
	return reply
}

func (s *server) applyRequest(request value) error {
	command, err := validateReplayRequest(request)
	if err != nil {
		return err
	}

	// AOF files never contain HELLO, so replay uses a fresh RESP2 connection state per command.
	reply := s.executeCommand(request.Array, false, newConnectionState())
	if reply.Typ == "error" {
		return fmt.Errorf("invalid %s command in AOF: %s", command, reply.Str)
	}
	return nil
}

func validateReplayRequest(request value) (string, error) {
	if request.Typ != "array" || len(request.Array) == 0 || request.Array[0].Typ != "bulk" {
		return "", fmt.Errorf("invalid request in AOF")
	}

	command := strings.ToUpper(request.Array[0].Bulk)
	if command != "SET" && command != "HSET" {
		return "", fmt.Errorf("unsupported command %q in AOF", command)
	}
	return command, nil
}
