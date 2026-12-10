package main

import (
	"errors"
	"io"
	"os"
	"sync"
)

type aof struct {
	file *os.File
	mu   sync.Mutex
}

func newAOF(path string) (*aof, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &aof{file: file}, nil
}

func (a *aof) write(args []value) error {
	data, err := marshalValue(value{Typ: "array", Array: args})
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := writeFull(a.file, data); err != nil {
		return err
	}
	return a.file.Sync()
}

func (a *aof) read(callback func(value) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, err := a.file.Seek(0, io.SeekStart); err != nil {
		return err
	}

	resp := newResp(a.file)
	for {
		request, err := resp.read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := callback(request); err != nil {
			return err
		}
	}
}

func (a *aof) close() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.file.Sync(); err != nil {
		return err
	}
	return a.file.Close()
}

func writeFull(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := writer.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}
