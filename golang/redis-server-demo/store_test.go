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
