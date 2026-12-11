package eventbus

import "time"

// Timer is the edge's cancellable timer. Unlike time.After, Stop releases the
// runtime timer when a schedule is recomputed or cancelled.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// Clock is the edge's view of time. Injecting it makes retries and timestamps
// deterministic in tests.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) NewTimer(d time.Duration) Timer {
	return realTimer{timer: time.NewTimer(d)}
}

type realTimer struct{ timer *time.Timer }

func (t realTimer) C() <-chan time.Time { return t.timer.C }
func (t realTimer) Stop() bool          { return t.timer.Stop() }
