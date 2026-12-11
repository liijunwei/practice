package eventbus

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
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

// Header is one immutable name/value pair.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Headers is an immutable set of headers. The zero value is empty and valid.
//
// All mutating-looking operations return a new Headers; callers can never
// modify a Headers value in place.
type Headers struct {
	pairs []Header
}

// Len returns the number of headers.
func (h Headers) Len() int { return len(h.pairs) }

// IsZero reports whether the header set is empty (used by encoding/json omitzero).
func (h Headers) IsZero() bool { return len(h.pairs) == 0 }

// Get returns the value for name and whether it was present.
func (h Headers) Get(name string) (string, bool) {
	for _, pair := range h.pairs {
		if pair.Name == name {
			return pair.Value, true
		}
	}
	return "", false
}

// Value returns the value for name, or the empty string.
func (h Headers) Value(name string) string {
	value, _ := h.Get(name)
	return value
}

// All returns a copy of the headers in stable insertion order.
func (h Headers) All() []Header {
	assertNoDuplicateHeaders(h)
	if len(h.pairs) == 0 {
		return nil
	}
	return append([]Header(nil), h.pairs...)
}

// With returns a new Headers with name set to value. Existing keys are
// replaced, and the original Headers is left untouched.
func (h Headers) With(name, value string) Headers {
	assertNoDuplicateHeaders(h)
	next := make([]Header, 0, len(h.pairs)+1)
	replaced := false
	for _, pair := range h.pairs {
		if pair.Name == name {
			next = append(next, Header{Name: name, Value: value})
			replaced = true
			continue
		}
		next = append(next, pair)
	}
	if !replaced {
		next = append(next, Header{Name: name, Value: value})
	}
	headers := Headers{pairs: next}
	assertNoDuplicateHeaders(headers)
	return headers
}

// Without returns a new Headers without name.
func (h Headers) Without(name string) Headers {
	assertNoDuplicateHeaders(h)
	if len(h.pairs) == 0 {
		return h
	}
	next := make([]Header, 0, len(h.pairs))
	for _, pair := range h.pairs {
		if pair.Name != name {
			next = append(next, pair)
		}
	}
	return Headers{pairs: next}
}

// MarshalJSON encodes the headers as a JSON object.
func (h Headers) MarshalJSON() ([]byte, error) {
	object := make(map[string]string, len(h.pairs))
	for _, pair := range h.pairs {
		object[pair.Name] = pair.Value
	}
	return json.Marshal(object)
}

// UnmarshalJSON decodes a JSON object into Headers. Keys are sorted so the
// resulting value is deterministic.
func (h *Headers) UnmarshalJSON(data []byte) error {
	var object map[string]string
	if err := json.Unmarshal(data, &object); err != nil {
		return err
	}
	h.pairs = headersFromMap(object).pairs
	return nil
}

func assertNoDuplicateHeaders(h Headers) {
	seen := make(map[string]struct{}, len(h.pairs))
	for _, pair := range h.pairs {
		_, duplicate := seen[pair.Name]
		assert(!duplicate, "Headers: duplicate header %q", pair.Name)
		seen[pair.Name] = struct{}{}
	}
}

func headersFromMap(object map[string]string) Headers {
	if len(object) == 0 {
		return Headers{}
	}
	names := make([]string, 0, len(object))
	for name := range object {
		names = append(names, name)
	}
	sort.Strings(names)
	pairs := make([]Header, 0, len(names))
	for _, name := range names {
		pairs = append(pairs, Header{Name: name, Value: object[name]})
	}
	return Headers{pairs: pairs}
}

func headersToMap(headers Headers) map[string]string {
	if len(headers.pairs) == 0 {
		return nil
	}
	object := make(map[string]string, len(headers.pairs))
	for _, pair := range headers.pairs {
		object[pair.Name] = pair.Value
	}
	return object
}

// Event is an immutable value describing one message.
//
// Events are passed by value. With* methods return a modified copy and never
// mutate the receiver. Payload is shared between copies and must therefore be
// treated as immutable by handlers and publishers.
type Event struct {
	ID        string    `json:"id"`
	Topic     string    `json:"topic"`
	Key       string    `json:"key,omitempty"`
	Payload   any       `json:"payload,omitempty"`
	Headers   Headers   `json:"headers,omitzero"`
	Timestamp time.Time `json:"timestamp"`
}

