package eventbus

import (
	"context"
	"fmt"
)

// Request publishes a request event and waits for a reply produced with
// Respond. reply-to and correlation headers are set automatically. The wait is
// bounded by ctx, or by WithRequestTimeout (default 5s) when ctx has no
// deadline.
func (b *Bus) Request(ctx context.Context, topic string, payload any, opts ...RequestOption) (Event, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := requestConfig{timeout: defaultRequestTimeout}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && cfg.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.timeout)
		defer cancel()
	}

	replyTopic := "_reply." + NewID()
	assert(replyTopic != "", "Request: empty reply topic")
	responses := make(chan Event, 1)
	sub, err := b.Subscribe(replyTopic, func(_ context.Context, delivery Delivery) error {
		select {
		case responses <- delivery.Event:
		default:
		}
		return nil
	}, WithBufferSize(1), WithConcurrency(1))
	if err != nil {
		return Event{}, err
	}
	defer sub.Unsubscribe()

	request := NewEvent(topic, payload).
		WithHeader(HeaderReplyTo, replyTopic).
		WithHeader(HeaderCorrelationID, NewID())
	assert(request.GetHeader(HeaderReplyTo) != "", "Request: missing reply-to header")
	assert(request.GetHeader(HeaderCorrelationID) != "", "Request: missing correlation id")
	if err := b.Publish(ctx, request); err != nil {
		return Event{}, err
	}

	select {
	case response := <-responses:
		return response, nil
	case <-ctx.Done():
		return Event{}, fmt.Errorf("%w: %w", ErrRequestTimeout, ctx.Err())
	case <-b.lifecycle.done():
		return Event{}, ErrBusClosed
	}
}

// Respond publishes a reply to the request's reply-to topic.
func (b *Bus) Respond(ctx context.Context, request Event, payload any) error {
	replyTo := request.GetHeader(HeaderReplyTo)
	if replyTo == "" {
		return ErrNoReplyTo
	}
	response := NewEvent(replyTo, payload).WithHeader(
		HeaderCorrelationID, request.GetHeader(HeaderCorrelationID))
	if traceID := request.GetHeader(HeaderTraceID); traceID != "" {
		response = response.WithHeader(HeaderTraceID, traceID)
	}
	return b.Publish(ctx, response)
}
