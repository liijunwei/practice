package eventbus

import (
	"context"
	"sync"
	"sync/atomic"
)

// lifecycle is the edge that owns process lifecycle: accepting publishes,
// tracking publishers, and draining or cancelling workers. It contains no
// routing or delivery policy.
type lifecycle struct {
	mu         sync.RWMutex
	closed     atomic.Bool
	publishers sync.WaitGroup
	stopCh     chan struct{}
	workerStop chan struct{}
	runCtx     context.Context
	cancel     context.CancelFunc
	workers    sync.WaitGroup
}

func newLifecycle() *lifecycle {
	ctx, cancel := context.WithCancel(context.Background())
	lifecycle := &lifecycle{
		stopCh:     make(chan struct{}),
		workerStop: make(chan struct{}),
		runCtx:     ctx,
		cancel:     cancel,
	}
	assert(lifecycle.stopCh != nil, "newLifecycle: nil stop channel")
	assert(lifecycle.workerStop != nil, "newLifecycle: nil worker stop channel")
	assert(lifecycle.runCtx != nil, "newLifecycle: nil run context")
	return lifecycle
}

// beginPublish reserves a publisher slot. It holds the read lock across
// publishers.Add so Shutdown's Add/Wait handshake is safe.
func (l *lifecycle) beginPublish() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed.Load() {
		return false
	}
	l.publishers.Add(1)
	return true
}

func (l *lifecycle) endPublish() { l.publishers.Done() }

// beginSubscribe holds the read lock until the returned release is called. A
// subscriber must add all of its workers before releasing.
func (l *lifecycle) beginSubscribe() (release func(), ok bool) {
	l.mu.RLock()
	if l.closed.Load() {
		l.mu.RUnlock()
		return nil, false
	}
	return l.mu.RUnlock, true
}

func (l *lifecycle) stopAccepting() {
	l.mu.Lock()
	if l.closed.CompareAndSwap(false, true) {
		close(l.stopCh)
	}
	l.mu.Unlock()
}

func (l *lifecycle) isClosed() bool { return l.closed.Load() }

func (l *lifecycle) done() <-chan struct{} { return l.stopCh }

func (l *lifecycle) stopWorkers() { close(l.workerStop) }

func (l *lifecycle) addWorker() { l.workers.Add(1) }

func (l *lifecycle) workerDone() { l.workers.Done() }

func (l *lifecycle) cancelAll() { l.cancel() }

func (l *lifecycle) waitPublishers(ctx context.Context) error {
	return waitGroup(ctx, &l.publishers)
}

func (l *lifecycle) waitPublishersForever() { l.publishers.Wait() }

func (l *lifecycle) waitWorkers(ctx context.Context) error {
	return waitGroup(ctx, &l.workers)
}

func (l *lifecycle) waitWorkersForever() { l.workers.Wait() }
