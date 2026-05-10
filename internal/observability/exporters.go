package observability

import (
	"context"
	"fmt"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/wallstop/lit-ledger/internal/observability/ringbuf"
)

// Histogram-data-point attribute keys surfaced into the ring exporter.
// Namespaced with the "otel." prefix so they cannot collide with caller-set
// instrument attributes that happen to be named "count" or "sum".
const (
	histAttrCount = "otel.count"
	histAttrSum   = "otel.sum"
)

// ringSpanExporter bridges the OpenTelemetry trace SDK to a [ringbuf.Ring] by
// flattening each [sdktrace.ReadOnlySpan] into a [ringbuf.SpanRecord] and
// recording it. It never blocks and never returns an error.
//
// The mu RWMutex synchronises ExportSpans (RLock) against Shutdown (Lock) so
// in-flight ring writes are guaranteed to complete before Shutdown returns;
// without it the SDK can race a final batch into the ring after the caller
// believes the exporter is quiesced.
type ringSpanExporter struct {
	ring    *ringbuf.Ring
	mu      sync.RWMutex
	stopped bool
}

func newRingSpanExporter(ring *ringbuf.Ring) *ringSpanExporter {
	return &ringSpanExporter{ring: ring}
}

// ExportSpans flattens each span into a SpanRecord and appends it to the ring.
func (e *ringSpanExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.stopped {
		return nil
	}
	for _, span := range spans {
		e.ring.RecordSpan(spanToRecord(span))
	}
	return nil
}

// Shutdown marks the exporter as stopped; subsequent exports become no-ops.
// The write lock fence guarantees no in-flight ExportSpans can still be
// writing to the ring once Shutdown returns.
func (e *ringSpanExporter) Shutdown(_ context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = true
	return nil
}

func spanToRecord(span sdktrace.ReadOnlySpan) ringbuf.SpanRecord {
	sc := span.SpanContext()
	status := span.Status()
	statusCode := ""
	switch status.Code {
	case codes.Ok:
		statusCode = "OK"
	case codes.Error:
		statusCode = "ERROR"
	case codes.Unset:
		statusCode = "UNSET"
	default:
		statusCode = fmt.Sprintf("CODE(%d)", status.Code)
	}
	return ringbuf.SpanRecord{
		TraceID:      sc.TraceID().String(),
		SpanID:       sc.SpanID().String(),
		Name:         span.Name(),
		StartTime:    span.StartTime(),
		EndTime:      span.EndTime(),
		Attributes:   attributesToMap(span.Attributes()),
		StatusCode:   statusCode,
		ErrorMessage: status.Description,
	}
}

// ringLogExporter bridges the OpenTelemetry log SDK to a [ringbuf.Ring]. It
// is intentionally minimal: each log record is flattened to a
// [ringbuf.LogRecord] and appended synchronously.
//
// See [ringSpanExporter] for the RWMutex Shutdown-vs-Export rationale.
type ringLogExporter struct {
	ring    *ringbuf.Ring
	mu      sync.RWMutex
	stopped bool
}

func newRingLogExporter(ring *ringbuf.Ring) *ringLogExporter {
	return &ringLogExporter{ring: ring}
}

// Export appends each record to the ring buffer.
func (e *ringLogExporter) Export(_ context.Context, records []log.Record) error {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.stopped {
		return nil
	}
	for i := range records {
		e.ring.RecordLog(logToRecord(&records[i]))
	}
	return nil
}

// Shutdown marks the exporter as stopped; subsequent exports become no-ops.
// The write lock fence guarantees no in-flight Export can still be writing
// to the ring once Shutdown returns.
func (e *ringLogExporter) Shutdown(_ context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = true
	return nil
}

// ForceFlush is a no-op: the ring exporter is synchronous and has nothing to
// flush.
func (e *ringLogExporter) ForceFlush(_ context.Context) error {
	return nil
}

func logToRecord(rec *log.Record) ringbuf.LogRecord {
	attrs := make(map[string]any)
	rec.WalkAttributes(func(kv otellog.KeyValue) bool {
		attrs[string(kv.Key)] = logValueToAny(kv.Value)
		return true
	})
	if len(attrs) == 0 {
		attrs = nil
	}
	ts := rec.Timestamp()
	if ts.IsZero() {
		ts = rec.ObservedTimestamp()
	}
	return ringbuf.LogRecord{
		Timestamp:  ts,
		Severity:   rec.Severity().String(),
		Body:       rec.Body().AsString(),
		Attributes: attrs,
	}
}

// ringMetricExporter bridges the OpenTelemetry metric SDK to a
// [ringbuf.Ring]. The exporter declares cumulative temporality and the
// SDK-default aggregation; histograms are flattened to one [ringbuf.MetricPoint]
// per data point with count/sum surfaced as attributes namespaced under
// "otel.*" so caller instrument attributes named "count"/"sum" are
// preserved verbatim.
//
// See [ringSpanExporter] for the RWMutex Shutdown-vs-Export rationale.
type ringMetricExporter struct {
	ring    *ringbuf.Ring
	mu      sync.RWMutex
	stopped bool
}

