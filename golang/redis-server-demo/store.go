package main

import "sync"

type store struct {
	mu     sync.RWMutex
	data   map[string]string
	hashes map[string]map[string]string
}

func newStore() *store {
	return &store{
		data:   make(map[string]string),
		hashes: make(map[string]map[string]string),
	}
}

func (s *store) set(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
}

func (s *store) get(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, ok := s.data[key]
	return value, ok
}

func (s *store) hset(hash, field, value string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	fields, ok := s.hashes[hash]
	if !ok {
		fields = make(map[string]string)
		s.hashes[hash] = fields
	}
	_, exists := fields[field]
	fields[field] = value
	return !exists
}

func (s *store) hget(hash, field string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, ok := s.hashes[hash][field]
	return value, ok
}

func (s *store) hgetall(hash string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fields := s.hashes[hash]
	values := make([]string, 0, len(fields)*2)
	for field, value := range fields {
		values = append(values, field, value)
	}
	return values
}
