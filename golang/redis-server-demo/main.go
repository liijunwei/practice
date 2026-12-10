package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"strings"
)

func main() {
	log.Fatal(newServer("localhost", 6378).run())
}

type server struct {
	ip    string
	port  int
	quit  chan struct{}
	store *store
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

	for {
		value, err := resp.read()
		if err != nil {
			if err == io.EOF {
				break
			}

			fmt.Println("failed to read message", conn.RemoteAddr(), err)
			return err
		}

		if len(value.Array) == 0 {
			if _, err := io.WriteString(conn, "-ERR empty command\r\n"); err != nil {
				return err
			}
			continue
		}

		if _, err := io.WriteString(conn, s.handleCommand(value.Array)); err != nil {
			return err
		}
	}

	return nil
}

func (s *server) handleCommand(args []value) string {
	if args[0].Typ != "bulk" {
		return "-ERR invalid command\r\n"
	}

	command := strings.ToUpper(args[0].Bulk)
	switch command {
	case "PING":
		if len(args) != 1 {
			return "-ERR wrong number of arguments for 'ping' command\r\n"
		}
		return "+PONG\r\n"
	case "SET":
		if len(args) != 3 || args[1].Typ != "bulk" || args[2].Typ != "bulk" {
			return "-ERR wrong number of arguments for 'set' command\r\n"
		}
		s.store.set(args[1].Bulk, args[2].Bulk)
		return "+OK\r\n"
	case "GET":
		if len(args) != 2 || args[1].Typ != "bulk" {
			return "-ERR wrong number of arguments for 'get' command\r\n"
		}
		value, ok := s.store.get(args[1].Bulk)
		if !ok {
			return "$-1\r\n"
		}
		return fmt.Sprintf("$%d\r\n%s\r\n", len(value), value)
	default:
		return "-ERR unknown command\r\n"
	}
}
