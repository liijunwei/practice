package eventbus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"
)

// Store persists events for durable subscriptions until every durable target
// has acknowledged them. Implementations must be safe for concurrent use.
type Store interface {
	// Append persists event for targets. Append may be called again for the
	// same event ID (for example when replaying a dead letter); targets are
	// merged with the still-pending targets. Reusing an ID with a different
	// payload is not supported: the stored payload from the first append wins.
	Append(event *Event, targets []string) error
	// Ack marks target as settled for eventID. Acknowledging an unknown event
	// or an already-acknowledged target is a no-op and does not write a record.
	Ack(eventID, target string) error
	// Pending returns events that still have unacknowledged targets.
	Pending(ctx context.Context) ([]PendingRecord, error)
	// Close releases resources. The bus closes the store passed to WithStore.
	Close() error
}

// PendingRecord is one unacknowledged event and the durable subscriptions that
// still need it.
type PendingRecord struct {
	Event   *Event
	Targets []string
}

func normalizeTargets(targets []string) ([]string, error) {
	out := make([]string, 0, len(targets))
	for _, target := range targets {
		if target == "" {
			return nil, errors.New("eventbus: empty durable target name")
		}
		if !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("eventbus: no durable targets")
	}
	return out, nil
}

func removeTarget(targets []string, target string) []string {
	for i, t := range targets {
		if t == target {
			return append(targets[:i], targets[i+1:]...)
		}
	}
	return targets
}

// MemoryStore is an in-process Store, useful for tests and for durable-style
// recovery across buses in the same process. Pending survives Close so callers
// can inspect it, but Append and Ack fail after Close.
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]*PendingRecord
	closed  bool
}

// NewMemoryStore creates an empty in-memory store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{records: make(map[string]*PendingRecord)}
}

// Append implements Store.
func (m *MemoryStore) Append(event *Event, targets []string) error {
	if event == nil {
		return errors.New("eventbus: nil event")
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
	rec, ok := m.records[event.ID]
	if !ok {
		rec = &PendingRecord{Event: event.Clone()}
		m.records[event.ID] = rec
	}
	for _, target := range normalized {
		if !slices.Contains(rec.Targets, target) {
			rec.Targets = append(rec.Targets, target)
		}
	}
	return nil
}

// Ack implements Store.
func (m *MemoryStore) Ack(eventID, target string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrStoreClosed
	}
	rec, ok := m.records[eventID]
	if !ok {
		return nil
	}
	rec.Targets = removeTarget(rec.Targets, target)
	if len(rec.Targets) == 0 {
		delete(m.records, eventID)
	}
	return nil
}

// Pending implements Store.
func (m *MemoryStore) Pending(ctx context.Context) ([]PendingRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PendingRecord, 0, len(m.records))
	for _, rec := range m.records {
		out = append(out, PendingRecord{
			Event:   rec.Event.Clone(),
			Targets: append([]string(nil), rec.Targets...),
		})
	}
	sortRecords(out)
	return out, nil
}

// Close implements Store.
func (m *MemoryStore) Close() error {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	return nil
}

// Len returns the number of pending events.
func (m *MemoryStore) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.records)
}

