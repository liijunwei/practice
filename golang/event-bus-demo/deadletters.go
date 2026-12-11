package eventbus

import (
	"context"
	"log/slog"
)

// deadLetterSink is the single place where dead letters live. Exactly one sink
// is selected at construction: the durable store when it supports dead letters,
// otherwise the bounded memory queue.
type deadLetterSink interface {
	add(DeadLetter) error
	list() []DeadLetter
	count() int
	get(id string) (DeadLetter, bool)
	remove(id string) bool
	purge() int
	dropped() uint64
}

type memoryDeadLetters struct {
	queue *deadLetterQueue
}

func (m *memoryDeadLetters) add(letter DeadLetter) error {
	m.queue.add(letter)
	return nil
}

func (m *memoryDeadLetters) list() []DeadLetter {
	letters := m.queue.list()
	sortDeadLetters(letters)
	return letters
}

func (m *memoryDeadLetters) count() int { return m.queue.len() }

func (m *memoryDeadLetters) get(id string) (DeadLetter, bool) { return m.queue.get(id) }

func (m *memoryDeadLetters) remove(id string) bool { return m.queue.remove(id) }

func (m *memoryDeadLetters) purge() int { return m.queue.purge() }

func (m *memoryDeadLetters) dropped() uint64 { return m.queue.droppedCount() }

type storeDeadLetters struct {
	store DeadLetterStore
	log   *slog.Logger
}

func (s *storeDeadLetters) add(letter DeadLetter) error { return s.store.AppendDeadLetter(letter) }

func (s *storeDeadLetters) list() []DeadLetter {
	letters, err := s.store.PendingDeadLetters(context.Background())
	if err != nil {
		s.log.Error("failed to read dead letters from store", "error", err)
		return nil
	}
	sortDeadLetters(letters)
	return letters
}

func (s *storeDeadLetters) count() int { return s.store.CountDeadLetters() }

func (s *storeDeadLetters) get(id string) (DeadLetter, bool) { return s.store.GetDeadLetter(id) }

func (s *storeDeadLetters) remove(id string) bool {
	if err := s.store.RemoveDeadLetter(id); err != nil {
		s.log.Error("failed to remove dead letter from store", "id", id, "error", err)
		return false
	}
	return true
}

func (s *storeDeadLetters) purge() int {
	removed, err := s.store.PurgeDeadLetters()
	if err != nil {
		s.log.Error("failed to purge dead letters from store", "error", err)
		return 0
	}
	return removed
}

func (s *storeDeadLetters) dropped() uint64 { return 0 }

// deadLetterService owns the selected sink and the callback. It does not merge
// two sources: a dead letter is either in the durable log or in memory.
type deadLetterService struct {
	sink   deadLetterSink
	onDead func(DeadLetter)
	log    *slog.Logger
}

func newDeadLetterService(log *slog.Logger, store Store, capacity int, onDead func(DeadLetter)) *deadLetterService {
	var sink deadLetterSink
	if store != nil {
		if deadStore, ok := store.(DeadLetterStore); ok {
			sink = &storeDeadLetters{store: deadStore, log: log}
		}
	}
	if sink == nil {
		sink = &memoryDeadLetters{queue: newDeadLetterQueue(capacity)}
	}
	return &deadLetterService{sink: sink, onDead: onDead, log: log}
}

func (s *deadLetterService) add(letter DeadLetter) error {
	assert(letter.Event.ID != "", "deadLetterService.add: event has no id")
	assert(letter.SubscriptionID != "", "deadLetterService.add: subscription has no id")
	if letter.ID == "" {
		letter.ID = NewID()
	}
	if err := s.sink.add(letter); err != nil {
		return err
	}
	s.notify(letter)
	return nil
}

func (s *deadLetterService) list() []DeadLetter { return s.sink.list() }

func (s *deadLetterService) count() int { return s.sink.count() }

func (s *deadLetterService) get(id string) (DeadLetter, bool) {
	assert(id != "", "deadLetterService.get: empty id")
	return s.sink.get(id)
}

func (s *deadLetterService) remove(id string) bool {
	assert(id != "", "deadLetterService.remove: empty id")
	return s.sink.remove(id)
}

func (s *deadLetterService) purge() int { return s.sink.purge() }

func (s *deadLetterService) dropped() uint64 { return s.sink.dropped() }

func (s *deadLetterService) notify(letter DeadLetter) {
	if s.onDead == nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			s.log.Error("dead-letter callback panicked", "event_id", letter.Event.ID, "panic", recovered)
		}
	}()
	s.onDead(letter)
}
