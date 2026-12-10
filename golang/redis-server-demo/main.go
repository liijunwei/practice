package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

func main() {
	cfg, err := parseConfig(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg); err != nil {
		log.Fatal(err)
	}
}

type config struct {
	aofPath string
}

func parseConfig(args []string) (config, error) {
	flags := flag.NewFlagSet("redis-server-demo", flag.ContinueOnError)
	aofPath := flags.String("aof", "database.aof", "AOF file path; empty disables persistence")
	if err := flags.Parse(args); err != nil {
		return config{}, err
	}
	return config{aofPath: *aofPath}, nil
}

func run(ctx context.Context, cfg config) (err error) {
	s := newServer("localhost", 6378)
	if cfg.aofPath != "" {
		aof, err := newAOF(cfg.aofPath)
		if err != nil {
			return err
		}
		defer func() {
			if closeErr := aof.close(); err == nil {
				err = closeErr
			}
		}()

		if err := aof.read(s.applyRequest); err != nil {
			return err
		}
		s.aof = aof
	}
	return s.run(ctx)
}

type server struct {
	ip          string
	port        int
	store       *store
	aof         *aof
	writeMu     sync.Mutex
	connections sync.Map
	connWG      sync.WaitGroup
}

func newServer(ip string, port int) *server {
	return &server{
		ip:    ip,
		port:  port,
		store: newStore(),
	}
}

func (s *server) run(ctx context.Context) error {
	addr := listenAddress(s.ip, s.port)
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()

	fmt.Println("redis server started", addr)
	return s.serve(ctx, listener)
}

func listenAddress(ip string, port int) string {
	return net.JoinHostPort(ip, strconv.Itoa(port))
}

func (s *server) serve(ctx context.Context, listener net.Listener) error {
	acceptDone := make(chan error, 1)
	go func() {
		acceptDone <- s.acceptLoop(ctx, listener)
	}()

	var err error
	select {
	case <-ctx.Done():
		_ = listener.Close()
		<-acceptDone
	case err = <-acceptDone:
	}

	s.closeConnections()
	s.connWG.Wait()
	return err
}

func (s *server) acceptLoop(ctx context.Context, listener net.Listener) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("accept connection: %w", err)
		}

		fmt.Println("new connection to server", conn.RemoteAddr().String())
		s.connections.Store(conn, struct{}{})
		s.connWG.Add(1)

		go func(conn net.Conn) {
			defer s.connWG.Done()
			defer s.connections.Delete(conn)
			defer conn.Close()

			stopClose := context.AfterFunc(ctx, func() {
				_ = conn.Close()
			})
			defer stopClose()

			if err := s.handleConnection(conn); err != nil &&
				ctx.Err() == nil &&
				!errors.Is(err, net.ErrClosed) {
				fmt.Println("failed to handle connection", err.Error())
			}
		}(conn)
	}
}

func (s *server) closeConnections() {
	s.connections.Range(func(conn, _ any) bool {
		_ = conn.(net.Conn).Close()
		return true
	})
}

func (s *server) handleConnection(conn net.Conn) error {
	resp := newResp(conn)
	// Reuse this state for the lifetime of the TCP connection.
	connection := newConnectionState()

	for {
		request, err := resp.readRequest()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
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
	switch command {
	case "SET", "HSET", "DEL", "PEXPIREAT":
	default:
		return "", fmt.Errorf("unsupported command %q in AOF", command)
	}
	return command, nil
}
