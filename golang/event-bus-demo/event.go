package eventbus

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"
)

// Well-known header keys used by the request/reply helpers and available for
// application use.
const (
	HeaderReplyTo       = "eb.reply-to"
	HeaderCorrelationID = "eb.correlation-id"
	HeaderTraceID       = "eb.trace-id"
	HeaderContentType   = "eb.content-type"
	HeaderSource        = "eb.source"
)

// Event is the unit of delivery.
//
// Payload may be any value. When a durable store is used, or when Decode is
// called, it must be JSON-serializable. After Recover from a FileStore the
// payload is a json.RawMessage because the concrete Go type cannot survive a
// restart; MemoryStore keeps the original in-process value. Decode works with
// both representations, so prefer it over type assertions.
type Event struct {
	ID        string            `json:"id"`
	Topic     string            `json:"topic"`
	Key       string            `json:"key,omitempty"`
	Payload   any               `json:"payload,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
	// Attempt is set by the bus before each delivery attempt. Handlers can use
	// it to log or to implement attempt-aware behavior; it is not persisted.
	Attempt int `json:"attempt,omitempty"`
}

// NewEvent creates an event with a generated ID, the current timestamp and an
// empty header map.
func NewEvent(topic string, payload any) *Event {
	return &Event{
		ID:        NewID(),
		Topic:     topic,
		Payload:   payload,
		Headers:   make(map[string]string, 2),
		Timestamp: time.Now(),
	}
}

var fallbackID atomic.Uint64

// NewID returns a random 128-bit identifier in hex form. It falls back to a
// timestamp plus counter if the system entropy source is unavailable.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return strconv.FormatInt(time.Now().UnixNano(), 36) + "-" +
		strconv.FormatUint(fallbackID.Add(1), 36)
}

// Clone returns a shallow copy of the event with an independent header map.
// The payload itself is shared; handlers must treat payloads as immutable.
func (e *Event) Clone() *Event {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Headers = make(map[string]string, len(e.Headers))
	for k, v := range e.Headers {
		cp.Headers[k] = v
	}
	return &cp
}

// SetHeader sets a header and returns the event for chaining.
func (e *Event) SetHeader(key, value string) *Event {
	if e.Headers == nil {
		e.Headers = make(map[string]string, 2)
	}
	e.Headers[key] = value
	return e
}

// GetHeader returns the header value or the empty string.
func (e *Event) GetHeader(key string) string {
	if e == nil {
		return ""
	}
	return e.Headers[key]
}

// WithHeader is an alias of SetHeader, convenient inside NewEvent chains.
func (e *Event) WithHeader(key, value string) *Event { return e.SetHeader(key, value) }

// WithKey sets the ordering/partition key and returns the event for chaining.
func (e *Event) WithKey(key string) *Event {
	e.Key = key
	return e
}

// PayloadBytes returns the JSON representation of the payload. A nil payload
// returns nil bytes. json.RawMessage and []byte are treated as pre-encoded
// JSON; string values are JSON-quoted like any other scalar.
func (e *Event) PayloadBytes() ([]byte, error) {
	if e == nil {
		return nil, errors.New("eventbus: nil event")
	}
	switch p := e.Payload.(type) {
	case nil:
		return nil, nil
	case json.RawMessage:
		return append([]byte(nil), p...), nil
	case []byte:
		return append([]byte(nil), p...), nil
	case string:
		raw, err := json.Marshal(p)
		if err != nil {
			return nil, fmt.Errorf("eventbus: encode payload: %w", err)
		}
		return raw, nil
	default:
		raw, err := json.Marshal(p)
		if err != nil {
			return nil, fmt.Errorf("eventbus: encode payload: %w", err)
		}
		return raw, nil
	}
}

// Decode unmarshals the event payload into T. It works for payloads that are
// typed values, []byte, strings or json.RawMessage (as produced by Recover).
func Decode[T any](e *Event) (T, error) {
	var out T
	if e == nil {
		return out, errors.New("eventbus: nil event")
	}
	switch p := e.Payload.(type) {
	case nil:
		return out, errors.New("eventbus: event has no payload")
	case json.RawMessage:
		if err := json.Unmarshal(p, &out); err != nil {
			return out, fmt.Errorf("eventbus: decode payload: %w", err)
		}
		return out, nil
	case []byte:
		if err := json.Unmarshal(p, &out); err != nil {
			return out, fmt.Errorf("eventbus: decode payload: %w", err)
		}
		return out, nil
	}
	raw, err := json.Marshal(e.Payload)
	if err != nil {
		return out, fmt.Errorf("eventbus: encode payload for decode: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("eventbus: decode payload: %w", err)
	}
	return out, nil
}
