package eventbus

import (
	"context"
	"errors"
	"sort"
	"sync"
)

// Store persists events for durable subscriptions until every durable target
// has acknowledged them. Implementations must be safe for concurrent use.
type Store interface {
	// Append persists event for targets. Append may be called again for the
	// same event ID (for example when replaying a dead letter); targets are
	// merged with the still-pending targets. Reusing an ID with a different
	// payload is not supported: the stored payload from the first append wins.
	Append(event Event, targets []string) error
	// Ack marks target as settled for eventID. Acknowledging an unknown event
	// or an already-acknowledged target is a no-op and does not write a record.
	Ack(eventID, target string) error
	// Pending returns events that still have unacknowledged targets.
	Pending(ctx context.Context) ([]PendingRecord, error)
	// Close releases resources. The bus closes the store passed to WithStore.
	Close() error
}

// DeadLetterStore is an optional Store capability. When the configured store
// implements it, it is the only dead-letter sink and dead letters live in the
// same append-only log as durable pending work. There is no memory fallback on
// write failure; the durable entry stays pending instead.
type DeadLetterStore interface {
	AppendDeadLetter(letter DeadLetter) error
	PendingDeadLetters(ctx context.Context) ([]DeadLetter, error)
	GetDeadLetter(id string) (DeadLetter, bool)
	RemoveDeadLetter(id string) error
	PurgeDeadLetters() (int, error)
	CountDeadLetters() int
}

// PendingRecord is one unacknowledged event and the durable subscriptions that
// still need it. It is an immutable value; Targets is copied on the way in and
// out of stores.
type PendingRecord struct {
	Event   Event
	Targets []string
}

func normalizeTargets(targets []string) ([]string, error) {
	normalized := make([]string, 0, len(targets))
	for _, target := range targets {
		if target == "" {
			return nil, errors.New("eventbus: empty durable target name")
		}
		if !containsString(normalized, target) {
			normalized = append(normalized, target)
		}
	}
	if len(normalized) == 0 {
		return nil, errors.New("eventbus: no durable targets")
	}
	return normalized, nil
}

// mergeTargets returns a new slice; the input slices are never modified.
func mergeTargets(existing, additions []string) []string {
	merged := make([]string, len(existing), len(existing)+len(additions))
	copy(merged, existing)
	for _, target := range additions {
		if !containsString(merged, target) {
			merged = append(merged, target)
		}
	}
	return merged
}

// withoutTarget returns a new slice; the input slice is never modified.
func withoutTarget(targets []string, target string) []string {
	without := make([]string, 0, len(targets))
	for _, existing := range targets {
		if existing != target {
			without = append(without, existing)
		}
	}
	return without
}

func containsString(values []string, value string) bool {
	for _, existing := range values {
		if existing == value {
			return true
		}
	}
	return false
}

func sortPending(records []PendingRecord) {
	sort.SliceStable(records, func(i, j int) bool {
		left, right := records[i].Event.Timestamp, records[j].Event.Timestamp
		if left.Equal(right) {
			return records[i].Event.ID < records[j].Event.ID
		}
		return left.Before(right)
	})
}

// MemoryStore is an in-process Store, useful for tests and for durable-style
// recovery across buses in the same process. Pending survives Close so callers
// can inspect it, but Append and Ack fail after Close.
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]PendingRecord
	dead    map[string]DeadLetter
	closed  bool
}

// NewMemoryStore creates an empty in-memory store.
func NewMemoryStore() *MemoryStore {
	store := &MemoryStore{
		records: make(map[string]PendingRecord),
		dead:    make(map[string]DeadLetter),
	}
	assert(store.records != nil && store.dead != nil, "NewMemoryStore: nil index")
	return store
}

// Append implements Store.
func (m *MemoryStore) Append(event Event, targets []string) error {
	if event.ID == "" {
		return errors.New("eventbus: event has no ID")
	}
	normalized, err := normalizeTargets(targets)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrStoreClosed
	}
	record, ok := m.records[event.ID]
	if !ok {
		record = PendingRecord{Event: event}
	}
	record.Targets = mergeTargets(record.Targets, normalized)
	assert(len(record.Targets) > 0, "MemoryStore.Append: empty targets after merge")
	m.records[event.ID] = record
	return nil
}

// Ack implements Store.
func (m *MemoryStore) Ack(eventID, target string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrStoreClosed
	}
	record, ok := m.records[eventID]
	if !ok {
		return nil
	}
	previous := len(record.Targets)
	record.Targets = withoutTarget(record.Targets, target)
	assert(len(record.Targets) < previous, "MemoryStore.Ack: target was not removed")
	if len(record.Targets) == 0 {
		delete(m.records, eventID)
		return nil
	}
	m.records[eventID] = record
	return nil
}

// Pending implements Store.
func (m *MemoryStore) Pending(ctx context.Context) ([]PendingRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	records := make([]PendingRecord, 0, len(m.records))
	for _, record := range m.records {
		records = append(records, PendingRecord{
			Event:   record.Event,
			Targets: append([]string(nil), record.Targets...),
		})
	}
	sortPending(records)
	return records, nil
}

// AppendDeadLetter implements DeadLetterStore.
func (m *MemoryStore) AppendDeadLetter(letter DeadLetter) error {
	if letter.ID == "" {
		return errors.New("eventbus: dead letter has no ID")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrStoreClosed
	}
	m.dead[letter.ID] = letter
	return nil
}

// PendingDeadLetters implements DeadLetterStore.
func (m *MemoryStore) PendingDeadLetters(ctx context.Context) ([]DeadLetter, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	letters := make([]DeadLetter, 0, len(m.dead))
	for _, letter := range m.dead {
		letters = append(letters, letter)
	}
	sortDeadLetters(letters)
	return letters, nil
}

// GetDeadLetter implements DeadLetterStore.
func (m *MemoryStore) GetDeadLetter(id string) (DeadLetter, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	letter, ok := m.dead[id]
	return letter, ok
}

// RemoveDeadLetter implements DeadLetterStore.
func (m *MemoryStore) RemoveDeadLetter(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrStoreClosed
	}
	delete(m.dead, id)
	return nil
}

// PurgeDeadLetters implements DeadLetterStore.
func (m *MemoryStore) PurgeDeadLetters() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, ErrStoreClosed
	}
	count := len(m.dead)
	m.dead = make(map[string]DeadLetter)
	return count, nil
}

// CountDeadLetters implements DeadLetterStore.
func (m *MemoryStore) CountDeadLetters() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.dead)
}

// Close implements Store.
func (m *MemoryStore) Close() error {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	return nil
}

func sortDeadLetters(letters []DeadLetter) {
	sort.SliceStable(letters, func(i, j int) bool {
		left, right := letters[i].Time, letters[j].Time
		if left.Equal(right) {
			return letters[i].ID < letters[j].ID
		}
		return left.Before(right)
	})
}

// Len returns the number of pending events.
func (m *MemoryStore) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.records)
}
