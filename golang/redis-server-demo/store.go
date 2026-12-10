package main

import (
	"errors"
	"sync"
)

var errWrongType = errors.New("WRONGTYPE")

type objectKind uint8

const (
	objectString objectKind = iota + 1
	objectHash
)

type object struct {
	kind   objectKind
	string string
	hash   map[string]string
}

type store struct {
	mu      sync.RWMutex
	objects map[string]object
}

type storeSnapshot struct {
	stringValues map[string]string
	hashes       map[string]map[string]string
}

func newStore() *store {
	return &store{objects: make(map[string]object)}
}

func (s *store) set(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = object{kind: objectString, string: value}
}

func (s *store) get(key string) (string, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	obj, ok := s.objects[key]
	if !ok {
		return "", false, nil
	}
	if obj.kind != objectString {
		return "", false, errWrongType
	}
	return obj.string, true, nil
}

func (s *store) checkHash(key string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	obj, ok := s.objects[key]
	if ok && obj.kind != objectHash {
		return errWrongType
	}
	return nil
}

func (s *store) hset(hash, field, value string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.objects[hash]
	if ok && obj.kind != objectHash {
		return false, errWrongType
	}
	if !ok {
		obj = object{kind: objectHash, hash: make(map[string]string)}
	}
	_, exists := obj.hash[field]
	obj.hash[field] = value
	s.objects[hash] = obj
	return !exists, nil
}

func (s *store) hget(hash, field string) (string, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	obj, ok := s.objects[hash]
	if !ok {
		return "", false, nil
	}
	if obj.kind != objectHash {
		return "", false, errWrongType
	}
	value, ok := obj.hash[field]
	return value, ok, nil
}

func (s *store) hgetall(hash string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	obj, ok := s.objects[hash]
	if !ok {
		return []string{}, nil
	}
	if obj.kind != objectHash {
		return nil, errWrongType
	}

	return flattenHash(obj.hash), nil
}

func (s *store) snapshot() storeSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snapshot := storeSnapshot{
		stringValues: make(map[string]string),
		hashes:       make(map[string]map[string]string),
	}
	for key, obj := range s.objects {
		switch obj.kind {
		case objectString:
			snapshot.stringValues[key] = obj.string
		case objectHash:
			fields := make(map[string]string, len(obj.hash))
			for field, value := range obj.hash {
				fields[field] = value
			}
			snapshot.hashes[key] = fields
		}
	}
	return snapshot
}

func flattenHash(fields map[string]string) []string {
	values := make([]string, 0, len(fields)*2)
	for field, value := range fields {
		values = append(values, field, value)
	}
	return values
}
