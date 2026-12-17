// Package ringbuf implements a process-wide bounded ring buffer for
// observability records (spans, logs, metrics, and high-level events).
//
// The ring is used as a fallback "always on" sink alongside any external OTLP
// exporter so that the in-app observability dashboard can render data even if
// the bundled Grafana LGTM collector is disabled or unreachable.
package ringbuf

import (
	"sync"
	"time"
)

// Capacity bounds for [New]. The lower bound prevents pathologically small
// rings that would silently lose almost every record; the upper bound keeps
// memory usage predictable for self-hosted single-instance deployments.
const (
	MinCapacity = 100
	MaxCapacity = 100000
)

// Per-kind default capacities. Logs are bumped to 5000 so an operator
// looking at the dashboard during a noisy incident does not lose
// surrounding context the moment a hot loop fills the ring; spans,
// metrics, and events keep the historical 1000 default — a span ring at
// 5000 is unnecessarily memory-hungry for the dashboard's sampling-based
// view, and metrics/events are aggregated upstream.
const (
	DefaultLogRingCapacity    = 5000
	DefaultSpanRingCapacity   = 1000
	DefaultEventRingCapacity  = 1000
	DefaultMetricRingCapacity = 1000
)

// Capacities holds per-kind ring capacities. Use [DefaultCapacities] for
// the production defaults; tests / specialized callers can build a
// Capacities struct directly. Each field is clamped to
// [[MinCapacity], [MaxCapacity]] by [NewWithCapacities].
type Capacities struct {
	Spans   int
	Logs    int
	Metrics int
	Events  int
}

// DefaultCapacities returns the production per-kind capacities. Callers
// that want to override a single kind should copy the returned struct,
// mutate the field, and pass it to [NewWithCapacities].
func DefaultCapacities() Capacities {
	return Capacities{
		Spans:   DefaultSpanRingCapacity,
		Logs:    DefaultLogRingCapacity,
		Metrics: DefaultMetricRingCapacity,
		Events:  DefaultEventRingCapacity,
	}
}

// SpanRecord captures a flattened, JSON-friendly view of an OpenTelemetry
// span, suitable for storage in the ring buffer and direct serialization to
// the in-app dashboard.
type SpanRecord struct {
	TraceID      string         `json:"trace_id"`
	SpanID       string         `json:"span_id"`
	Name         string         `json:"name"`
	StartTime    time.Time      `json:"start_time"`
	EndTime      time.Time      `json:"end_time"`
	Attributes   map[string]any `json:"attributes,omitempty"`
	StatusCode   string         `json:"status_code,omitempty"`
	ErrorMessage string         `json:"error_message,omitempty"`
}

