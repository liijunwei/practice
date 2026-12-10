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

// permanentError marks a handler error as not retryable.
type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// Permanent wraps err so that the bus dead-letters it immediately instead of
// retrying. It is safe to call with nil, which returns nil.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

// Permanentf is Permanent(fmt.Errorf(format, args...)).
func Permanentf(format string, args ...any) error {
	return Permanent(fmt.Errorf(format, args...))
}

// IsPermanent reports whether err is marked permanent, either explicitly with
// Permanent or because the handler panicked.
func IsPermanent(err error) bool {
	if err == nil {
		return false
	}
	var pe *permanentError
	if errors.As(err, &pe) {
		return true
	}
	var panicErr *PanicError
	return errors.As(err, &panicErr)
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
