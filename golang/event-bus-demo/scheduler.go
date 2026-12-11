package eventbus

import (
	"container/heap"
	"sync"
	"sync/atomic"
	"time"
)

// Scheduled is one retry waiting for its due time. It is a value: the scheduler
// owns the heap, the worker owns the wait.
type Scheduled struct {
	Delivery Delivery
	DueAt    time.Time
}

type scheduledEntry struct {
	scheduled Scheduled
	seq       uint64
	ready     chan struct{}
}

type scheduledHeap []*scheduledEntry

func (h scheduledHeap) Len() int { return len(h) }
func (h scheduledHeap) Less(i, j int) bool {
	if h[i].scheduled.DueAt.Equal(h[j].scheduled.DueAt) {
		return h[i].seq < h[j].seq
	}
	return h[i].scheduled.DueAt.Before(h[j].scheduled.DueAt)
}
func (h scheduledHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *scheduledHeap) Push(x any)   { *h = append(*h, x.(*scheduledEntry)) }
func (h *scheduledHeap) Pop() any {
	old := *h
	n := len(old)
	entry := old[n-1]
	old[n-1] = nil
	*h = old[:n-1]
	return entry
}

// scheduler is an edge service: it turns a Scheduled value into a closed ready
// channel at the right time. A single goroutine owns the heap and the timer.
type scheduler struct {
	clock    Clock
	mu       sync.Mutex
	queue    scheduledHeap
	seq      uint64
	closed   bool
	wake     chan struct{}
	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
	pending  atomic.Int64
}

func newScheduler(clock Clock) *scheduler {
	return &scheduler{
		clock: clock,
		wake:  make(chan struct{}, 1),
		stop:  make(chan struct{}),
		done:  make(chan struct{}),
	}
}

func (s *scheduler) start() { go s.run() }

// Schedule adds scheduled to the heap and returns a channel closed when it is
// due. The scheduler does not block the caller.
func (s *scheduler) Schedule(scheduled Scheduled) <-chan struct{} {
	assert(scheduled.Delivery.Event.ID != "", "scheduler.Schedule: delivery has no event id")
	entry := &scheduledEntry{scheduled: scheduled, ready: make(chan struct{})}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		close(entry.ready)
		return entry.ready
	}
	s.seq++
	entry.seq = s.seq
	heap.Push(&s.queue, entry)
	s.pending.Add(1)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return entry.ready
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
		assert(next != nil && next.ready != nil, "scheduler.run: invalid queue entry")
		now := s.clock.Now()
		if !next.scheduled.DueAt.After(now) {
			heap.Pop(&s.queue)
			s.pending.Add(-1)
			assert(s.pending.Load() >= 0, "scheduler: pending count underflow")
			close(next.ready)
			s.mu.Unlock()
			continue
		}
		wait := next.scheduled.DueAt.Sub(now)
		s.mu.Unlock()

		timer := s.clock.After(wait)
		select {
		case <-timer:
		case <-s.wake:
		case <-s.stop:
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
	s.closed = true
	for len(s.queue) > 0 {
		entry := heap.Pop(&s.queue).(*scheduledEntry)
		s.pending.Add(-1)
		assert(s.pending.Load() >= 0, "scheduler.shutdown: pending count underflow")
		close(entry.ready)
	}
	assert(s.pending.Load() == 0, "scheduler.shutdown: pending count not drained")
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