// LogRecord captures a flattened, JSON-friendly view of an OpenTelemetry log
// record, suitable for storage in the ring buffer and direct serialization to
// the in-app dashboard.
type LogRecord struct {
	Timestamp  time.Time      `json:"timestamp"`
	Severity   string         `json:"severity"`
	Body       string         `json:"body"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// MetricPoint captures a single sampled metric data point. Histogram
// aggregations are flattened into one MetricPoint per data point with the
// running count/sum/p50/p95/p99 surfaced via [Attributes].
type MetricPoint struct {
	Name       string         `json:"name"`
	Timestamp  time.Time      `json:"timestamp"`
	Value      float64        `json:"value"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// EventRecord captures a high-level eventbus event published by services. The
// eventbus package obtains a [*Ring] reference and calls [Ring.RecordEvent]
// directly; metrics and traces flow through the OTEL SDK adapters.
//
// EventRecord is the canonical storage shape for eventbus events: the eventbus
// package re-exports it via a type alias so producer sites do not depend on
// this package transitively. Mirrors [eventbus.Event] metadata fields plus an
// optional opaque [Payload] snapshot.
type EventRecord struct {
	Timestamp    time.Time `json:"timestamp"`
	Topic        string    `json:"topic"`
	Action       string    `json:"action"`
	ResourceType string    `json:"resource_type,omitempty"`
	ResourceID   string    `json:"resource_id,omitempty"`
	Sequence     uint64    `json:"sequence,omitempty"`
	Payload      []byte    `json:"payload,omitempty"`
}

// Ring is a goroutine-safe bounded ring buffer holding the most recent
// observability records of each kind. Each kind has an independent slice
// AND an independent capacity (see [Capacities]) so a noisy log channel
// cannot evict trace data and a long-retained log window does not
// require an equally-large span window. The legacy single-capacity
// constructor [New] continues to work — it simply applies the same
// capacity to every kind.
//
// Ring is safe for concurrent use by an unbounded number of writers and
// readers; all read methods return copies so callers may retain them
// without aliasing the underlying storage.
type Ring struct {
	capacities Capacities

	mu      sync.Mutex
	spans   boundedSlice[SpanRecord]
	logs    boundedSlice[LogRecord]
	metrics boundedSlice[MetricPoint]
	events  boundedSlice[EventRecord]
}

// boundedSlice is a fixed-capacity FIFO whose oldest entries are overwritten
// once it is full. Index head points at the next write slot; len tracks the
// number of valid entries (capped at capacity).
type boundedSlice[T any] struct {
	buf  []T
	head int
	len  int
}

// New returns a [*Ring] with the supplied capacity applied to every
// record kind, clamped to the inclusive range [[MinCapacity],
// [MaxCapacity]].
//
// Clamping (rather than rejecting) keeps construction infallible so callers
// in service constructors do not have to plumb an error path for an
// invariably-correctable misconfiguration. A zero or negative input
// clamps to [MinCapacity] (preserving pre-Wave-2 semantics for callers
// that pass a numeric env-derived capacity directly).
//
// Callers that want per-kind capacities (e.g. a 5000-deep log ring with
// 1000-deep span/event/metric rings) should use [NewWithCapacities].
func New(capacity int) *Ring {
	clamped := clampCapacity(capacity)
	return NewWithCapacities(Capacities{
		Spans:   clamped,
		Logs:    clamped,
		Metrics: clamped,
		Events:  clamped,
	})
}

// NewWithCapacities returns a [*Ring] whose per-kind capacities come from
// caps. Each field is clamped independently to the inclusive range
// [[MinCapacity], [MaxCapacity]]; a zero / negative value is treated as
// "use the production default for this kind".
func NewWithCapacities(caps Capacities) *Ring {
	clamped := Capacities{
		Spans:   resolveCapacity(caps.Spans, DefaultSpanRingCapacity),
		Logs:    resolveCapacity(caps.Logs, DefaultLogRingCapacity),
		Metrics: resolveCapacity(caps.Metrics, DefaultMetricRingCapacity),
		Events:  resolveCapacity(caps.Events, DefaultEventRingCapacity),
	}
	return &Ring{
		capacities: clamped,
		spans:      boundedSlice[SpanRecord]{buf: make([]SpanRecord, clamped.Spans)},
		logs:       boundedSlice[LogRecord]{buf: make([]LogRecord, clamped.Logs)},
		metrics:    boundedSlice[MetricPoint]{buf: make([]MetricPoint, clamped.Metrics)},
		events:     boundedSlice[EventRecord]{buf: make([]EventRecord, clamped.Events)},
	}
}

// clampCapacity squeezes capacity into [MinCapacity, MaxCapacity]. Zero
// or negative inputs clamp UP to MinCapacity — this is the historical
// pre-Wave-2 behaviour [New] preserves for any caller passing a raw
// integer (the env-var override path in particular).
func clampCapacity(capacity int) int {
	if capacity < MinCapacity {
		return MinCapacity
	}
	if capacity > MaxCapacity {
		return MaxCapacity
	}
	return capacity
}

// resolveCapacity replaces a zero/negative request with fallback (the
// production per-kind default) and clamps the result to the
// [MinCapacity, MaxCapacity] window. Centralizing the rule keeps every
// kind's clamp identical. Used by [NewWithCapacities] so a partially-
// specified Capacities struct fills missing fields with sensible
// defaults rather than silently producing a 100-deep ring for any kind
// the caller forgot to set.
func resolveCapacity(requested, fallback int) int {
	if requested <= 0 {
		requested = fallback
	}
	if requested < MinCapacity {
		requested = MinCapacity
	}
	if requested > MaxCapacity {
		requested = MaxCapacity
	}
	return requested
}

// Capacity returns the largest per-kind capacity the ring was
// constructed with. Kept for backwards compatibility with callers that
// pre-date per-kind capacities (the OTEL handler uses it to bound a
// requested `?limit=` against the ring depth — using the max means a
// caller asking for a logs limit equal to the log ring capacity is not
// rejected even when the span ring is smaller).
func (r *Ring) Capacity() int {
	return maxOf(r.capacities.Spans, r.capacities.Logs, r.capacities.Metrics, r.capacities.Events)
}

// SpanCapacity returns the configured span ring depth.
func (r *Ring) SpanCapacity() int { return r.capacities.Spans }

// LogCapacity returns the configured log ring depth.
func (r *Ring) LogCapacity() int { return r.capacities.Logs }

// MetricCapacity returns the configured metric ring depth.
func (r *Ring) MetricCapacity() int { return r.capacities.Metrics }

// EventCapacity returns the configured event ring depth.
func (r *Ring) EventCapacity() int { return r.capacities.Events }

func maxOf(values ...int) int {
	if len(values) == 0 {
		return 0
	}
	out := values[0]
	for _, v := range values[1:] {
		if v > out {
			out = v
		}
	}
	return out
}

// RecordSpan appends a span record to the ring, evicting the oldest record if
// the ring is full.
func (r *Ring) RecordSpan(record SpanRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.spans.push(record)
}

// RecordLog appends a log record to the ring, evicting the oldest record if
// the ring is full.
func (r *Ring) RecordLog(record LogRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs.push(record)
}

// RecordMetricPoint appends a metric data point to the ring, evicting the
// oldest record if the ring is full.
func (r *Ring) RecordMetricPoint(record MetricPoint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.metrics.push(record)
}

// RecordEvent appends a high-level eventbus event to the ring, evicting the
// oldest record if the ring is full. The [EventRecord.Payload] byte slice is
// defensively copied so the ring never aliases producer-owned memory.
func (r *Ring) RecordEvent(record EventRecord) {
	if len(record.Payload) > 0 {
		buf := make([]byte, len(record.Payload))
		copy(buf, record.Payload)
		record.Payload = buf
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events.push(record)
}

// Spans returns a copy of all span records observed at or after since,
// preserving insertion order (oldest first). If limit is positive, only the
// most recent limit matching records are returned. A zero since value
// disables the time filter.
func (r *Ring) Spans(since time.Time, limit int) []SpanRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return collect(r.spans, limit, func(rec SpanRecord) bool {
		return since.IsZero() || !rec.StartTime.Before(since)
	})
}

// Logs returns a copy of all log records observed at or after since,
// preserving insertion order (oldest first). If limit is positive, only the
// most recent limit matching records are returned. A zero since value
// disables the time filter.
func (r *Ring) Logs(since time.Time, limit int) []LogRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return collect(r.logs, limit, func(rec LogRecord) bool {
		return since.IsZero() || !rec.Timestamp.Before(since)
	})
}

