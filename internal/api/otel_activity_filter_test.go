// Package api otel_activity_filter_test.go pins the activity drill-down
// filter contract on the read-only observability surface. The filter is
// the wire counterpart of the `services.WithActivity`-tagged context;
// the Activity drill-down page uses it to narrow logs/spans/events to
// one in-flight job. See `internal/api/otel.go` doc comments on Spans,
// Logs, and Events.
package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
)

// TestLogs_FiltersByActivity seeds the ring with three log records (one
// matching the filter, two not) and asserts only the matching one is
// returned when both `?activityKind=` and `?activityId=` are supplied.
// A half-set filter (kind only, or id only) is treated as no-filter so
// the call site can build the filter incrementally without surfacing a
// silently-empty drill-down page.
func TestLogs_FiltersByActivity(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	ring.RecordLog(ringbuf.LogRecord{
		Timestamp: now, Severity: "INFO", Body: "untagged",
	})
	ring.RecordLog(ringbuf.LogRecord{
		Timestamp: now, Severity: "INFO", Body: "different-job",
		Attributes: map[string]any{
			observability.ActivityAttrKind: "enrichment_job",
			observability.ActivityAttrID:   "99",
		},
	})
	ring.RecordLog(ringbuf.LogRecord{
		Timestamp: now, Severity: "INFO", Body: "matching",
		Attributes: map[string]any{
			observability.ActivityAttrKind: "enrichment_job",
			observability.ActivityAttrID:   "42",
		},
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.LogDTO]](t,
		server.URL+"/api/otel/logs?activityKind=enrichment_job&activityId=42")
	if got := len(resp.Data); got != 1 {
		t.Fatalf("len(logs) = %d, want 1; got=%+v", got, resp.Data)
	}
	if resp.Data[0].Body != "matching" {
		t.Fatalf("matched body = %q, want %q", resp.Data[0].Body, "matching")
	}

	// Half-set filter (kind only) ⇒ behaves as no-filter, returns all 3.
	respKindOnly := getJSON[listResponse[api.LogDTO]](t,
		server.URL+"/api/otel/logs?activityKind=enrichment_job")
	if got := len(respKindOnly.Data); got != 3 {
		t.Fatalf("kind-only filter: len(logs) = %d, want 3 (no-filter fallback)", got)
	}

	// Half-set filter (id only) ⇒ behaves as no-filter, returns all 3.
	respIDOnly := getJSON[listResponse[api.LogDTO]](t,
		server.URL+"/api/otel/logs?activityId=42")
	if got := len(respIDOnly.Data); got != 3 {
		t.Fatalf("id-only filter: len(logs) = %d, want 3 (no-filter fallback)", got)
	}
}

// TestSpans_FiltersByActivity mirrors TestLogs_FiltersByActivity for the
// spans handler.
func TestSpans_FiltersByActivity(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID: "11111111111111111111111111111111", SpanID: "1111111111111111",
		Name: "untagged", StartTime: now, EndTime: now.Add(time.Millisecond),
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID: "22222222222222222222222222222222", SpanID: "2222222222222222",
		Name: "different-sync", StartTime: now, EndTime: now.Add(time.Millisecond),
		Attributes: map[string]any{
			observability.ActivityAttrKind: "calibre_sync",
			observability.ActivityAttrID:   "77",
		},
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID: "33333333333333333333333333333333", SpanID: "3333333333333333",
		Name: "matching", StartTime: now, EndTime: now.Add(time.Millisecond),
		Attributes: map[string]any{
			observability.ActivityAttrKind: "calibre_sync",
			observability.ActivityAttrID:   "12",
		},
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.SpanDTO]](t,
		server.URL+"/api/otel/spans?activityKind=calibre_sync&activityId=12")
	if got := len(resp.Data); got != 1 {
		t.Fatalf("len(spans) = %d, want 1; got=%+v", got, resp.Data)
	}
	if resp.Data[0].Name != "matching" {
		t.Fatalf("matched name = %q, want %q", resp.Data[0].Name, "matching")
	}
}

