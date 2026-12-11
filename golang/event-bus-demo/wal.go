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
	"os"
	"path/filepath"
	"sync"
	"time"
)

// storedEvent is the on-disk shape of an event. Payload is kept as raw JSON so
// the concrete Go type does not need to survive a restart.
type storedEvent struct {
	ID        string            `json:"id"`
	Topic     string            `json:"topic"`
	Key       string            `json:"key,omitempty"`
	Payload   json.RawMessage   `json:"payload,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}

func newStoredEvent(event Event) (*storedEvent, error) {
	assert(event.ID != "", "newStoredEvent: event has no id")
	raw, err := event.PayloadBytes()
	if err != nil {
		return nil, fmt.Errorf("eventbus: encode event %q payload: %w", event.ID, err)
	}
	stored := &storedEvent{
		ID:        event.ID,
		Topic:     event.Topic,
		Key:       event.Key,
		Headers:   headersToMap(event.Headers),
		Timestamp: event.Timestamp,
	}
	if len(raw) > 0 {
		stored.Payload = append(json.RawMessage(nil), raw...)
	}
	return stored, nil
}

func (stored *storedEvent) toEvent() Event {
	assert(stored != nil, "storedEvent.toEvent: nil stored event")
	event := Event{
		ID:        stored.ID,
		Topic:     stored.Topic,
		Key:       stored.Key,
		Headers:   headersFromMap(stored.Headers),
		Timestamp: stored.Timestamp,
	}
	if len(stored.Payload) > 0 {
		event.Payload = append(json.RawMessage(nil), stored.Payload...)
	}
	return event
}

// storedDeadLetter is the on-disk shape of a dead-letter fact.
type storedDeadLetter struct {
	ID               string       `json:"id"`
	Event            *storedEvent `json:"event"`
	SubscriptionID   string       `json:"subscription_id"`
	SubscriptionName string       `json:"subscription_name"`
	Topic            string       `json:"topic"`
	Attempts         int          `json:"attempts"`
	Error            string       `json:"error"`
	Time             time.Time    `json:"time"`
}

func newStoredDeadLetter(letter DeadLetter) (*storedDeadLetter, error) {
	assert(letter.ID != "", "newStoredDeadLetter: dead letter has no id")
	assert(letter.Event.ID != "", "newStoredDeadLetter: event has no id")
	event, err := newStoredEvent(letter.Event)
	if err != nil {
		return nil, err
	}
	return &storedDeadLetter{
		ID:               letter.ID,
		Event:            event,
		SubscriptionID:   letter.SubscriptionID,
		SubscriptionName: letter.SubscriptionName,
		Topic:            letter.Topic,
		Attempts:         letter.Attempts,
		Error:            letter.Error,
		Time:             letter.Time,
	}, nil
}

func (stored *storedDeadLetter) toDeadLetter() DeadLetter {
	letter := DeadLetter{
		ID:               stored.ID,
		SubscriptionID:   stored.SubscriptionID,
		SubscriptionName: stored.SubscriptionName,
		Topic:            stored.Topic,
		Attempts:         stored.Attempts,
		Error:            stored.Error,
		Time:             stored.Time,
	}
	if stored.Event != nil {
		letter.Event = stored.Event.toEvent()
	}
	return letter
}

// walRecord is a closed sum type: exactly one of the record kinds exists for
// each operation. Encoding and folding switch on the dynamic type, so invalid
// field combinations are not representable.
type walRecord interface {
	walOp() string
}

type putRecord struct {
	Event   *storedEvent
	Targets []string
}

func (putRecord) walOp() string { return "put" }

type ackRecord struct {
	ID     string
	Target string
}

func (ackRecord) walOp() string { return "ack" }

type deadRecord struct {
	Letter *storedDeadLetter
}

func (deadRecord) walOp() string { return "dead" }

type undeadRecord struct {
	ID string
}

func (undeadRecord) walOp() string { return "undead" }

type purgeDeadRecord struct{}

func (purgeDeadRecord) walOp() string { return "purge-dead" }

// walState is the pure result of decoding a WAL byte slice.
type walState struct {
	records    []walRecord
	truncateAt int64
	addNewline bool
}

// decodeWAL parses the WAL without touching the file system. A torn final
// record is reported through truncateAt so the caller can trim it; a corrupted
// complete record is a hard error.
func decodeWAL(data []byte) (walState, error) {
	state := walState{truncateAt: -1}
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
			record, err := decodeWALRecord(trimmed)
			if err != nil {
				if !complete {
					// A crash mid-append can leave a partial final record. Drop it
					// and keep everything that was fully written before it.
					state.truncateAt = offset
					break
				}
				return walState{}, fmt.Errorf("corrupt WAL at line %d: %w", line, err)
			}
			state.records = append(state.records, record)
		}
		offset = next
	}
	if state.truncateAt < 0 && int64(len(data)) > 0 && data[len(data)-1] != '\n' {
		state.addNewline = true
	}
	return state, nil
}

// decodeWALRecord is the pure per-line decoder. Unknown ops are corruption,
// not forward compatibility: the log is a closed set of facts.
func decodeWALRecord(raw []byte) (walRecord, error) {
	var header struct {
		Op string `json:"op"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, err
	}
	switch header.Op {
	case "put":
		var wire struct {
			Event   *storedEvent `json:"event"`
			Targets []string     `json:"targets"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return nil, err
		}
		if wire.Event == nil || wire.Event.ID == "" {
			return nil, errors.New("put record without an event id")
		}
		if len(wire.Targets) == 0 {
			return nil, errors.New("put record without targets")
		}
		return putRecord{Event: wire.Event, Targets: wire.Targets}, nil
	case "ack":
		var wire struct {
			ID     string `json:"id"`
			Target string `json:"target"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return nil, err
		}
		if wire.ID == "" || wire.Target == "" {
			return nil, errors.New("ack record without id/target")
		}
		return ackRecord{ID: wire.ID, Target: wire.Target}, nil
	case "dead":
		var wire struct {
			Dead *storedDeadLetter `json:"dead"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return nil, err
		}
		if wire.Dead == nil || wire.Dead.ID == "" {
			return nil, errors.New("dead record without a dead letter")
		}
		return deadRecord{Letter: wire.Dead}, nil
	case "undead":
		var wire struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return nil, err
		}
		if wire.ID == "" {
			return nil, errors.New("undead record without id")
		}
		return undeadRecord{ID: wire.ID}, nil
	case "purge-dead":
		return purgeDeadRecord{}, nil
	default:
		return nil, fmt.Errorf("unknown WAL op %q", header.Op)
	}
}

// walIndex is the pure fold of the log: unfinished durable work and dead
// letters, both keyed by ID. It is one value; the log is one append-only truth.
type walIndex struct {
	pending map[string]PendingRecord
	dead    map[string]DeadLetter
}

func newWALIndex() walIndex {
	return walIndex{
		pending: make(map[string]PendingRecord),
		dead:    make(map[string]DeadLetter),
	}
}

// foldWAL replays records into an index. It is a pure function: the input
// records are never modified and the returned maps are fresh.
func foldWAL(records []walRecord) walIndex {
	index := newWALIndex()
	for _, record := range records {
		applyWALRecord(&index, record)
	}
	return index
}

func applyWALRecord(index *walIndex, record walRecord) {
	switch typed := record.(type) {
	case putRecord:
		if typed.Event == nil || typed.Event.ID == "" {
			return
		}
		event := typed.Event.toEvent()
		current, ok := index.pending[event.ID]
		if !ok {
			current = PendingRecord{Event: event}
		}
		current.Targets = mergeTargets(current.Targets, typed.Targets)
		if len(current.Targets) == 0 {
			delete(index.pending, event.ID)
			return
		}
		index.pending[event.ID] = current

	case ackRecord:
		current, ok := index.pending[typed.ID]
		if !ok {
			return
		}
		current.Targets = withoutTarget(current.Targets, typed.Target)
		if len(current.Targets) == 0 {
			delete(index.pending, typed.ID)
			return
		}
		index.pending[typed.ID] = current

	case deadRecord:
		if typed.Letter == nil || typed.Letter.ID == "" {
			return
		}
		index.dead[typed.Letter.ID] = typed.Letter.toDeadLetter()

	case undeadRecord:
		delete(index.dead, typed.ID)

	case purgeDeadRecord:
		index.dead = make(map[string]DeadLetter)

	default:
		assert(false, "applyWALRecord: unknown record type %T", record)
	}
}

func loadWAL(path string) (walState, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return walState{truncateAt: -1}, nil
	}
	if err != nil {
		return walState{}, fmt.Errorf("eventbus: open store %q: %w", path, err)
	}
	state, err := decodeWAL(data)
	if err != nil {
		return walState{}, fmt.Errorf("eventbus: store %q: %w", path, err)
	}
	return state, nil
}

// FileStore is an append-only write-ahead log of pending durable deliveries.
// Every append is fsynced by default. Ack writes a tombstone; Compact rewrites
// the file with only the still-pending records.
//
// A FileStore must be used by a single process at a time (there is no cross
// process file lock). Long-running services should call Compact periodically
// because acknowledged records otherwise accumulate.
type FileStore struct {
	mu         sync.Mutex
	path       string
	file       *os.File
	pending    map[string]PendingRecord
	dead       map[string]DeadLetter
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
	index := foldWAL(state.records)
	assert(index.pending != nil && index.dead != nil, "OpenFileStore: nil folded index")
	return &FileStore{
		path:       path,
		file:       file,
		pending:    index.pending,
		dead:       index.dead,
		syncWrites: cfg.syncWrites,
		offset:     info.Size(),
	}, nil
}

// Append implements Store.
func (f *FileStore) Append(event Event, targets []string) error {
	if event.ID == "" {
		return errors.New("eventbus: event has no ID")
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
	if err := f.writeLocked(putRecord{Event: stored, Targets: normalized}); err != nil {
		return err
	}
	record, ok := f.pending[event.ID]
	if !ok {
		record = PendingRecord{Event: event}
	}
	record.Targets = mergeTargets(record.Targets, normalized)
	assert(len(record.Targets) > 0, "FileStore.Append: empty target list after merge")
	f.pending[event.ID] = record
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
	record, ok := f.pending[eventID]
	if !ok || !containsString(record.Targets, target) {
		// Nothing to acknowledge: avoid writing useless tombstones.
		return nil
	}
	if err := f.writeLocked(ackRecord{ID: eventID, Target: target}); err != nil {
		return err
	}
	record.Targets = withoutTarget(record.Targets, target)
	assert(len(record.Targets) < len(f.pending[eventID].Targets), "FileStore.Ack: target was not removed")
	if len(record.Targets) == 0 {
		delete(f.pending, eventID)
		return nil
	}
	f.pending[eventID] = record
	return nil
}

// encodeWALRecord is the pure encoder for one log line. Each case writes only
// the fields that belong to that operation.
func encodeWALRecord(record walRecord) ([]byte, error) {
	assert(record != nil, "encodeWALRecord: nil record")
	var wire any
	switch typed := record.(type) {
	case putRecord:
		assert(typed.Event != nil, "encodeWALRecord: put without event")
		assert(typed.Event.ID != "", "encodeWALRecord: put event has no id")
		assert(len(typed.Targets) > 0, "encodeWALRecord: put without targets")
		wire = struct {
			Op      string       `json:"op"`
			Event   *storedEvent `json:"event"`
			Targets []string     `json:"targets"`
		}{Op: typed.walOp(), Event: typed.Event, Targets: typed.Targets}
	case ackRecord:
		assert(typed.ID != "" && typed.Target != "", "encodeWALRecord: ack without id/target")
		wire = struct {
			Op     string `json:"op"`
			ID     string `json:"id"`
			Target string `json:"target"`
		}{Op: typed.walOp(), ID: typed.ID, Target: typed.Target}
	case deadRecord:
		assert(typed.Letter != nil, "encodeWALRecord: dead without dead letter")
		assert(typed.Letter.ID != "", "encodeWALRecord: dead letter has no id")
		wire = struct {
			Op   string            `json:"op"`
			Dead *storedDeadLetter `json:"dead"`
		}{Op: typed.walOp(), Dead: typed.Letter}
	case undeadRecord:
		assert(typed.ID != "", "encodeWALRecord: undead without id")
		wire = struct {
			Op string `json:"op"`
			ID string `json:"id"`
		}{Op: typed.walOp(), ID: typed.ID}
	case purgeDeadRecord:
		wire = struct {
			Op string `json:"op"`
		}{Op: typed.walOp()}
	default:
		assert(false, "encodeWALRecord: unknown record type %T", record)
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		return nil, fmt.Errorf("eventbus: encode store record: %w", err)
	}
	return append(raw, '\n'), nil
}

// AppendDeadLetter implements DeadLetterStore.
func (f *FileStore) AppendDeadLetter(letter DeadLetter) error {
	if letter.ID == "" {
		return errors.New("eventbus: dead letter has no ID")
	}
	stored, err := newStoredDeadLetter(letter)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.file == nil {
		return ErrStoreClosed
	}
	if err := f.writeLocked(deadRecord{Letter: stored}); err != nil {
		return err
	}
	f.dead[letter.ID] = letter
	return nil
}

// PendingDeadLetters implements DeadLetterStore.
func (f *FileStore) PendingDeadLetters(ctx context.Context) ([]DeadLetter, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	letters := make([]DeadLetter, 0, len(f.dead))
	for _, letter := range f.dead {
		letters = append(letters, letter)
	}
	sortDeadLetters(letters)
	return letters, nil
}

// GetDeadLetter implements DeadLetterStore.
func (f *FileStore) GetDeadLetter(id string) (DeadLetter, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	letter, ok := f.dead[id]
	return letter, ok
}

// RemoveDeadLetter implements DeadLetterStore.
func (f *FileStore) RemoveDeadLetter(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.file == nil {
		return ErrStoreClosed
	}
	if _, ok := f.dead[id]; !ok {
		return nil
	}
	if err := f.writeLocked(undeadRecord{ID: id}); err != nil {
		return err
	}
	delete(f.dead, id)
	return nil
}

// PurgeDeadLetters implements DeadLetterStore.
func (f *FileStore) PurgeDeadLetters() (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.file == nil {
		return 0, ErrStoreClosed
	}
	count := len(f.dead)
	if count == 0 {
		return 0, nil
	}
	if err := f.writeLocked(purgeDeadRecord{}); err != nil {
		return 0, err
	}
	f.dead = make(map[string]DeadLetter)
	return count, nil
}

// CountDeadLetters implements DeadLetterStore.
func (f *FileStore) CountDeadLetters() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.dead)
}

func (f *FileStore) writeLocked(record walRecord) error {
	assert(f.file != nil, "FileStore.writeLocked: nil file")
	assert(f.offset >= 0, "FileStore.writeLocked: negative offset %d", f.offset)
	raw, err := encodeWALRecord(record)
	if err != nil {
		return err
	}

	written, writeErr := f.file.Write(raw)
	if writeErr == nil && written != len(raw) {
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
	records := make([]PendingRecord, 0, len(f.pending))
	for _, record := range f.pending {
		records = append(records, PendingRecord{
			Event:   record.Event,
			Targets: append([]string(nil), record.Targets...),
		})
	}
	sortPending(records)
	return records, nil
}

// Compact rewrites the WAL with only pending records, dropping acknowledged
// tombstones. It is safe to call while the store is open. Compaction is O(file
// size) and stops writes while it runs, so schedule it at a quiet moment.
func (f *FileStore) Compact() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.file == nil {
		return ErrStoreClosed
	}

	records := make([]PendingRecord, 0, len(f.pending))
	for _, record := range f.pending {
		records = append(records, record)
	}
	sortPending(records)

	tmpPath := f.path + ".compact"
	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("eventbus: create compact file: %w", err)
	}
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}

	writer := bufio.NewWriter(tmp)
	for _, record := range records {
		stored, err := newStoredEvent(record.Event)
		if err != nil {
			cleanup()
			return err
		}
		entry := putRecord{
			Event:   stored,
			Targets: append([]string(nil), record.Targets...),
		}
		raw, err := encodeWALRecord(entry)
		if err != nil {
			cleanup()
			return err
		}
		if _, err := writer.Write(raw); err != nil {
			cleanup()
			return fmt.Errorf("eventbus: write compact file: %w", err)
		}
	}
	deadLetters := make([]DeadLetter, 0, len(f.dead))
	for _, letter := range f.dead {
		deadLetters = append(deadLetters, letter)
	}
	sortDeadLetters(deadLetters)
	for _, letter := range deadLetters {
		stored, err := newStoredDeadLetter(letter)
		if err != nil {
			cleanup()
			return err
		}
		raw, err := encodeWALRecord(deadRecord{Letter: stored})
		if err != nil {
			cleanup()
			return err
		}
		if _, err := writer.Write(raw); err != nil {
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
		_ = os.Remove(tmpPath)
		return fmt.Errorf("eventbus: close compact file: %w", err)
	}

	// Close the old handle before renaming for portability (Windows refuses to
	// replace an open file). If the rename fails, reopen the original file.
	if err := f.file.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("eventbus: close store before compact: %w", err)
	}
	if err := os.Rename(tmpPath, f.path); err != nil {
		_ = os.Remove(tmpPath)
		if reopened, reopenErr := os.OpenFile(f.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); reopenErr == nil {
			f.file = reopened
		} else {
			f.file = nil
			f.closed = true
		}
		return fmt.Errorf("eventbus: replace store: %w", err)
	}
	// Best effort: make the rename durable where directory fsync is supported.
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
