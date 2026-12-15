package observability

import (
	"context"
	"reflect"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	oteltrace "go.opentelemetry.io/otel/trace"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
)

func TestRingSpanExporter_Export(t *testing.T) {
	ring := ringbuf.New(100)
	exp := newRingSpanExporter(ring)

	traceID, _ := oteltrace.TraceIDFromHex("0102030405060708090a0b0c0d0e0f10")
	spanID, _ := oteltrace.SpanIDFromHex("0102030405060708")
	sc := oteltrace.NewSpanContext(oteltrace.SpanContextConfig{
		TraceID: traceID,
		SpanID:  spanID,
	})
	start := time.Unix(1700000000, 0).UTC()
	stub := tracetest.SpanStub{
		Name:        "demo",
		SpanContext: sc,
		StartTime:   start,
		EndTime:     start.Add(time.Second),
		Attributes:  []attribute.KeyValue{attribute.String("k", "v")},
		Status: sdktrace.Status{
			Code:        codes.Error,
			Description: "boom",
		},
	}
	if err := exp.ExportSpans(context.Background(), []sdktrace.ReadOnlySpan{stub.Snapshot()}); err != nil {
		t.Fatalf("ExportSpans error: %v", err)
	}

	got := ring.Spans(time.Time{}, 0)
	if len(got) != 1 {
		t.Fatalf("ring contained %d spans, want 1", len(got))
	}
	rec := got[0]
	if rec.Name != "demo" {
		t.Fatalf("Name = %q, want demo", rec.Name)
	}
	if rec.TraceID != "0102030405060708090a0b0c0d0e0f10" {
		t.Fatalf("TraceID = %q", rec.TraceID)
	}
	if rec.StatusCode != "ERROR" {
		t.Fatalf("StatusCode = %q, want ERROR", rec.StatusCode)
	}
	if rec.ErrorMessage != "boom" {
		t.Fatalf("ErrorMessage = %q, want boom", rec.ErrorMessage)
	}
	if rec.Attributes["k"] != "v" {
		t.Fatalf("Attributes[k] = %v, want v", rec.Attributes["k"])
	}
}

func TestRingSpanExporter_ShutdownStopsExports(t *testing.T) {
	ring := ringbuf.New(100)
	exp := newRingSpanExporter(ring)
	if err := exp.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown error: %v", err)
	}

	stub := tracetest.SpanStub{Name: "ignored"}
	if err := exp.ExportSpans(context.Background(), []sdktrace.ReadOnlySpan{stub.Snapshot()}); err != nil {
		t.Fatalf("ExportSpans after shutdown error: %v", err)
	}
	if got := ring.Spans(time.Time{}, 0); len(got) != 0 {
		t.Fatalf("ring contained %d spans after shutdown export, want 0", len(got))
	}
}