func newRingMetricExporter(ring *ringbuf.Ring) *ringMetricExporter {
	return &ringMetricExporter{ring: ring}
}

// Temporality returns cumulative temporality for every instrument kind.
func (e *ringMetricExporter) Temporality(_ sdkmetric.InstrumentKind) metricdata.Temporality {
	return metricdata.CumulativeTemporality
}

// Aggregation returns the default aggregation for every instrument kind so
// the ring exporter follows whatever the user configured at the SDK level.
func (e *ringMetricExporter) Aggregation(_ sdkmetric.InstrumentKind) sdkmetric.Aggregation {
	return sdkmetric.AggregationDefault{}
}

// Export flattens each metric data point into the ring buffer.
func (e *ringMetricExporter) Export(_ context.Context, rm *metricdata.ResourceMetrics) error {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.stopped || rm == nil {
		return nil
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			e.recordAggregation(m)
		}
	}
	return nil
}

// ForceFlush is a no-op; the ring exporter is synchronous.
func (e *ringMetricExporter) ForceFlush(_ context.Context) error {
	return nil
}

// Shutdown marks the exporter as stopped; subsequent exports become no-ops.
// The write lock fence guarantees no in-flight Export can still be writing
// to the ring once Shutdown returns.
func (e *ringMetricExporter) Shutdown(_ context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = true
	return nil
}

func (e *ringMetricExporter) recordAggregation(m metricdata.Metrics) {
	switch agg := m.Data.(type) {
	case metricdata.Sum[int64]:
		for _, dp := range agg.DataPoints {
			e.ring.RecordMetricPoint(ringbuf.MetricPoint{
				Name:       m.Name,
				Timestamp:  dp.Time,
				Value:      float64(dp.Value),
				Attributes: attributeSetToMap(dp.Attributes),
			})
		}
	case metricdata.Sum[float64]:
		for _, dp := range agg.DataPoints {
			e.ring.RecordMetricPoint(ringbuf.MetricPoint{
				Name:       m.Name,
				Timestamp:  dp.Time,
				Value:      dp.Value,
				Attributes: attributeSetToMap(dp.Attributes),
			})
		}
	case metricdata.Gauge[int64]:
		for _, dp := range agg.DataPoints {
			e.ring.RecordMetricPoint(ringbuf.MetricPoint{
				Name:       m.Name,
				Timestamp:  dp.Time,
				Value:      float64(dp.Value),
				Attributes: attributeSetToMap(dp.Attributes),
			})
		}
	case metricdata.Gauge[float64]:
		for _, dp := range agg.DataPoints {
			e.ring.RecordMetricPoint(ringbuf.MetricPoint{
				Name:       m.Name,
				Timestamp:  dp.Time,
				Value:      dp.Value,
				Attributes: attributeSetToMap(dp.Attributes),
			})
		}
	case metricdata.Histogram[int64]:
		for _, dp := range agg.DataPoints {
			attrs := attributeSetToMap(dp.Attributes)
			attrs[histAttrCount] = dp.Count
			attrs[histAttrSum] = float64(dp.Sum)
			e.ring.RecordMetricPoint(ringbuf.MetricPoint{
				Name:       m.Name,
				Timestamp:  dp.Time,
				Value:      float64(dp.Sum),
				Attributes: attrs,
			})
		}
	case metricdata.Histogram[float64]:
		for _, dp := range agg.DataPoints {
			attrs := attributeSetToMap(dp.Attributes)
			attrs[histAttrCount] = dp.Count
			attrs[histAttrSum] = dp.Sum
			e.ring.RecordMetricPoint(ringbuf.MetricPoint{
				Name:       m.Name,
				Timestamp:  dp.Time,
				Value:      dp.Sum,
				Attributes: attrs,
			})
		}
	}
}

func attributesToMap(attrs []attribute.KeyValue) map[string]any {
	if len(attrs) == 0 {
		return nil
	}
	out := make(map[string]any, len(attrs))
	for _, kv := range attrs {
		out[string(kv.Key)] = kv.Value.AsInterface()
	}
	return out
}

func attributeSetToMap(set attribute.Set) map[string]any {
	out := make(map[string]any, set.Len())
	iter := set.Iter()
	for iter.Next() {
		kv := iter.Attribute()
		out[string(kv.Key)] = kv.Value.AsInterface()
	}
	return out
}

func logValueToAny(v otellog.Value) any {
	switch v.Kind() {
	case otellog.KindBool:
		return v.AsBool()
	case otellog.KindInt64:
		return v.AsInt64()
	case otellog.KindFloat64:
		return v.AsFloat64()
	case otellog.KindString:
		return v.AsString()
	case otellog.KindBytes:
		return v.AsBytes()
	default:
		return v.AsString()
	}
}
