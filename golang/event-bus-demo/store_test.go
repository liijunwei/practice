package eventbus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMemoryStore(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	event := NewEvent("mem.demo", "payload")

	if err := store.Append(event, []string{"a", "b"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	pending, err := store.Pending(ctx)
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || len(pending[0].Targets) != 2 {
		t.Fatalf("unexpected pending: %+v", pending)
	}

	if err := store.Ack(event.ID, "a"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	pending, _ = store.Pending(ctx)
	if len(pending) != 1 || len(pending[0].Targets) != 1 || pending[0].Targets[0] != "b" {
		t.Fatalf("unexpected pending after ack: %+v", pending)
	}
	if err := store.Ack(event.ID, "b"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	pending, _ = store.Pending(ctx)
	if len(pending) != 0 {
		t.Fatalf("pending=%d, want 0", len(pending))
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := store.Append(event, []string{"a"}); !errors.Is(err, ErrStoreClosed) {
		t.Fatalf("append after close: %v", err)
	}
}

func TestFileStoreAckAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "events.wal")
	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	event := NewEvent("file.demo", struct {
		Name string `json:"name"`
	}{Name: "first"})
	if err := store.Append(event, []string{"durable-a", "durable-b"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := store.Ack(event.ID, "durable-a"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	pending, err := reopened.Pending(context.Background())
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || len(pending[0].Targets) != 1 || pending[0].Targets[0] != "durable-b" {
		t.Fatalf("unexpected pending: %+v", pending)
	}
	var payload struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(pending[0].Event.Payload.(json.RawMessage), &payload); err != nil {
		t.Fatalf("payload type %T: %v", pending[0].Event.Payload, err)
	}
	if payload.Name != "first" {
		t.Fatalf("payload=%+v", payload)
	}
	if _, err := Decode[struct {
		Name string `json:"name"`
	}](pending[0].Event); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if err := reopened.Ack(event.ID, "durable-b"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if reopened.Len() != 0 {
		t.Fatalf("len=%d, want 0", reopened.Len())
	}
}

func TestFileStoreCompact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.wal")
	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	for i := 0; i < 5; i++ {
		event := NewEvent("compact.demo", map[string]int{"i": i})
		if err := store.Append(event, []string{"worker"}); err != nil {
			t.Fatalf("append: %v", err)
		}
		if err := store.Ack(event.ID, "worker"); err != nil {
			t.Fatalf("ack: %v", err)
		}
	}
	pendingEvent := NewEvent("compact.demo", map[string]int{"i": 99})
	if err := store.Append(pendingEvent, []string{"worker"}); err != nil {
		t.Fatalf("append: %v", err)
	}

	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if err := store.Compact(); err != nil {
		t.Fatalf("compact: %v", err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if after.Size() >= before.Size() {
		t.Fatalf("compaction did not shrink the WAL: %d -> %d", before.Size(), after.Size())
	}

	pending, err := store.Pending(context.Background())
	if err != nil {
		t.Fatalf("pending: %v", err)
	}
	if len(pending) != 1 || pending[0].Event.ID != pendingEvent.ID {
		t.Fatalf("unexpected pending after compact: %+v", pending)
	}
	if len(pending[0].Targets) != 1 || pending[0].Targets[0] != "worker" {
		t.Fatalf("unexpected targets: %+v", pending[0].Targets)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	pending, _ = reopened.Pending(context.Background())
	if len(pending) != 1 {
		t.Fatalf("pending after reopen=%d, want 1", len(pending))
	}
}

func TestFileStoreCorruptWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.wal")
	if err := os.WriteFile(path, []byte("{not json}\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := OpenFileStore(path); err == nil {
		t.Fatal("expected error opening corrupt WAL")
	}
}

func TestFileStoreSyncDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nosync.wal")
	store, err := OpenFileStore(path, WithStoreSync(false))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()
	event := NewEvent("nosync.demo", "x")
	if err := store.Append(event, []string{"a"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if store.Len() != 1 {
		t.Fatalf("len=%d, want 1", store.Len())
	}
}

func TestSortRecordsStable(t *testing.T) {
	now := time.Now()
	records := []PendingRecord{
		{Event: &Event{ID: "b", Timestamp: now.Add(time.Second)}},
		{Event: &Event{ID: "a", Timestamp: now}},
		{Event: &Event{ID: "c", Timestamp: now}},
	}
	sortRecords(records)
	want := []string{"a", "c", "b"}
	for i := range want {
		if records[i].Event.ID != want[i] {
			t.Fatalf("order=%v, want %v", []string{records[0].Event.ID, records[1].Event.ID, records[2].Event.ID}, want)
		}
	}
}

func TestFileStoreTornTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "torn.wal")
	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	event := NewEvent("torn.demo", "complete")
	if err := store.Append(event, []string{"worker"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Simulate a crash in the middle of the next append.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatalf("open append: %v", err)
	}
	if _, err := file.WriteString(`{"op":"put","event":{"id":"torn`); err != nil {
		t.Fatalf("write partial: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close partial: %v", err)
	}

	reopened, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Len() != 1 {
		t.Fatalf("pending=%d, want 1", reopened.Len())
	}
	second := NewEvent("torn.demo", "after-recovery")
	if err := reopened.Append(second, []string{"worker"}); err != nil {
		t.Fatalf("append after recovery: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	again, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen again: %v", err)
	}
	defer again.Close()
	if again.Len() != 2 {
		t.Fatalf("pending=%d, want 2", again.Len())
	}
}

func TestFileStoreTerminatesMissingNewline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nonewline.wal")
	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	event := NewEvent("newline.demo", "first")
	if err := store.Append(event, []string{"worker"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	data = bytes.TrimSuffix(data, []byte("\n"))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	reopened, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Len() != 1 {
		t.Fatalf("pending=%d, want 1", reopened.Len())
	}
	second := NewEvent("newline.demo", "second")
	if err := reopened.Append(second, []string{"worker"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	again, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("reopen again: %v", err)
	}
	defer again.Close()
	if again.Len() != 2 {
		t.Fatalf("pending=%d, want 2", again.Len())
	}
}

func TestFileStoreAckUnknownDoesNotGrowWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ack.wal")
	store, err := OpenFileStore(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer store.Close()

	event := NewEvent("ack.demo", "x")
	if err := store.Append(event, []string{"worker"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	if err := store.Ack("missing-event", "worker"); err != nil {
		t.Fatalf("ack unknown event: %v", err)
	}
	if err := store.Ack(event.ID, "missing-target"); err != nil {
		t.Fatalf("ack unknown target: %v", err)
	}
	unchanged, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if unchanged.Size() != before.Size() {
		t.Fatalf("unknown acks grew the WAL: %d -> %d", before.Size(), unchanged.Size())
	}

	if err := store.Ack(event.ID, "worker"); err != nil {
		t.Fatalf("ack: %v", err)
	}
	acked, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if acked.Size() <= unchanged.Size() {
		t.Fatalf("real ack did not write a tombstone: %d -> %d", unchanged.Size(), acked.Size())
	}
	if err := store.Ack(event.ID, "worker"); err != nil {
		t.Fatalf("second ack: %v", err)
	}
	again, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if again.Size() != acked.Size() {
		t.Fatalf("duplicate ack grew the WAL: %d -> %d", acked.Size(), again.Size())
	}
}
