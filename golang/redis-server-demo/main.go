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
	writer := newRespWriter(conn)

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
			if err := writer.write(value{Typ: "error", Str: "ERR empty command"}); err != nil {
				return err
			}
			continue
		}

		if err := writer.write(s.handleCommand(request.Array, true)); err != nil {
			return err
		}
	}

	return nil
}

func (s *server) applyRequest(request value) error {
	if request.Typ != "array" || len(request.Array) == 0 || request.Array[0].Typ != "bulk" {
		return fmt.Errorf("invalid request in AOF")
	}

	command := strings.ToUpper(request.Array[0].Bulk)
	if command != "SET" && command != "HSET" {
		return fmt.Errorf("unsupported command %q in AOF", command)
	}

	reply := s.handleCommand(request.Array, false)
	if reply.Typ == "error" {
		return fmt.Errorf("invalid %s command in AOF: %s", command, reply.Str)
	}
	return nil
}

func (s *server) handleCommand(args []value, persist bool) value {
	if args[0].Typ != "bulk" {
		return value{Typ: "error", Str: "ERR invalid command"}
	}

	command := strings.ToUpper(args[0].Bulk)
	switch command {
	case "PING":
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
	case "SET":
		if len(args) != 3 || args[1].Typ != "bulk" || args[2].Typ != "bulk" {
			return value{Typ: "error", Str: "ERR wrong number of arguments for 'set' command"}
		}
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		if err := s.persist(args, persist); err != nil {
			return value{Typ: "error", Str: "ERR persistence failed"}
		}
		s.store.set(args[1].Bulk, args[2].Bulk)
		return value{Typ: "string", Str: "OK"}
	case "GET":
		if len(args) != 2 || args[1].Typ != "bulk" {
			return value{Typ: "error", Str: "ERR wrong number of arguments for 'get' command"}
		}
		storedValue, ok := s.store.get(args[1].Bulk)
		if !ok {
			return value{Typ: "null"}
		}
		return value{Typ: "bulk", Bulk: storedValue}
	case "HSET":
		if len(args) != 4 || args[1].Typ != "bulk" || args[2].Typ != "bulk" || args[3].Typ != "bulk" {
			return value{Typ: "error", Str: "ERR wrong number of arguments for 'hset' command"}
		}
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		if err := s.persist(args, persist); err != nil {
			return value{Typ: "error", Str: "ERR persistence failed"}
		}
		added := s.store.hset(args[1].Bulk, args[2].Bulk, args[3].Bulk)
		if added {
			return value{Typ: "integer", Num: 1}
		}
		return value{Typ: "integer", Num: 0}
	case "HGET":
		if len(args) != 3 || args[1].Typ != "bulk" || args[2].Typ != "bulk" {
			return value{Typ: "error", Str: "ERR wrong number of arguments for 'hget' command"}
		}
		storedValue, ok := s.store.hget(args[1].Bulk, args[2].Bulk)
		if !ok {
			return value{Typ: "null"}
		}
		return value{Typ: "bulk", Bulk: storedValue}
	case "HGETALL":
		if len(args) != 2 || args[1].Typ != "bulk" {
			return value{Typ: "error", Str: "ERR wrong number of arguments for 'hgetall' command"}
		}
		storedValues := s.store.hgetall(args[1].Bulk)
		values := make([]value, 0, len(storedValues))
		for _, storedValue := range storedValues {
			values = append(values, value{Typ: "bulk", Bulk: storedValue})
		}
		return value{Typ: "array", Array: values}
	default:
		return value{Typ: "error", Str: "ERR unknown command"}
	}
}

func (s *server) persist(args []value, persist bool) error {
	if !persist || s.aof == nil {
		return nil
	}
	return s.aof.write(args)
}
