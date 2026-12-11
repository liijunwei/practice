package eventbus

import "context"

// HandlerFunc processes one delivery attempt. Returning nil acknowledges it;
// returning an error triggers the subscription's retry policy and ultimately
// the dead-letter queue. If the handler returns an error wrapped with Permanent,
// or panics, the event is dead-lettered immediately.
//
// Handlers may be called concurrently (depending on subscription concurrency)
// and must be safe for concurrent use.
type HandlerFunc func(ctx context.Context, delivery Delivery) error

// Middleware wraps a handler. Middleware runs inside the bus with a context
// that is cancelled when the bus is force-stopped or the handler timeout fires.
type Middleware func(next HandlerFunc) HandlerFunc

// Chain builds a handler with middleware applied outermost-first.
func Chain(handler HandlerFunc, middleware ...Middleware) HandlerFunc {
	for i := len(middleware) - 1; i >= 0; i-- {
		if middleware[i] != nil {
			handler = middleware[i](handler)
		}
	}
	return handler
}
