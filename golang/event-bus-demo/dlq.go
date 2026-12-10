package eventbus

import (
	"sync"
	"time"
)

// DeadLetter is a delivery that exhausted its retries and was parked for
// inspection or replay instead of being lost.
type DeadLetter struct {
	ID               string
	Event            *Event
	SubscriptionID   string
	SubscriptionName string
	Topic            string
	Attempts         int
	Error            string
	Time             time.Time
}

type deadLetterQueue struct {
	mu       sync.Mutex
	capacity int
	items    []DeadLetter
	dropped  uint64
	onDead   func(DeadLetter)
}

func newDeadLetterQueue(capacity int, onDead func(DeadLetter)) *deadLetterQueue {
	if capacity <= 0 {
		capacity = 1024
	}
	return &deadLetterQueue{capacity: capacity, onDead: onDead}
}

func (q *deadLetterQueue) add(dl DeadLetter) {
	dl.ID = NewID()
	dl.Time = time.Now()
	dl.Event = dl.Event.Clone()

	q.mu.Lock()
	if len(q.items) >= q.capacity {
		copy(q.items, q.items[1:])
		q.items[len(q.items)-1] = dl
		q.dropped++
	} else {
		q.items = append(q.items, dl)
	}
	q.mu.Unlock()

	if q.onDead != nil {
		func() {
			defer func() { _ = recover() }()
			q.onDead(dl)
		}()
	}
}

func (q *deadLetterQueue) list() []DeadLetter {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]DeadLetter, len(q.items))
	for i, dl := range q.items {
		out[i] = dl
		out[i].Event = dl.Event.Clone()
	}
	return out
}

func (q *deadLetterQueue) get(id string) (DeadLetter, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, dl := range q.items {
		if dl.ID == id {
			cp := dl
			cp.Event = dl.Event.Clone()
			return cp, true
		}
	}
	return DeadLetter{}, false
}

func (q *deadLetterQueue) remove(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, dl := range q.items {
		if dl.ID == id {
			q.items = append(q.items[:i], q.items[i+1:]...)
			return true
		}
	}
	return false
}

func (q *deadLetterQueue) purge() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(q.items)
	q.items = nil
	return n
}

func (q *deadLetterQueue) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

func (q *deadLetterQueue) droppedCount() uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropped
}
