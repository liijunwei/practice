package eventbus

import (
	"container/heap"
	"sync"
	"sync/atomic"
	"time"
)

// ScheduleID is the identity of one scheduled retry. Time is a value; identity
// is what makes it cancellable.
type ScheduleID uint64

// Scheduled is one retry waiting for its due time. The scheduler owns the heap;
// the worker owns the wait.
type Scheduled struct {
	ID       ScheduleID
	Delivery Delivery
	DueAt    time.Time
}

// ScheduleWait is the edge handle returned to the waiting worker. Due and
// Canceled are mutually exclusive: exactly one of them is closed.
type ScheduleWait struct {
	ID       ScheduleID
	Due      <-chan struct{}
	Canceled <-chan struct{}
}

type scheduledEntry struct {
	scheduled Scheduled
	seq       uint64
	index     int
	due       chan struct{}
	canceled  chan struct{}
}

type scheduledHeap []*scheduledEntry

func (h scheduledHeap) Len() int { return len(h) }
func (h scheduledHeap) Less(i, j int) bool {
	if h[i].scheduled.DueAt.Equal(h[j].scheduled.DueAt) {
		return h[i].seq < h[j].seq
	}
	return h[i].scheduled.DueAt.Before(h[j].scheduled.DueAt)
}
func (h scheduledHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}
func (h *scheduledHeap) Push(x any) {
	entry := x.(*scheduledEntry)
	entry.index = len(*h)
	*h = append(*h, entry)
}
func (h *scheduledHeap) Pop() any {
	old := *h
	n := len(old)
	entry := old[n-1]
	old[n-1] = nil
	entry.index = -1
	*h = old[:n-1]
	return entry
}

// scheduler is an edge service: it turns a Scheduled value into a due signal at
// the right time, and supports cancellation by identity. A single goroutine
// owns the heap and the timer.
type scheduler struct {
	clock    Clock
	mu       sync.Mutex
	queue    scheduledHeap
	entries  map[ScheduleID]*scheduledEntry
	nextID   ScheduleID
	closed   bool
	wake     chan struct{}
	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
	pending  atomic.Int64
}

func newScheduler(clock Clock) *scheduler {
	return &scheduler{
		clock:   clock,
		entries: make(map[ScheduleID]*scheduledEntry),
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
}

func (s *scheduler) start() { go s.run() }

// Schedule adds a retry and returns a wait handle. The scheduler does not block
// the caller.
func (s *scheduler) Schedule(delivery Delivery, dueAt time.Time) ScheduleWait {
	assert(delivery.Event.ID != "", "scheduler.Schedule: delivery has no event id")
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		due := make(chan struct{})
		canceled := make(chan struct{})
		close(canceled)
		return ScheduleWait{Due: due, Canceled: canceled}
	}

	s.nextID++
	id := s.nextID
	entry := &scheduledEntry{
		scheduled: Scheduled{ID: id, Delivery: delivery, DueAt: dueAt},
		seq:       uint64(id),
		due:       make(chan struct{}),
		canceled:  make(chan struct{}),
	}
	heap.Push(&s.queue, entry)
	s.entries[id] = entry
	s.pending.Add(1)
	s.mu.Unlock()

	s.wakeup()
	return ScheduleWait{ID: id, Due: entry.due, Canceled: entry.canceled}
}

// Cancel removes a scheduled retry and closes its canceled channel. It is
// idempotent for an already-fired or already-cancelled ID.
func (s *scheduler) Cancel(id ScheduleID) bool {
	s.mu.Lock()
	entry, ok := s.entries[id]
	if !ok {
		s.mu.Unlock()
		return false
	}
	heap.Remove(&s.queue, entry.index)
	delete(s.entries, id)
	s.pending.Add(-1)
	assert(s.pending.Load() >= 0, "scheduler.Cancel: pending count underflow")
	close(entry.canceled)
	s.mu.Unlock()

	s.wakeup()
	return true
}

func (s *scheduler) wakeup() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *scheduler) pendingCount() int { return int(s.pending.Load()) }

func (s *scheduler) run() {
	defer close(s.done)
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return
		}
		if len(s.queue) == 0 {
			s.mu.Unlock()
			select {
			case <-s.wake:
				continue
			case <-s.stop:
				s.shutdown()
				return
			}
		}

		assert(len(s.queue) > 0, "scheduler.run: empty queue after length check")
		next := s.queue[0]
		assert(next != nil && next.due != nil && next.canceled != nil, "scheduler.run: invalid queue entry")
		now := s.clock.Now()
		if !next.scheduled.DueAt.After(now) {
			heap.Pop(&s.queue)
			delete(s.entries, next.scheduled.ID)
			s.pending.Add(-1)
			assert(s.pending.Load() >= 0, "scheduler: pending count underflow")
			close(next.due)
			s.mu.Unlock()
			continue
		}
		wait := next.scheduled.DueAt.Sub(now)
		s.mu.Unlock()

		timer := s.clock.NewTimer(wait)
		assert(timer != nil, "scheduler.run: clock returned a nil timer")
		select {
		case <-timer.C():
		case <-s.wake:
			timer.Stop()
		case <-s.stop:
			timer.Stop()
			s.shutdown()
			return
		}
	}
}

func (s *scheduler) shutdown() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	assert(int64(len(s.queue)) == s.pending.Load(), "scheduler.shutdown: queue/pending mismatch")
	assert(len(s.entries) == len(s.queue), "scheduler.shutdown: entry/queue mismatch")
	s.closed = true
	for len(s.queue) > 0 {
		entry := heap.Pop(&s.queue).(*scheduledEntry)
		delete(s.entries, entry.scheduled.ID)
		s.pending.Add(-1)
		assert(s.pending.Load() >= 0, "scheduler.shutdown: pending count underflow")
		close(entry.canceled)
	}
	assert(s.pending.Load() == 0, "scheduler.shutdown: pending count not drained")
	assert(len(s.entries) == 0, "scheduler.shutdown: entries not drained")
	s.mu.Unlock()
}

func (s *scheduler) close() {
	s.stopOnce.Do(func() { close(s.stop) })
	<-s.done
}

// snapshot is for tests and diagnostics: it returns the pending Scheduled values.
func (s *scheduler) snapshot() []Scheduled {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Scheduled, 0, len(s.queue))
	for _, entry := range s.queue {
		out = append(out, entry.scheduled)
	}
	return out
}