func TestRingLogExporter_Export(t *testing.T) {
	ring := ringbuf.New(100)
	exp := newRingLogExporter(ring)

	// Drive the exporter through the SDK provider so log.Record's
	// attribute-length limits are configured the way they are at runtime
	// (otherwise zero-value Records truncate every attribute value).
	provider := log.NewLoggerProvider(log.WithProcessor(log.NewSimpleProcessor(exp)))
	logger := provider.Logger("ring-test")

	// One case per attribute.Value kind the SDK can carry, so the
	// Value.AsInterface() conversion in logToRecord stays pinned to a
	// concrete Go type per kind rather than collapsing to strings.
	attrs := []attribute.KeyValue{
		attribute.String("user", "alice"),
		attribute.Bool("admin", true),
		attribute.Int64("attempt", 3),
		attribute.Float64("elapsed", 1.5),
		attribute.StringSlice("tags", []string{"a", "b"}),
		attribute.BoolSlice("flags", []bool{true, false}),
		attribute.Int64Slice("codes", []int64{7, 8}),
		attribute.Float64Slice("ratios", []float64{0.5, 2.5}),
	}
	want := map[string]any{
		"user":    "alice",
		"admin":   true,
		"attempt": int64(3),
		"elapsed": 1.5,
		"tags":    []string{"a", "b"},
		"flags":   []bool{true, false},
		"codes":   []int64{7, 8},
		"ratios":  []float64{0.5, 2.5},
	}

	var rec otellog.Record
	rec.SetTimestamp(time.Unix(1700000000, 0).UTC())
	rec.SetSeverity(otellog.SeverityInfo1)
	rec.SetBody(attribute.StringValue("hello"))
	rec.AddAttributes(attrs...)
	logger.Emit(context.Background(), rec)

	if err := provider.Shutdown(context.Background()); err != nil {
		t.Fatalf("provider shutdown error: %v", err)
	}

	got := ring.Logs(time.Time{}, 0)
	if len(got) != 1 {
		t.Fatalf("ring contained %d logs, want 1", len(got))
	}
	if got[0].Body != "hello" {
		t.Fatalf("Body = %q, want hello", got[0].Body)
	}
	if got[0].Severity != "INFO" {
		t.Fatalf("Severity = %q, want INFO", got[0].Severity)
	}
	if len(got[0].Attributes) != len(want) {
		t.Fatalf("Attributes = %v, want %d entries", got[0].Attributes, len(want))
	}
	for key, wantValue := range want {
		gotValue, ok := got[0].Attributes[key]
		if !ok {
			t.Errorf("Attributes[%q] missing", key)
			continue
		}
		if !reflect.DeepEqual(gotValue, wantValue) {
			t.Errorf("Attributes[%q] = %#v, want %#v", key, gotValue, wantValue)
		}
	}
}

func TestRingMetricExporter_ExportSum(t *testing.T) {
	ring := ringbuf.New(100)
	exp := newRingMetricExporter(ring)

	rm := &metricdata.ResourceMetrics{
		ScopeMetrics: []metricdata.ScopeMetrics{
			{
				Metrics: []metricdata.Metrics{
					{
						Name: "demo.counter",
						Data: metricdata.Sum[int64]{
							Temporality: metricdata.CumulativeTemporality,
							IsMonotonic: true,
							DataPoints: []metricdata.DataPoint[int64]{
								{
									Attributes: attribute.NewSet(attribute.String("route", "/x")),
									Time:       time.Unix(1700000000, 0).UTC(),
									Value:      42,
								},
							},
						},
					},
				},
			},
		},
	}
	if err := exp.Export(context.Background(), rm); err != nil {
		t.Fatalf("Export error: %v", err)
	}
	got := ring.Metrics(time.Time{}, 0)
	if len(got) != 1 {
		t.Fatalf("ring contained %d metrics, want 1", len(got))
	}
	if got[0].Name != "demo.counter" {
		t.Fatalf("Name = %q, want demo.counter", got[0].Name)
	}
	if got[0].Value != 42 {
		t.Fatalf("Value = %v, want 42", got[0].Value)
	}
	if got[0].Attributes["route"] != "/x" {
		t.Fatalf("Attributes[route] = %v, want /x", got[0].Attributes["route"])
	}
}

func TestRingMetricExporter_TemporalityAndAggregation(t *testing.T) {
	exp := newRingMetricExporter(ringbuf.New(100))
	if got := exp.Temporality(sdkmetric.InstrumentKindCounter); got != metricdata.CumulativeTemporality {
		t.Fatalf("Temporality = %v, want cumulative", got)
	}
	if _, ok := exp.Aggregation(sdkmetric.InstrumentKindCounter).(sdkmetric.AggregationDefault); !ok {
		t.Fatalf("Aggregation type = %T, want AggregationDefault", exp.Aggregation(sdkmetric.InstrumentKindCounter))
	}
}

