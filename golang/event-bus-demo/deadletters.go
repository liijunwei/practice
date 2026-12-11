package eventbus

import (
	"context"
	"log/slog"
)

// deadLetterService is the edge that owns dead-letter dispositions. If the
// configured Store implements DeadLetterStore, the dead letter lives in the same
// append-only log as durable pending work; otherwise (or on store failure) it
// falls back to a bounded in-memory queue.
type deadLetterService struct {
	log    *slog.Logger
	memory *deadLetterQueue
	store  DeadLetterStore
	onDead func(DeadLetter)
}

func newDeadLetterService(log *slog.Logger, store Store, capacity int, onDead func(DeadLetter)) *deadLetterService {
	var deadStore DeadLetterStore
	if store != nil {
		deadStore, _ = store.(DeadLetterStore)
	}
	return &deadLetterService{
		log:    log,
		memory: newDeadLetterQueue(capacity, onDead),
		store:  deadStore,
		onDead: onDead,
	}
}

func (s *deadLetterService) add(letter DeadLetter) {
	assert(letter.Event.ID != "", "deadLetterService.add: event has no id")
	assert(letter.SubscriptionID != "", "deadLetterService.add: subscription has no id")
	if letter.ID == "" {
		letter.ID = NewID()
	}
	if s.store != nil {
		if err := s.store.AppendDeadLetter(letter); err == nil {
			s.notify(letter)
			return
		} else {
			s.log.Error("failed to persist dead letter, using memory fallback",
				"event_id", letter.Event.ID, "error", err)
		}
	}
	s.memory.add(letter)
}

func (s *deadLetterService) list() []DeadLetter {
	letters := s.memory.list()
	if s.store != nil {
		stored, err := s.store.PendingDeadLetters(context.Background())
		if err != nil {
			s.log.Error("failed to read dead letters from store", "error", err)
		} else {
			letters = append(letters, stored...)
		}
	}
	sortDeadLetters(letters)
	return letters
}

func (s *deadLetterService) count() int {
	count := s.memory.len()
	if s.store != nil {
		count += s.store.CountDeadLetters()
	}
	return count
}

func (s *deadLetterService) get(id string) (DeadLetter, bool) {
	assert(id != "", "deadLetterService.get: empty id")
	if letter, ok := s.memory.get(id); ok {
		return letter, true
	}
	if s.store != nil {
		if letter, ok := s.store.GetDeadLetter(id); ok {
			return letter, true
		}
	}
	return DeadLetter{}, false
}

func (s *deadLetterService) remove(id string) bool {
	assert(id != "", "deadLetterService.remove: empty id")
	if s.memory.remove(id) {
		return true
	}
	if s.store != nil {
		if err := s.store.RemoveDeadLetter(id); err != nil {
			s.log.Error("failed to remove dead letter from store", "id", id, "error", err)
			return false
		}
		return true
	}
	return false
}

func (s *deadLetterService) purge() int {
	count := s.memory.purge()
	if s.store != nil {
		removed, err := s.store.PurgeDeadLetters()
		if err != nil {
			s.log.Error("failed to purge dead letters from store", "error", err)
		} else {
			count += removed
		}
	}
	return count
}

func (s *deadLetterService) dropped() uint64 { return s.memory.droppedCount() }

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
