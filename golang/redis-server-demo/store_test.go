package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStoreSetGet(t *testing.T) {
	s := newStore()
	s.set("admin", "ahmed")

	value, ok := s.get("admin")
	assert.True(t, ok)
	assert.Equal(t, "ahmed", value)

	s.set("admin", "new value")
	value, ok = s.get("admin")
	assert.True(t, ok)
	assert.Equal(t, "new value", value)

	_, ok = s.get("missing")
	assert.False(t, ok)
}

func TestStoreHashes(t *testing.T) {
	s := newStore()
	assert.True(t, s.hset("users", "u1", "Ahmed"))
	assert.False(t, s.hset("users", "u1", "Ahmed"))

	value, ok := s.hget("users", "u1")
	assert.True(t, ok)
	assert.Equal(t, "Ahmed", value)

	s.hset("users", "u2", "Mohamed")
	assert.ElementsMatch(t, []string{"u1", "Ahmed", "u2", "Mohamed"}, s.hgetall("users"))
}
