package eventbus

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
)

// EventVersion is the current envelope schema version. Consumers may use
// it to gate compatibility shims.
const EventVersion = 1

// Resource identifies the subject of an [Event]. ID is a string so the
// envelope can carry both int64 (e.g. book IDs) and uuid resources without
// a typed union; callers should format with the resource's natural
// representation (decimal for int64, canonical for uuid).
type Resource struct {
	// Type is a stable resource-kind identifier such as "book" or "loan".
	Type string `json:"type"`
	// ID is the resource identifier as a string.
	ID string `json:"id"`
}

// Event is the canonical envelope for everything that flows through the
// [Bus]. Field names use short JSON tags to keep SSE payloads compact.
type Event struct {
	// Version is the envelope schema version. See [EventVersion].
	Version int `json:"v"`
	// Topic is the canonical topic name (see topics.go).
	Topic string `json:"topic"`
	// Action is the verb describing what happened (see action constants).
	Action string `json:"action"`
	// Resource identifies the subject of the event when applicable. The
	// pointer shape lets [Event.Resource]'s `omitempty` JSON tag drop the
	// field entirely when no resource was attached.
	Resource *Resource `json:"resource,omitempty"`
	// Invalidate carries TanStack Query cache keys that consumers should
	// invalidate. Each inner slice is one query key path.
	Invalidate [][]string `json:"invalidate,omitempty"`
	// Payload is an optional inline state snapshot, marshalled as JSON.
	Payload json.RawMessage `json:"payload,omitempty"`
	// Timestamp is when the event was published. Stamped by the bus if
	// zero at publish time.
	Timestamp time.Time `json:"ts"`
	// Sequence is a per-bus monotonic counter assigned at publish time.
	// Sequence is monotonic across the entire bus (global publish order),
	// but a single subscriber may observe gaps: when fan-out drops events
	// for that subscriber (full buffer), its sequence stream skips the
	// dropped values. Consumers should treat gaps as expected and rely on
	// monotonicity for ordering, not contiguity.
	Sequence uint64 `json:"seq"`
}

// EventRecord is the slim observability-facing view of an [Event] used by
// ring-buffer sinks. It is a type alias of [ringbuf.EventRecord] so the bus
// and the storage layer cannot drift; the canonical struct lives in the
// storage package.
type EventRecord = ringbuf.EventRecord

// Option configures a new [Event] inside [NewEvent].
type Option func(*Event) error

// WithResource sets [Event.Resource]. Both empty strings produce a non-nil
// resource pointer (zero-value); call sites that omit a resource entirely
// should simply not pass this option.
func WithResource(resourceType, id string) Option {
	return func(e *Event) error {
		e.Resource = &Resource{Type: resourceType, ID: id}
		return nil
	}
}

// WithInvalidate appends one or more query keys to [Event.Invalidate].
// Each argument is a single query key path (slice of segments).
func WithInvalidate(keys ...[]string) Option {
	return func(e *Event) error {
		e.Invalidate = append(e.Invalidate, keys...)
		return nil
	}
}

// WithPayload JSON-marshals v and stores the result in [Event.Payload].
// If v is already a [json.RawMessage] it is stored verbatim. Marshal
// errors are returned via the [NewEvent] error path; callers needing an
// infallible builder should marshal up front and pass [json.RawMessage].
func WithPayload(v any) Option {
	return func(e *Event) error {
		if v == nil {
			return nil
		}
		if raw, ok := v.(json.RawMessage); ok {
			e.Payload = raw
			return nil
		}
		data, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("eventbus: marshal payload: %w", err)
		}
		e.Payload = data
		return nil
	}
}

// WithTimestamp overrides the auto-stamped publish time. Primarily for
// tests that need deterministic timestamps.
func WithTimestamp(ts time.Time) Option {
	return func(e *Event) error {
		e.Timestamp = ts
		return nil
	}
}

// NewEvent builds an [Event] for publishing. Returns an error only when
// [WithPayload] cannot marshal the supplied value; every other option is
// infallible. For static payloads constructed at producer sites prefer
// [MustNewEvent], whose panic surface is a no-op for compile-time-known
// inputs.
func NewEvent(topic, action string, opts ...Option) (Event, error) {
	e := Event{
		Version: EventVersion,
		Topic:   topic,
		Action:  action,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&e); err != nil {
			return Event{}, err
		}
	}
	return e, nil
}

// MustNewEvent is the panic-on-error variant of [NewEvent]. Suitable for
// static payloads constructed at producer sites where the only failure
// mode would be a [WithPayload] marshal error on a known-good value.
// Prefer this over [NewEvent] at compile-time-static call sites; reach
// for [NewEvent] only when the payload is dynamic.
func MustNewEvent(topic, action string, opts ...Option) Event {
	e, err := NewEvent(topic, action, opts...)
	if err != nil {
		panic(err)
	}
	return e
}

// Record returns the slim [EventRecord] form of e suitable for handing to
// observability ring sinks. The [Event.Payload] is intentionally excluded
// from the metadata view.
func (e Event) Record() EventRecord {
	rec := EventRecord{
		Topic:     e.Topic,
		Action:    e.Action,
		Timestamp: e.Timestamp,
		Sequence:  e.Sequence,
	}
	if e.Resource != nil {
		rec.ResourceType = e.Resource.Type
		rec.ResourceID = e.Resource.ID
	}
	return rec
}
