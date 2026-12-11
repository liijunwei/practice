package eventbus

import (
	"math"
	"time"
)

// RetryPolicy is an immutable description of how failed deliveries are
// retried. The zero value is normalized to 3 attempts with exponential backoff;
// use NoRetry to disable retries explicitly.
type RetryPolicy struct {
	// MaxAttempts is the total number of attempts, including the first one.
	// 1 disables retries.
	MaxAttempts int
	// InitialBackoff is the wait after the first failed attempt.
	InitialBackoff time.Duration
	// MaxBackoff caps the exponential growth.
	MaxBackoff time.Duration
	// Multiplier grows the backoff after every failure; values below 1 become 2.
	Multiplier float64
	// Jitter randomizes each wait by +/- Jitter fraction (0..1).
	Jitter float64
	// RetryIf further filters retryable errors. Nil retries every error except
	// permanent ones.
	RetryIf func(error) bool
}

// DefaultRetryPolicy returns 3 attempts with exponential backoff and jitter.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts:    3,
		InitialBackoff: 50 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		Multiplier:     2,
		Jitter:         0.2,
	}
}

// NoRetry returns a policy that attempts every event exactly once.
func NoRetry() RetryPolicy { return RetryPolicy{MaxAttempts: 1} }

func (p RetryPolicy) normalized() RetryPolicy {
	if p.MaxAttempts == 0 {
		p.MaxAttempts = 3
	}
	if p.MaxAttempts < 0 {
		p.MaxAttempts = 1
	}
	if p.InitialBackoff <= 0 {
		p.InitialBackoff = 50 * time.Millisecond
	}
	if p.MaxBackoff <= 0 {
		p.MaxBackoff = 2 * time.Second
	}
	if p.MaxBackoff < p.InitialBackoff {
		p.MaxBackoff = p.InitialBackoff
	}
	if p.Multiplier < 1 {
		p.Multiplier = 2
	}
	if p.Jitter < 0 {
		p.Jitter = 0
	}
	if p.Jitter > 1 {
		p.Jitter = 1
	}
	return p
}

// retryDecision is the pure result of evaluating one failed attempt.
type retryDecision struct {
	Retry bool
	Delay time.Duration
}

// decideRetry is a pure function: given a policy, the failed attempt number and
// the error, it decides whether to retry and how long to wait. jitter is a
// value in [-1, 1], supplied by the caller so this function stays deterministic
// and testable.
func decideRetry(policy RetryPolicy, attempt int, err error, jitter float64) retryDecision {
	assert(attempt >= 1, "decideRetry: attempt must be at least 1")
	if err == nil || attempt >= policy.MaxAttempts || IsPermanent(err) {
		return retryDecision{}
	}
	if policy.RetryIf != nil && !policy.RetryIf(err) {
		return retryDecision{}
	}
	return retryDecision{Retry: true, Delay: policy.delay(attempt, jitter)}
}

// delay returns the wait after failed attempt n (1-based). It is pure: all
// randomness comes in through jitter.
func (p RetryPolicy) delay(attempt int, jitter float64) time.Duration {
	assert(attempt >= 1, "RetryPolicy.delay: attempt must be at least 1")
	if jitter < -1 {
		jitter = -1
	}
	if jitter > 1 {
		jitter = 1
	}
	base := float64(p.InitialBackoff) * math.Pow(p.Multiplier, float64(attempt-1))
	if base > float64(p.MaxBackoff) {
		base = float64(p.MaxBackoff)
	}
	if p.Jitter > 0 {
		base *= 1 + jitter*p.Jitter
	}
	if base < float64(time.Millisecond) {
		return time.Millisecond
	}
	return time.Duration(base)
}

// BackpressurePolicy decides what happens when a subscriber's queue is full.
type BackpressurePolicy int

const (
	// BackpressureBlock waits for room (or for the caller's context to end).
	BackpressureBlock BackpressurePolicy = iota
	// BackpressureDrop drops the event for this subscriber and reports ErrDropped.
	BackpressureDrop
	// BackpressureError rejects the event and reports ErrBackpressure.
	BackpressureError
)

func (p BackpressurePolicy) String() string {
	switch p {
	case BackpressureDrop:
		return "drop"
	case BackpressureError:
		return "error"
	default:
		return "block"
	}
}