// NewEvent creates an event with a generated ID, the current timestamp and no
// headers.
func NewEvent(topic string, payload any) Event {
	return Event{
		ID:        NewID(),
		Topic:     topic,
		Payload:   payload,
		Timestamp: time.Now(),
	}
}

// NewJSONEvent creates an event whose payload is already JSON bytes, so it is
// guaranteed to be serializable for durable storage and WAL recovery. It is the
// preferred constructor for event-sourced/durable facts; handlers use Decode or
// DecodeInto.
func NewJSONEvent(topic string, payload any) (Event, error) {
	if err := validateTopic(topic); err != nil {
		return Event{}, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return Event{}, fmt.Errorf("eventbus: encode payload: %w", err)
	}
	return NewEvent(topic, json.RawMessage(raw)), nil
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

// WithID returns a copy with the given ID.
func (e Event) WithID(id string) Event {
	e.ID = id
	return e
}

// WithTopic returns a copy with the given topic.
func (e Event) WithTopic(topic string) Event {
	e.Topic = topic
	return e
}

// WithKey returns a copy with the ordering/partition key set.
func (e Event) WithKey(key string) Event {
	e.Key = key
	return e
}

// WithPayload returns a copy with the given payload. The payload itself is
// shared, not deep-copied.
func (e Event) WithPayload(payload any) Event {
	e.Payload = payload
	return e
}

// WithHeader returns a copy with one header set.
func (e Event) WithHeader(name, value string) Event {
	e.Headers = e.Headers.With(name, value)
	return e
}

// WithTimestamp returns a copy with the given timestamp.
func (e Event) WithTimestamp(timestamp time.Time) Event {
	e.Timestamp = timestamp
	return e
}

// GetHeader returns the named header or the empty string.
func (e Event) GetHeader(name string) string { return e.Headers.Value(name) }

// Validate checks the invariants required at the publish boundary. Publish
// normalizes ID and Timestamp first, then enforces them here. Store callers that
// bypass Publish should validate explicitly.
func (e Event) Validate() error {
	if e.ID == "" {
		return errors.New("eventbus: event has no ID")
	}
	if e.Timestamp.IsZero() {
		return errors.New("eventbus: event has no timestamp")
	}
	return validateTopic(e.Topic)
}

// DecodeInto unmarshals the payload into target. It is the non-generic
// counterpart of Decode for schema-driven handlers.
func (e Event) DecodeInto(target any) error {
	raw, err := e.PayloadBytes()
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return errors.New("eventbus: event has no payload")
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("eventbus: decode payload: %w", err)
	}
	return nil
}

// PayloadBytes returns the JSON representation of the payload. A nil payload
// returns nil bytes. json.RawMessage and []byte are treated as pre-encoded
// JSON; string values are JSON-quoted like any other scalar.
func (e Event) PayloadBytes() ([]byte, error) {
	switch payload := e.Payload.(type) {
	case nil:
		return nil, nil
	case json.RawMessage:
		return append([]byte(nil), payload...), nil
	case []byte:
		return append([]byte(nil), payload...), nil
	case string:
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("eventbus: encode payload: %w", err)
		}
		return raw, nil
	default:
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("eventbus: encode payload: %w", err)
		}
		return raw, nil
	}
}

// Decode unmarshals the event payload into T. It works for payloads that are
// typed values, []byte, strings or json.RawMessage (as produced by Recover from
// a FileStore).
func Decode[T any](event Event) (T, error) {
	var out T
	switch payload := event.Payload.(type) {
	case nil:
		return out, errors.New("eventbus: event has no payload")
	case json.RawMessage:
		if err := json.Unmarshal(payload, &out); err != nil {
			return out, fmt.Errorf("eventbus: decode payload: %w", err)
		}
		return out, nil
	case []byte:
		if err := json.Unmarshal(payload, &out); err != nil {
			return out, fmt.Errorf("eventbus: decode payload: %w", err)
		}
		return out, nil
	}
	raw, err := json.Marshal(event.Payload)
	if err != nil {
		return out, fmt.Errorf("eventbus: encode payload for decode: %w", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("eventbus: decode payload: %w", err)
	}
	return out, nil
}
