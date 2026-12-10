package main

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStoreSetGet(t *testing.T) {
	s := newStore()
	s.set("admin", "ahmed")

	value, ok, err := s.get("admin")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "ahmed", value)

	s.set("admin", "new value")
	value, ok, err = s.get("admin")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "new value", value)

	_, ok, err = s.get("missing")
	assert.NoError(t, err)
	assert.False(t, ok)
}

func TestStoreHashes(t *testing.T) {
	s := newStore()
	added, err := s.hset("users", "u1", "Ahmed")
	assert.NoError(t, err)
	assert.True(t, added)
	added, err = s.hset("users", "u1", "Ahmed")
	assert.NoError(t, err)
	assert.False(t, added)

	value, ok, err := s.hget("users", "u1")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "Ahmed", value)

	_, err = s.hset("users", "u2", "Mohamed")
	assert.NoError(t, err)
	values, err := s.hgetall("users")
	assert.NoError(t, err)
	assert.ElementsMatch(t, []string{"u1", "Ahmed", "u2", "Mohamed"}, values)
}

func TestStoreEnforcesKeyTypes(t *testing.T) {
	s := newStore()
	s.set("shared", "text")

	_, _, err := s.hget("shared", "field")
	assert.True(t, errors.Is(err, errWrongType))
	_, err = s.hgetall("shared")
	assert.True(t, errors.Is(err, errWrongType))
	_, err = s.hset("shared", "field", "value")
	assert.True(t, errors.Is(err, errWrongType))

	value, ok, err := s.get("shared")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "text", value)

	added, err := s.hset("hash", "field", "value")
	assert.NoError(t, err)
	assert.True(t, added)
	s.set("hash", "replacement")

	value, ok, err = s.get("hash")
	assert.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "replacement", value)
	_, err = s.hgetall("hash")
	assert.True(t, errors.Is(err, errWrongType))
}

func TestFlattenHash(t *testing.T) {
	fields := map[string]string{"u1": "Ahmed", "u2": "Mohamed"}

	assert.ElementsMatch(t, []string{"u1", "Ahmed", "u2", "Mohamed"}, flattenHash(fields))
}

func TestStoreSnapshotIsIndependent(t *testing.T) {
	s := newStore()
	s.set("string", "value")
	_, err := s.hset("hash", "field", "value")
	assert.NoError(t, err)

	snapshot := s.snapshot(time.Now())
	s.set("string", "changed")
	_, err = s.hset("hash", "field", "changed")
	assert.NoError(t, err)

	assert.Equal(t, "value", snapshot.stringValues["string"])
	assert.Equal(t, "value", snapshot.hashes["hash"]["field"])
}

func TestStoreExpirySemantics(t *testing.T) {
	now := time.Now()
	s := newStore()
	s.set("key", "value")
	assert.True(t, s.expireAt("key", now.Add(10*time.Second), now))

	exists, expiresAt := s.ttl("key", now)
	assert.True(t, exists)
	assert.Equal(t, now.Add(10*time.Second), expiresAt)

	s.set("key", "replacement")
	exists, expiresAt = s.ttl("key", now)
	assert.True(t, exists)
	assert.True(t, expiresAt.IsZero())

	_, err := s.hset("hash", "field", "value")
	assert.NoError(t, err)
	assert.True(t, s.expireAt("hash", now.Add(10*time.Second), now))
	_, err = s.hset("hash", "field", "changed")
	assert.NoError(t, err)
	exists, expiresAt = s.ttl("hash", now)
	assert.True(t, exists)
	assert.Equal(t, now.Add(10*time.Second), expiresAt)

	assert.True(t, s.expireAt("hash", now, now))
	exists, _ = s.ttl("hash", now)
	assert.False(t, exists)
}

func TestStoreSnapshotIncludesFutureExpiryAndSkipsExpired(t *testing.T) {
	now := time.Now()
	s := newStore()
	s.set("live", "value")
	s.set("expired", "value")
	assert.True(t, s.expireAt("live", now.Add(time.Minute), now))
	assert.True(t, s.expireAt("expired", now.Add(-time.Second), now))

	snapshot := s.snapshot(now)

	assert.Equal(t, "value", snapshot.stringValues["live"])
	assert.Equal(t, now.Add(time.Minute), snapshot.expirations["live"])
	assert.NotContains(t, snapshot.stringValues, "expired")
}
