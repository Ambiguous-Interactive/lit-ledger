package ringbuf

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestNew_ClampsCapacity(t *testing.T) {
	tests := []struct {
		name string
		in   int
		want int
	}{
		{name: "zero clamps to min", in: 0, want: MinCapacity},
		{name: "negative clamps to min", in: -10, want: MinCapacity},
		{name: "below min clamps", in: 50, want: MinCapacity},
		{name: "in range preserved", in: 500, want: 500},
		{name: "min preserved", in: MinCapacity, want: MinCapacity},
		{name: "max preserved", in: MaxCapacity, want: MaxCapacity},
		{name: "above max clamps", in: MaxCapacity + 1, want: MaxCapacity},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := New(tc.in)
			if r.Capacity() != tc.want {
				t.Fatalf("Capacity() = %d, want %d", r.Capacity(), tc.want)
			}
		})
	}
}

// TestNewWithCapacities_PerKindDefaults pins the Wave 2 stream C
// invariant: the default log ring is 5x deeper than every other kind so
// the dashboard's multi-severity log stream retains useful incident
// context, while spans/metrics/events stay at the historical 1000.
//
// A zero-valued Capacities struct fills every field with its production
// default, mirroring the Init wiring's "no env override" branch.
func TestNewWithCapacities_PerKindDefaults(t *testing.T) {
	r := NewWithCapacities(Capacities{})
	if got := r.LogCapacity(); got != DefaultLogRingCapacity {
		t.Fatalf("LogCapacity() = %d, want %d", got, DefaultLogRingCapacity)
	}
	if got := r.SpanCapacity(); got != DefaultSpanRingCapacity {
		t.Fatalf("SpanCapacity() = %d, want %d", got, DefaultSpanRingCapacity)
	}
	if got := r.MetricCapacity(); got != DefaultMetricRingCapacity {
		t.Fatalf("MetricCapacity() = %d, want %d", got, DefaultMetricRingCapacity)
	}
	if got := r.EventCapacity(); got != DefaultEventRingCapacity {
		t.Fatalf("EventCapacity() = %d, want %d", got, DefaultEventRingCapacity)
	}
	// The compatibility Capacity() shim returns the largest per-kind
	// capacity; today that is the log ring at 5000.
	if got := r.Capacity(); got != DefaultLogRingCapacity {
		t.Fatalf("Capacity() = %d, want %d (largest per-kind)", got, DefaultLogRingCapacity)
	}
}

// TestNewWithCapacities_ExplicitOverrides asserts an explicit per-kind
// value is honored verbatim (after clamping). Belt-and-suspenders
// against a future regression that silently drops user-supplied
// capacities back to the defaults.
func TestNewWithCapacities_ExplicitOverrides(t *testing.T) {
	r := NewWithCapacities(Capacities{
		Spans:   2500,
		Logs:    7500,
		Metrics: 1500,
		Events:  500, // below MinCapacity, clamps to 100
	})
	if got := r.SpanCapacity(); got != 2500 {
		t.Fatalf("SpanCapacity() = %d, want 2500", got)
	}
	if got := r.LogCapacity(); got != 7500 {
		t.Fatalf("LogCapacity() = %d, want 7500", got)
	}
	if got := r.MetricCapacity(); got != 1500 {
		t.Fatalf("MetricCapacity() = %d, want 1500", got)
	}
	// 500 is below MinCapacity (100? no, 500 >= 100); MinCapacity=100
	// so 500 stays. Verify clamp behaviour at the actual MinCapacity
	// boundary: a sub-min value gets clamped UP.
	if got := r.EventCapacity(); got != 500 {
		t.Fatalf("EventCapacity() = %d, want 500", got)
	}

	// Re-run with a sub-MinCapacity event ring to assert the clamp.
	r2 := NewWithCapacities(Capacities{Events: 5})
	if got := r2.EventCapacity(); got != MinCapacity {
		t.Fatalf("EventCapacity() = %d for sub-min input, want %d (MinCapacity)", got, MinCapacity)
	}
}

func TestRing_RoundTripsSpans(t *testing.T) {
	r := New(MinCapacity)
	now := time.Unix(1700000000, 0).UTC()
	for i := 0; i < 5; i++ {
		r.RecordSpan(SpanRecord{
			TraceID:   fmt.Sprintf("trace-%d", i),
			SpanID:    fmt.Sprintf("span-%d", i),
			Name:      fmt.Sprintf("op-%d", i),
			StartTime: now.Add(time.Duration(i) * time.Second),
			EndTime:   now.Add(time.Duration(i+1) * time.Second),
		})
	}

	got := r.Spans(time.Time{}, 0)
	if len(got) != 5 {
		t.Fatalf("Spans(zero,0) returned %d records, want 5", len(got))
	}
	for i, sp := range got {
		if sp.TraceID != fmt.Sprintf("trace-%d", i) {
			t.Fatalf("entry %d TraceID = %q, want trace-%d", i, sp.TraceID, i)
		}
	}
}

func TestRing_WrapAroundEvictsOldest(t *testing.T) {
	r := New(MinCapacity)
	cap := r.Capacity()
	total := cap + 10
	now := time.Unix(1700000000, 0).UTC()
	for i := 0; i < total; i++ {
		r.RecordLog(LogRecord{
			Timestamp: now.Add(time.Duration(i) * time.Millisecond),
			Severity:  "INFO",
			Body:      fmt.Sprintf("log-%d", i),
		})
	}

	got := r.Logs(time.Time{}, 0)
	if len(got) != cap {
		t.Fatalf("Logs returned %d, want %d (capacity)", len(got), cap)
	}
	// First retained record must be the (total - cap)th write.
	want := fmt.Sprintf("log-%d", total-cap)
	if got[0].Body != want {
		t.Fatalf("oldest record Body = %q, want %q", got[0].Body, want)
	}
	wantLast := fmt.Sprintf("log-%d", total-1)
	if got[len(got)-1].Body != wantLast {
		t.Fatalf("newest record Body = %q, want %q", got[len(got)-1].Body, wantLast)
	}
}

