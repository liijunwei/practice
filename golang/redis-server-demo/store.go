package main

import (
	"errors"
	"sync"
	"time"
)

var errWrongType = errors.New("WRONGTYPE")

type objectKind uint8

const (
	objectString objectKind = iota + 1
	objectHash
)

type object struct {
	kind      objectKind
	string    string
	hash      map[string]string
	expiresAt time.Time
}

type store struct {
	mu      sync.Mutex
	objects map[string]object
}

type storeSnapshot struct {
	stringValues map[string]string
	hashes       map[string]map[string]string
	expirations  map[string]time.Time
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
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.lookupLocked(key, time.Now())
	if !ok {
		return "", false, nil
	}
	if obj.kind != objectString {
		return "", false, errWrongType
	}
	return obj.string, true, nil
}

func (s *store) checkHash(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.lookupLocked(key, time.Now())
	if ok && obj.kind != objectHash {
		return errWrongType
	}
	return nil
}

func (s *store) hset(hash, field, value string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.lookupLocked(hash, time.Now())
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
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.lookupLocked(hash, time.Now())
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
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.lookupLocked(hash, time.Now())
	if !ok {
		return []string{}, nil
	}
	if obj.kind != objectHash {
		return nil, errWrongType
	}
	return flattenHash(obj.hash), nil
}

func (s *store) del(keys []string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	var deleted int64
	for _, key := range keys {
		if _, ok := s.lookupLocked(key, now); ok {
			delete(s.objects, key)
			deleted++
		}
	}
	return deleted
}

func (s *store) exists(keys []string, now time.Time) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()

	var count int64
	for _, key := range keys {
		if _, ok := s.lookupLocked(key, now); ok {
			count++
		}
	}
	return count
}

func (s *store) ttl(key string, now time.Time) (bool, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.lookupLocked(key, now)
	if !ok {
		return false, time.Time{}
	}
	return true, obj.expiresAt
}

func (s *store) expireAt(key string, expiresAt, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	obj, ok := s.lookupLocked(key, now)
	if !ok {
		return false
	}
	if !expiresAt.After(now) {
		delete(s.objects, key)
		return true
	}
	obj.expiresAt = expiresAt
	s.objects[key] = obj
	return true
}

func (s *store) snapshot(now time.Time) storeSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := storeSnapshot{
		stringValues: make(map[string]string),
		hashes:       make(map[string]map[string]string),
		expirations:  make(map[string]time.Time),
	}
	for key := range s.objects {
		obj, ok := s.lookupLocked(key, now)
		if !ok {
			continue
		}
		if !obj.expiresAt.IsZero() {
			snapshot.expirations[key] = obj.expiresAt
		}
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

func (s *store) lookupLocked(key string, now time.Time) (object, bool) {
	obj, ok := s.objects[key]
	if !ok {
		return object{}, false
	}
	if !obj.expiresAt.IsZero() && !now.Before(obj.expiresAt) {
		delete(s.objects, key)
		return object{}, false
	}
	return obj, true
}

func flattenHash(fields map[string]string) []string {
	values := make([]string, 0, len(fields)*2)
	for field, value := range fields {
		values = append(values, field, value)
	}
	return values
}