type storedEvent struct {
	ID        string            `json:"id"`
	Topic     string            `json:"topic"`
	Key       string            `json:"key,omitempty"`
	Payload   json.RawMessage   `json:"payload,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}

func newStoredEvent(event *Event) (*storedEvent, error) {
	raw, err := event.PayloadBytes()
	if err != nil {
		return nil, fmt.Errorf("eventbus: encode event %q payload: %w", event.ID, err)
	}
	se := &storedEvent{
		ID:        event.ID,
		Topic:     event.Topic,
		Key:       event.Key,
		Headers:   maps.Clone(event.Headers),
		Timestamp: event.Timestamp,
	}
	if len(raw) > 0 {
		se.Payload = append(json.RawMessage(nil), raw...)
	}
	return se, nil
}

func (se *storedEvent) toEvent() *Event {
	if se == nil {
		return nil
	}
	event := &Event{
		ID:        se.ID,
		Topic:     se.Topic,
		Key:       se.Key,
		Headers:   maps.Clone(se.Headers),
		Timestamp: se.Timestamp,
	}
	if event.Headers == nil {
		event.Headers = make(map[string]string)
	}
	if len(se.Payload) > 0 {
		event.Payload = append(json.RawMessage(nil), se.Payload...)
	}
	return event
}

type walRecord struct {
	Op      string       `json:"op"`
	Event   *storedEvent `json:"event,omitempty"`
	Targets []string     `json:"targets,omitempty"`
	ID      string       `json:"id,omitempty"`
	Target  string       `json:"target,omitempty"`
	Time    time.Time    `json:"time,omitempty"`
}

// FileStore is an append-only write-ahead log of pending durable deliveries.
// Every append is fsynced by default. Ack writes a tombstone; Compact rewrites
// the file with only the still-pending records.
//
// A FileStore must be used by a single process at a time (there is no cross
// process file lock). Long-running services should call Compact periodically
// because acknowledged records otherwise accumulate; see Compact.
type FileStore struct {
	mu         sync.Mutex
	path       string
	file       *os.File
	pending    map[string]*PendingRecord
	syncWrites bool
	closed     bool
	offset     int64
}

// OpenFileStore opens (and replays) a WAL at path. Missing parent directories
// are created.
func OpenFileStore(path string, opts ...StoreOption) (*FileStore, error) {
	if path == "" {
		return nil, errors.New("eventbus: empty store path")
	}
	cfg := defaultFileStoreConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("eventbus: create store directory: %w", err)
		}
	}
	state, err := loadWAL(path)
	if err != nil {
		return nil, err
	}
	if state.truncateAt >= 0 {
		// Trim a torn final record left behind by a crash mid-append.
		if err := os.Truncate(path, state.truncateAt); err != nil {
			return nil, fmt.Errorf("eventbus: truncate torn store %q: %w", path, err)
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("eventbus: open store %q: %w", path, err)
	}
	if state.addNewline {
		if _, err := file.Write([]byte("\n")); err != nil {
			file.Close()
			return nil, fmt.Errorf("eventbus: terminate store %q: %w", path, err)
		}
		if cfg.syncWrites {
			if err := file.Sync(); err != nil {
				file.Close()
				return nil, fmt.Errorf("eventbus: sync store %q: %w", path, err)
			}
		}
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("eventbus: stat store %q: %w", path, err)
	}
	return &FileStore{
		path:       path,
		file:       file,
		pending:    state.pending,
		syncWrites: cfg.syncWrites,
		offset:     info.Size(),
	}, nil
}

type walState struct {
	pending    map[string]*PendingRecord
	truncateAt int64
	addNewline bool
}

func loadWAL(path string) (walState, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return walState{pending: make(map[string]*PendingRecord), truncateAt: -1}, nil
	}
	if err != nil {
		return walState{}, fmt.Errorf("eventbus: open store %q: %w", path, err)
	}

	state := walState{pending: make(map[string]*PendingRecord), truncateAt: -1}
	var offset int64
	line := 0
	for offset < int64(len(data)) {
		remaining := data[offset:]
		index := bytes.IndexByte(remaining, '\n')
		complete := index >= 0
		var raw []byte
		var next int64
		if complete {
			raw = remaining[:index]
			next = offset + int64(index) + 1
		} else {
			raw = remaining
			next = int64(len(data))
		}
		line++
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 {
			var rec walRecord
			if err := json.Unmarshal(trimmed, &rec); err != nil {
				if !complete {
					// A crash mid-append can leave a partial final record. Drop it
					// and keep everything that was fully written before it.
					state.truncateAt = offset
					break
				}
				return walState{}, fmt.Errorf("eventbus: corrupt store %q at line %d: %w", path, line, err)
			}
			applyWALRecord(state.pending, rec)
		}
		offset = next
	}
	if state.truncateAt < 0 && int64(len(data)) > 0 && data[len(data)-1] != '\n' {
		// The final record is valid but has no terminator; add one so the next
		// append starts on a fresh line.
		state.addNewline = true
	}
	return state, nil
}

func applyWALRecord(pending map[string]*PendingRecord, rec walRecord) {
	switch rec.Op {
	case "put":
		if rec.Event == nil || rec.Event.ID == "" {
			return
		}
		event := rec.Event.toEvent()
		current, ok := pending[event.ID]
		if !ok {
			current = &PendingRecord{Event: event}
			pending[event.ID] = current
		}
		for _, target := range rec.Targets {
			if target != "" && !slices.Contains(current.Targets, target) {
				current.Targets = append(current.Targets, target)
			}
		}
		if len(current.Targets) == 0 {
			delete(pending, event.ID)
		}
	case "ack":
		current, ok := pending[rec.ID]
		if !ok {
			return
		}
		current.Targets = removeTarget(current.Targets, rec.Target)
		if len(current.Targets) == 0 {
			delete(pending, rec.ID)
		}
	}
}

// Append implements Store.
func (f *FileStore) Append(event *Event, targets []string) error {
	if event == nil {
		return errors.New("eventbus: nil event")
	}
	normalized, err := normalizeTargets(targets)
	if err != nil {
		return err
	}
	stored, err := newStoredEvent(event)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.file == nil {
		return ErrStoreClosed
	}
	if err := f.writeLocked(walRecord{Op: "put", Event: stored, Targets: normalized}); err != nil {
		return err
	}
	current, ok := f.pending[event.ID]
	if !ok {
		current = &PendingRecord{Event: event.Clone()}
		f.pending[event.ID] = current
	}
	for _, target := range normalized {
		if !slices.Contains(current.Targets, target) {
			current.Targets = append(current.Targets, target)
		}
	}
	return nil
}

// Ack implements Store.
func (f *FileStore) Ack(eventID, target string) error {
	if eventID == "" || target == "" {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.file == nil {
		return ErrStoreClosed
	}
	current, ok := f.pending[eventID]
	if !ok || !slices.Contains(current.Targets, target) {
		// Nothing to acknowledge: avoid writing useless tombstones.
		return nil
	}
	if err := f.writeLocked(walRecord{Op: "ack", ID: eventID, Target: target}); err != nil {
		return err
	}
	current.Targets = removeTarget(current.Targets, target)
	if len(current.Targets) == 0 {
		delete(f.pending, eventID)
	}
	return nil
}

func (f *FileStore) writeLocked(rec walRecord) error {
	rec.Time = time.Now()
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("eventbus: encode store record: %w", err)
	}
	raw = append(raw, '\n')
	n, writeErr := f.file.Write(raw)
	if writeErr == nil && n != len(raw) {
		writeErr = io.ErrShortWrite
	}
	if writeErr == nil && f.syncWrites {
		writeErr = f.file.Sync()
	}
	if writeErr != nil {
		// A short/failed append can leave a partial line that would poison the
		// next load. Roll the file back to the last complete record.
		if truncateErr := f.file.Truncate(f.offset); truncateErr != nil {
			f.closed = true
			if f.file != nil {
				_ = f.file.Close()
				f.file = nil
			}
			return fmt.Errorf("eventbus: append store %q failed (%v) and rollback failed: %w",
				f.path, writeErr, truncateErr)
		}
		return fmt.Errorf("eventbus: append store %q: %w", f.path, writeErr)
	}
	f.offset += int64(len(raw))
	return nil
}

// Pending implements Store.
func (f *FileStore) Pending(ctx context.Context) ([]PendingRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]PendingRecord, 0, len(f.pending))
	for _, rec := range f.pending {
		out = append(out, PendingRecord{
			Event:   rec.Event.Clone(),
			Targets: append([]string(nil), rec.Targets...),
		})
	}
	sortRecords(out)
	return out, nil
}

// Compact rewrites the WAL with only pending records, dropping acknowledged
// tombstones. It is safe to call while the store is open. Compaction is O(file
// size) and stops writes while it runs, so schedule it at a quiet moment (for
// example on a timer when Len is small).
func (f *FileStore) Compact() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.file == nil {
		return ErrStoreClosed
	}
	tmpPath := f.path + ".compact"
	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("eventbus: create compact file: %w", err)
	}
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}

	records := make([]PendingRecord, 0, len(f.pending))
	for _, rec := range f.pending {
		records = append(records, *rec)
	}
	sortRecords(records)

	writer := bufio.NewWriter(tmp)
	encoder := json.NewEncoder(writer)
	for _, rec := range records {
		stored, err := newStoredEvent(rec.Event)
		if err != nil {
			cleanup()
			return err
		}
		entry := walRecord{Op: "put", Event: stored, Targets: append([]string(nil), rec.Targets...)}
		if err := encoder.Encode(entry); err != nil {
			cleanup()
			return fmt.Errorf("eventbus: write compact file: %w", err)
		}
	}
	if err := writer.Flush(); err != nil {
		cleanup()
		return fmt.Errorf("eventbus: flush compact file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("eventbus: sync compact file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("eventbus: close compact file: %w", err)
	}
	// Close the old handle before renaming for portability (Windows refuses to
	// replace an open file). If the rename fails, reopen the original file.
	if err := f.file.Close(); err != nil {
		cleanup()
		return fmt.Errorf("eventbus: close store before compact: %w", err)
	}
	if err := os.Rename(tmpPath, f.path); err != nil {
		os.Remove(tmpPath)
		if reopened, reopenErr := os.OpenFile(f.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); reopenErr == nil {
			f.file = reopened
		} else {
			f.file = nil
			f.closed = true
		}
		return fmt.Errorf("eventbus: replace store: %w", err)
	}
	// Best effort: make the rename durable on platforms where directory fsync
	// is supported.
	if dir, dirErr := os.Open(filepath.Dir(f.path)); dirErr == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	file, err := os.OpenFile(f.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		f.file = nil
		f.closed = true
		return fmt.Errorf("eventbus: reopen compacted store: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		f.file = nil
		f.closed = true
		return fmt.Errorf("eventbus: stat compacted store: %w", err)
	}
	f.offset = info.Size()
	f.file = file
	return nil
}

// Close implements Store.
func (f *FileStore) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return nil
	}
	f.closed = true
	if f.file == nil {
		return nil
	}
	syncErr := f.file.Sync()
	closeErr := f.file.Close()
	f.file = nil
	return errors.Join(syncErr, closeErr)
}

// Len returns the number of pending events.
func (f *FileStore) Len() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.pending)
}

// Path returns the WAL path.
func (f *FileStore) Path() string { return f.path }

func sortRecords(records []PendingRecord) {
	sort.SliceStable(records, func(i, j int) bool {
		ti, tj := records[i].Event.Timestamp, records[j].Event.Timestamp
		if ti.Equal(tj) {
			return records[i].Event.ID < records[j].Event.ID
		}
		return ti.Before(tj)
	})
}