// Metrics returns a copy of all metric points observed at or after since,
// preserving insertion order (oldest first). If limit is positive, only the
// most recent limit matching records are returned. A zero since value
// disables the time filter.
func (r *Ring) Metrics(since time.Time, limit int) []MetricPoint {
	r.mu.Lock()
	defer r.mu.Unlock()
	return collect(r.metrics, limit, func(rec MetricPoint) bool {
		return since.IsZero() || !rec.Timestamp.Before(since)
	})
}

// Events returns a copy of all high-level events observed at or after since,
// preserving insertion order (oldest first). If limit is positive, only the
// most recent limit matching records are returned. A zero since value
// disables the time filter.
func (r *Ring) Events(since time.Time, limit int) []EventRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return collect(r.events, limit, func(rec EventRecord) bool {
		return since.IsZero() || !rec.Timestamp.Before(since)
	})
}

// push writes record into the slice at position head and advances head with
// wrap-around. Once len reaches capacity the slice behaves as a FIFO with the
// oldest record overwritten.
func (s *boundedSlice[T]) push(record T) {
	s.buf[s.head] = record
	s.head = (s.head + 1) % len(s.buf)
	if s.len < len(s.buf) {
		s.len++
	}
}

// collect walks the bounded slice in insertion order and returns a copy of
// every entry passing keep. When limit > 0 the result holds at most the
// limit most recent matches.
func collect[T any](s boundedSlice[T], limit int, keep func(T) bool) []T {
	if s.len == 0 {
		return nil
	}
	cap := len(s.buf)
	start := (s.head - s.len + cap) % cap
	out := make([]T, 0, s.len)
	for i := 0; i < s.len; i++ {
		entry := s.buf[(start+i)%cap]
		if keep(entry) {
			out = append(out, entry)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}