// TestEvents_FiltersByActivity asserts the Events handler joins the
// activity filter on the (ResourceType, ResourceID) pair when the
// resource is an activity-shaped one. Untagged generic events drop out
// of a filtered response so the drill-down's Events tab doesn't surface
// unrelated traffic.
func TestEvents_FiltersByActivity(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	ring.RecordEvent(ringbuf.EventRecord{
		Timestamp: now, Topic: "system", Action: "boot",
	})
	ring.RecordEvent(ringbuf.EventRecord{
		Timestamp: now, Topic: "jobs", Action: "status",
		ResourceType: "enrichment_job", ResourceID: "999",
	})
	ring.RecordEvent(ringbuf.EventRecord{
		Timestamp: now, Topic: "jobs", Action: "progress",
		ResourceType: "mega_backup", ResourceID: "5",
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.EventDTO]](t,
		server.URL+"/api/otel/events?activityKind=mega_backup&activityId=5")
	if got := len(resp.Data); got != 1 {
		t.Fatalf("len(events) = %d, want 1; got=%+v", got, resp.Data)
	}
	if resp.Data[0].ResourceID != "5" || resp.Data[0].ResourceType != "mega_backup" {
		t.Fatalf("matched event = %+v, want mega_backup/5", resp.Data[0])
	}
	// Attributes pair must be populated so the frontend can treat it
	// the same as the logs/spans shape.
	if got := resp.Data[0].Attributes[observability.ActivityAttrKind]; got != "mega_backup" {
		t.Fatalf("attributes[kind] = %q, want mega_backup", got)
	}
	if got := resp.Data[0].Attributes[observability.ActivityAttrID]; got != "5" {
		t.Fatalf("attributes[id] = %q, want 5", got)
	}
}

// TestEvents_FiltersByActivity_NoMatch asserts the empty-result case
// renders cleanly: every record is dropped, Meta.Total reflects 0,
// not the pre-filter ring population.
func TestEvents_FiltersByActivity_NoMatch(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	ring.RecordEvent(ringbuf.EventRecord{
		Timestamp: now, Topic: "system", Action: "boot",
	})
	ring.RecordEvent(ringbuf.EventRecord{
		Timestamp: now, Topic: "jobs", Action: "status",
		ResourceType: "enrichment_job", ResourceID: "1",
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.EventDTO]](t,
		server.URL+"/api/otel/events?activityKind=enrichment_job&activityId=99")
	if got := len(resp.Data); got != 0 {
		t.Fatalf("len(events) = %d, want 0", got)
	}
	if resp.Meta.Total != 0 {
		t.Fatalf("meta.total = %d, want 0 (post-filter count, not ring population)", resp.Meta.Total)
	}
}

// TestParseActivityFilter_Behaviors pins the half-set fallthrough
// behavior end-to-end via the public handler — both kind and id must be
// non-empty for the filter to apply, otherwise the response includes
// every record (the call site can incrementally build the filter
// without surfacing a confusing empty page mid-keystroke).
func TestParseActivityFilter_Behaviors(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "a"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "b"})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	cases := []struct {
		name  string
		query string
		want  int
	}{
		{name: "no params", query: "", want: 2},
		{name: "kind only", query: "?activityKind=enrichment_job", want: 2},
		{name: "id only", query: "?activityId=42", want: 2},
		{name: "both empty", query: "?activityKind=&activityId=", want: 2},
		{name: "both whitespace", query: "?activityKind=%20&activityId=%20", want: 2},
		{name: "both set, no match", query: "?activityKind=enrichment_job&activityId=42", want: 0},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp, err := http.Get(server.URL + "/api/otel/logs" + tc.query) //nolint:gosec
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			r := getJSON[listResponse[api.LogDTO]](t, server.URL+"/api/otel/logs"+tc.query)
			if got := len(r.Data); got != tc.want {
				t.Fatalf("%s: len = %d, want %d", tc.name, got, tc.want)
			}
		})
	}
}
