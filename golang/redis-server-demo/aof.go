package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

type aof struct {
	path string
	file *os.File
	mu   sync.Mutex
}

func newAOF(path string) (*aof, error) {
	file, err := openAOF(path)
	if err != nil {
		return nil, err
	}
	return &aof{path: path, file: file}, nil
}

func openAOF(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
}

func (a *aof) write(args []value) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := writeRESP(a.file, value{Typ: "array", Array: args}); err != nil {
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

func (a *aof) rewrite(commands []value) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	dir := filepath.Dir(a.path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(a.path)+".rewrite-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	for _, command := range commands {
		if err := writeRESP(temp, command); err != nil {
			_ = temp.Close()
			return err
		}
	}
	if err := temp.Chmod(0o644); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := a.file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, a.path); err != nil {
		if file, reopenErr := openAOF(a.path); reopenErr == nil {
			a.file = file
		}
		return fmt.Errorf("replace AOF: %w", err)
	}

	file, err := openAOF(a.path)
	if err != nil {
		return fmt.Errorf("reopen rewritten AOF: %w", err)
	}
	a.file = file

	if dirFile, err := os.Open(dir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
	return nil
}

func (a *aof) close() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.file.Sync(); err != nil {
		return err
	}
	return a.file.Close()
}