// TestRingMetricExporter_HistogramAttributesNamespaced locks in the fix for
// caller-supplied attributes named "count"/"sum" colliding with the ring
// exporter's histogram metadata. The exporter must emit the histogram
// statistics under the "otel.count"/"otel.sum" keys and leave the caller's
// values untouched.
func TestRingMetricExporter_HistogramAttributesNamespaced(t *testing.T) {
	ring := ringbuf.New(100)
	exp := newRingMetricExporter(ring)

	rm := &metricdata.ResourceMetrics{
		ScopeMetrics: []metricdata.ScopeMetrics{
			{
				Metrics: []metricdata.Metrics{
					{
						Name: "demo.hist.int",
						Data: metricdata.Histogram[int64]{
							Temporality: metricdata.CumulativeTemporality,
							DataPoints: []metricdata.HistogramDataPoint[int64]{
								{
									Attributes: attribute.NewSet(
										attribute.Int("count", 99),
										attribute.String("sum", "user-sum"),
									),
									Time:  time.Unix(1700000000, 0).UTC(),
									Count: 7,
									Sum:   42,
								},
							},
						},
					},
					{
						Name: "demo.hist.float",
						Data: metricdata.Histogram[float64]{
							Temporality: metricdata.CumulativeTemporality,
							DataPoints: []metricdata.HistogramDataPoint[float64]{
								{
									Attributes: attribute.NewSet(
										attribute.Int("count", 11),
										attribute.Float64("sum", 3.14),
									),
									Time:  time.Unix(1700000001, 0).UTC(),
									Count: 3,
									Sum:   9.5,
								},
							},
						},
					},
				},
			},
		},
	}
	if err := exp.Export(context.Background(), rm); err != nil {
		t.Fatalf("Export error: %v", err)
	}

	got := ring.Metrics(time.Time{}, 0)
	if len(got) != 2 {
		t.Fatalf("ring contained %d metrics, want 2", len(got))
	}

	for _, mp := range got {
		if mp.Attributes["otel.count"] == nil {
			t.Errorf("%s: otel.count attribute not set; attrs=%v", mp.Name, mp.Attributes)
		}
		if mp.Attributes["otel.sum"] == nil {
			t.Errorf("%s: otel.sum attribute not set; attrs=%v", mp.Name, mp.Attributes)
		}
	}

	intPoint := got[0]
	if intPoint.Name != "demo.hist.int" {
		t.Fatalf("first metric Name = %q, want demo.hist.int", intPoint.Name)
	}
	if v, ok := intPoint.Attributes["count"].(int64); !ok || v != 99 {
		t.Errorf("caller count attr clobbered: %v (%T)", intPoint.Attributes["count"], intPoint.Attributes["count"])
	}
	if v, ok := intPoint.Attributes["sum"].(string); !ok || v != "user-sum" {
		t.Errorf("caller sum attr clobbered: %v (%T)", intPoint.Attributes["sum"], intPoint.Attributes["sum"])
	}
	if v, ok := intPoint.Attributes["otel.count"].(uint64); !ok || v != 7 {
		t.Errorf("otel.count = %v (%T), want uint64(7)", intPoint.Attributes["otel.count"], intPoint.Attributes["otel.count"])
	}
	if v, ok := intPoint.Attributes["otel.sum"].(float64); !ok || v != 42 {
		t.Errorf("otel.sum = %v (%T), want float64(42)", intPoint.Attributes["otel.sum"], intPoint.Attributes["otel.sum"])
	}

	floatPoint := got[1]
	if floatPoint.Name != "demo.hist.float" {
		t.Fatalf("second metric Name = %q, want demo.hist.float", floatPoint.Name)
	}
	if v, ok := floatPoint.Attributes["count"].(int64); !ok || v != 11 {
		t.Errorf("caller count attr clobbered: %v (%T)", floatPoint.Attributes["count"], floatPoint.Attributes["count"])
	}
	if v, ok := floatPoint.Attributes["sum"].(float64); !ok || v != 3.14 {
		t.Errorf("caller sum attr clobbered: %v (%T)", floatPoint.Attributes["sum"], floatPoint.Attributes["sum"])
	}
	if v, ok := floatPoint.Attributes["otel.sum"].(float64); !ok || v != 9.5 {
		t.Errorf("otel.sum = %v (%T), want 9.5", floatPoint.Attributes["otel.sum"], floatPoint.Attributes["otel.sum"])
	}
}