func TestRing_SinceFilter(t *testing.T) {
	r := New(MinCapacity)
	base := time.Unix(1700000000, 0).UTC()
	for i := 0; i < 10; i++ {
		r.RecordMetricPoint(MetricPoint{
			Name:      "demo",
			Timestamp: base.Add(time.Duration(i) * time.Second),
			Value:     float64(i),
		})
	}

	cutoff := base.Add(5 * time.Second)
	got := r.Metrics(cutoff, 0)
	if len(got) != 5 {
		t.Fatalf("Metrics(cutoff) returned %d, want 5", len(got))
	}
	if got[0].Value != 5 {
		t.Fatalf("first kept value = %v, want 5", got[0].Value)
	}
}

func TestRing_LimitReturnsMostRecent(t *testing.T) {
	r := New(MinCapacity)
	base := time.Unix(1700000000, 0).UTC()
	for i := 0; i < 50; i++ {
		r.RecordEvent(EventRecord{
			Timestamp: base.Add(time.Duration(i) * time.Second),
			Topic:     "books",
			Action:    "created",
			Payload:   []byte(fmt.Sprintf("payload-%d", i)),
		})
	}

	got := r.Events(time.Time{}, 5)
	if len(got) != 5 {
		t.Fatalf("Events limit=5 returned %d, want 5", len(got))
	}
	if string(got[0].Payload) != "payload-45" {
		t.Fatalf("first kept payload = %q, want payload-45", got[0].Payload)
	}
	if string(got[4].Payload) != "payload-49" {
		t.Fatalf("last kept payload = %q, want payload-49", got[4].Payload)
	}
}

func TestRing_EmptyReadsReturnNil(t *testing.T) {
	r := New(MinCapacity)
	if got := r.Spans(time.Time{}, 0); got != nil {
		t.Fatalf("Spans on empty ring = %v, want nil", got)
	}
	if got := r.Logs(time.Time{}, 0); got != nil {
		t.Fatalf("Logs on empty ring = %v, want nil", got)
	}
	if got := r.Metrics(time.Time{}, 0); got != nil {
		t.Fatalf("Metrics on empty ring = %v, want nil", got)
	}
	if got := r.Events(time.Time{}, 0); got != nil {
		t.Fatalf("Events on empty ring = %v, want nil", got)
	}
}

func TestRing_ConcurrentWrites(t *testing.T) {
	const goroutines = 100
	const opsPer = 1000
	r := New(MaxCapacity)

	var wg sync.WaitGroup
	wg.Add(goroutines * 4)
	for g := 0; g < goroutines; g++ {
		gID := g
		base := time.Unix(1700000000, int64(gID)).UTC()
		go func() {
			defer wg.Done()
			for i := 0; i < opsPer; i++ {
				r.RecordSpan(SpanRecord{
					TraceID:   fmt.Sprintf("g%d-t%d", gID, i),
					Name:      "op",
					StartTime: base.Add(time.Duration(i) * time.Microsecond),
					EndTime:   base.Add(time.Duration(i+1) * time.Microsecond),
				})
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < opsPer; i++ {
				r.RecordLog(LogRecord{
					Timestamp: base.Add(time.Duration(i) * time.Microsecond),
					Severity:  "INFO",
					Body:      "msg",
				})
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < opsPer; i++ {
				r.RecordMetricPoint(MetricPoint{
					Name:      "counter",
					Timestamp: base.Add(time.Duration(i) * time.Microsecond),
					Value:     float64(i),
				})
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < opsPer; i++ {
				r.RecordEvent(EventRecord{
					Timestamp: base.Add(time.Duration(i) * time.Microsecond),
					Topic:     "books",
					Action:    "created",
				})
			}
		}()
	}
	wg.Wait()

	if got := len(r.Spans(time.Time{}, 0)); got != MaxCapacity {
		t.Fatalf("len(Spans) = %d, want %d", got, MaxCapacity)
	}
	if got := len(r.Logs(time.Time{}, 0)); got != MaxCapacity {
		t.Fatalf("len(Logs) = %d, want %d", got, MaxCapacity)
	}
	if got := len(r.Metrics(time.Time{}, 0)); got != MaxCapacity {
		t.Fatalf("len(Metrics) = %d, want %d", got, MaxCapacity)
	}
	if got := len(r.Events(time.Time{}, 0)); got != MaxCapacity {
		t.Fatalf("len(Events) = %d, want %d", got, MaxCapacity)
	}
}

func TestRing_ReadCopyDoesNotAlias(t *testing.T) {
	r := New(MinCapacity)
	r.RecordLog(LogRecord{Timestamp: time.Now(), Severity: "INFO", Body: "before"})

	got := r.Logs(time.Time{}, 0)
	if len(got) != 1 {
		t.Fatalf("Logs returned %d, want 1", len(got))
	}
	got[0].Body = "mutated"

	again := r.Logs(time.Time{}, 0)
	if again[0].Body != "before" {
		t.Fatalf("ring entry mutated through caller alias: %q", again[0].Body)
	}
}
