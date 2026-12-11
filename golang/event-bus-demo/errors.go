package eventbus

import (
	"errors"
	"fmt"
)

var (
	// ErrBusClosed is returned when publishing to a bus that has been shut down.
	ErrBusClosed = errors.New("eventbus: bus is closed")
	// ErrSubscriptionClosed is returned when a subscription has been unsubscribed.
	ErrSubscriptionClosed = errors.New("eventbus: subscription is closed")
	// ErrBackpressure is returned when a subscriber queue is full and its policy
	// is BackpressureError.
	ErrBackpressure = errors.New("eventbus: subscriber queue is full")
	// ErrDropped is returned when an event was dropped because a subscriber queue
	// is full and its policy is BackpressureDrop.
	ErrDropped = errors.New("eventbus: event dropped by backpressure policy")
	// ErrRequestTimeout is returned by Request when no reply arrived in time.
	ErrRequestTimeout = errors.New("eventbus: request timed out")
	// ErrNoReplyTo is returned by Respond for an event without a reply-to header.
	ErrNoReplyTo = errors.New("eventbus: event has no reply-to header")
	// ErrStoreClosed is returned when writing to a closed Store.
	ErrStoreClosed = errors.New("eventbus: store is closed")
)

// FailureKind is the retry disposition of a handler error. It is data, not a
// control-flow wrapper: policies can inspect the kind without knowing how the
// error was produced.
type FailureKind uint8

const (
	// FailureRetryable is the default: retry according to the policy.
	FailureRetryable FailureKind = iota
	// FailurePermanent must not be retried.
	FailurePermanent
	// FailurePoison is a programming bug (panics) and must not be retried.
	FailurePoison
)

func (k FailureKind) String() string {
	switch k {
	case FailurePermanent:
		return "permanent"
	case FailurePoison:
		return "poison"
	default:
		return "retryable"
	}
}

// Failure wraps an error with its retry disposition.
type Failure struct {
	Kind FailureKind
	Err  error
}

func (f *Failure) Error() string {
	if f == nil || f.Err == nil {
		return "eventbus: failure"
	}
	return f.Err.Error()
}

func (f *Failure) Unwrap() error {
	if f == nil {
		return nil
	}
	return f.Err
}

// Permanent wraps err with FailurePermanent so the bus dead-letters it
// immediately instead of retrying. It is safe to call with nil, which returns
// nil.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &Failure{Kind: FailurePermanent, Err: err}
}

// Permanentf is Permanent(fmt.Errorf(format, args...)).
func Permanentf(format string, args ...any) error {
	return Permanent(fmt.Errorf(format, args...))
}

// KindOf returns the failure disposition carried by err. Errors without an
// explicit kind are retryable; PanicError is poison.
func KindOf(err error) FailureKind {
	if err == nil {
		return FailureRetryable
	}
	var failure *Failure
	if errors.As(err, &failure) {
		return failure.Kind
	}
	var panicErr *PanicError
	if errors.As(err, &panicErr) {
		return FailurePoison
	}
	return FailureRetryable
}

// IsPermanent reports whether err must not be retried.
func IsPermanent(err error) bool {
	return KindOf(err) != FailureRetryable
}

// PanicError is produced when a handler panics. The panic is contained by the
// bus and the event is dead-lettered without retrying.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string {
	return fmt.Sprintf("eventbus: handler panicked: %v", e.Value)
}

// PublishError aggregates the per-subscriber failures of one Publish or
// PublishSync call. Use errors.Is/errors.As to inspect the wrapped causes, for
// example errors.Is(err, ErrBackpressure).
type PublishError struct {
	Topic    string
	Failures []error
}

func (e *PublishError) Error() string {
	if len(e.Failures) == 0 {
		return fmt.Sprintf("eventbus: publish %q failed", e.Topic)
	}
	return fmt.Sprintf("eventbus: publish %q: %d delivery failure(s): %v",
		e.Topic, len(e.Failures), e.Failures[0])
}

// Unwrap exposes all failures to errors.Is and errors.As.
func (e *PublishError) Unwrap() []error { return e.Failures }
