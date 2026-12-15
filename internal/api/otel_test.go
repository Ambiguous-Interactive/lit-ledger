package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
)

// TestOTELHandlerSpansFiltersBySinceAndStatus seeds the ring with three
// spans, then asserts the handler's `since` and `status` filters narrow
// the response correctly.
func TestOTELHandlerSpansFiltersBySinceAndStatus(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    "11111111111111111111111111111111",
		SpanID:     "1111111111111111",
		Name:       "old-ok",
		StartTime:  now.Add(-2 * time.Hour),
		EndTime:    now.Add(-2 * time.Hour).Add(10 * time.Millisecond),
		StatusCode: "OK",
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    "22222222222222222222222222222222",
		SpanID:     "2222222222222222",
		Name:       "recent-ok",
		StartTime:  now,
		EndTime:    now.Add(15 * time.Millisecond),
		StatusCode: "OK",
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:      "33333333333333333333333333333333",
		SpanID:       "3333333333333333",
		Name:         "recent-error",
		StartTime:    now,
		EndTime:      now.Add(20 * time.Millisecond),
		StatusCode:   "ERROR",
		ErrorMessage: "boom",
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	since := now.Add(-time.Minute).Format(time.RFC3339)
	resp := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans?since="+since)
	if got := len(resp.Data); got != 2 {
		t.Fatalf("len(spans) = %d, want 2 (since filter)", got)
	}
	for _, s := range resp.Data {
		if s.Name == "old-ok" {
			t.Fatalf("since filter did not exclude old-ok span: %+v", s)
		}
		if s.DurationMS == 0 {
			t.Errorf("span %q has zero DurationMS", s.Name)
		}
	}

	respErr := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans?status=error")
	if got := len(respErr.Data); got != 1 {
		t.Fatalf("len(error spans) = %d, want 1", got)
	}
	if respErr.Data[0].Name != "recent-error" {
		t.Fatalf("error span name = %q, want recent-error", respErr.Data[0].Name)
	}
}

// TestOTELHandlerLogsFiltersByLevel checks the (multi-)level filter is
// case-insensitive on input and exact-match on the canonical uppercase
// severity. Single `?level=warn` matches a record whose severity is
// "WARN" verbatim — the legacy substring path that also matched
// "WARNING" is gone (Wave 2 stream C).
func TestOTELHandlerLogsFiltersByLevel(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "hello"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "WARN", Body: "warn"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "ERROR", Body: "boom"})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.LogDTO]](t, server.URL+"/api/otel/logs?level=warn")
	if got := len(resp.Data); got != 1 {
		t.Fatalf("len(logs) = %d, want 1", got)
	}
	if resp.Data[0].Body != "warn" {
		t.Fatalf("log body = %q, want %q", resp.Data[0].Body, "warn")
	}
}

// TestSpansHandler_RouteFilter pins the new ?route= query param: an
// http.route attribute exact match narrows the ring scan to the matching
// span. Spans missing the attribute are dropped.
func TestSpansHandler_RouteFilter(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    "11111111111111111111111111111111",
		SpanID:     "1111111111111111",
		Name:       "books-handler",
		StartTime:  now,
		EndTime:    now.Add(5 * time.Millisecond),
		Attributes: map[string]any{"http.route": "/api/books"},
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    "22222222222222222222222222222222",
		SpanID:     "2222222222222222",
		Name:       "authors-handler",
		StartTime:  now,
		EndTime:    now.Add(7 * time.Millisecond),
		Attributes: map[string]any{"http.route": "/api/authors"},
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:   "33333333333333333333333333333333",
		SpanID:    "3333333333333333",
		Name:      "untagged",
		StartTime: now,
		EndTime:   now.Add(2 * time.Millisecond),
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans?route=/api/books")
	if got := len(resp.Data); got != 1 {
		t.Fatalf("len(spans) = %d, want 1", got)
	}
	if resp.Data[0].Name != "books-handler" {
		t.Fatalf("span name = %q, want books-handler", resp.Data[0].Name)
	}
}

// TestSpansHandler_RouteFilter_Multiple asserts repeated ?route= params
// produce a union (OR semantics within the same filter; AND semantics
// across different filters).
func TestSpansHandler_RouteFilter_Multiple(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	for _, route := range []string{"/api/books", "/api/authors", "/api/loans"} {
		ring.RecordSpan(ringbuf.SpanRecord{
			TraceID:    strings.Repeat("a", 32),
			SpanID:     strings.Repeat("b", 16),
			Name:       route,
			StartTime:  now,
			EndTime:    now.Add(time.Millisecond),
			Attributes: map[string]any{"http.route": route},
		})
	}

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans?route=/api/books&route=/api/authors")
	if got := len(resp.Data); got != 2 {
		t.Fatalf("len(spans) = %d, want 2 (books + authors union)", got)
	}
	got := map[string]bool{}
	for _, s := range resp.Data {
		got[s.Name] = true
	}
	if !got["/api/books"] || !got["/api/authors"] {
		t.Fatalf("expected /api/books and /api/authors in result; got %+v", got)
	}
	if got["/api/loans"] {
		t.Fatalf("/api/loans should not be in the union")
	}
}

// TestSpansHandler_ProviderScope_Internal asserts ?scope=internal keeps
// only spans whose provider attribute is empty/missing.
func TestSpansHandler_ProviderScope_Internal(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    strings.Repeat("a", 32),
		SpanID:     strings.Repeat("1", 16),
		Name:       "internal-1",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		Attributes: map[string]any{"http.route": "/api/books"},
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    strings.Repeat("b", 32),
		SpanID:     strings.Repeat("2", 16),
		Name:       "external-tastedive",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		Attributes: map[string]any{"provider": "tastedive"},
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans?scope=internal")
	if got := len(resp.Data); got != 1 {
		t.Fatalf("len(spans) = %d, want 1", got)
	}
	if resp.Data[0].Name != "internal-1" {
		t.Fatalf("span name = %q, want internal-1", resp.Data[0].Name)
	}
}

// TestSpansHandler_ProviderScope_External pins the inverse: scope=external
// keeps only provider-tagged spans. Combined with TestSpansHandler_-
// ProviderScope_Internal these two cover the entire scope-knob branch
// table.
func TestSpansHandler_ProviderScope_External(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    strings.Repeat("a", 32),
		SpanID:     strings.Repeat("1", 16),
		Name:       "internal-1",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		Attributes: map[string]any{"http.route": "/api/books"},
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    strings.Repeat("b", 32),
		SpanID:     strings.Repeat("2", 16),
		Name:       "external-tastedive",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		Attributes: map[string]any{"provider": "tastedive"},
	})
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    strings.Repeat("c", 32),
		SpanID:     strings.Repeat("3", 16),
		Name:       "external-google",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		Attributes: map[string]any{"provider": "google_books"},
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans?scope=external")
	if got := len(resp.Data); got != 2 {
		t.Fatalf("len(spans) = %d, want 2 (both provider-tagged)", got)
	}
	for _, s := range resp.Data {
		if s.Attributes["provider"] == "" {
			t.Fatalf("scope=external returned an internal span: %+v", s)
		}
	}
}

// TestSpansHandler_InvalidScope_Returns400 pins the validation contract
// for the ?scope= query parameter: an unknown literal must surface a
// structured services.ValidationError (status 400, message prefixed with
// "scope:") rather than being silently treated as scopeAll. The error
// envelope shape mirrors the convention used by sibling export tests
// (see TestExport_RejectsOffsetParam) — `Field` is not a serialised
// envelope field, but the rendered Message is `<Field>: <Message>` so
// asserting the `scope:` prefix proves the rejection came from the scope
// guard (parseScopeFilter) rather than another validation path.
func TestSpansHandler_InvalidScope_Returns400(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp, err := http.Get(server.URL + "/api/otel/spans?scope=banana") //nolint:gosec
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	var envelope struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if envelope.Error.Code != http.StatusBadRequest {
		t.Fatalf("envelope.error.code = %d, want 400", envelope.Error.Code)
	}
	if !strings.HasPrefix(envelope.Error.Message, "scope:") {
		t.Fatalf("envelope.error.message = %q, want scope:-prefixed message", envelope.Error.Message)
	}
}

// TestSpansHandler_RouteAndProvider_Compose asserts the route filter and
// the provider filter compose with AND semantics — a span must satisfy
// every supplied filter to be returned.
func TestSpansHandler_RouteAndProvider_Compose(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	// route=/api/books, provider=google_books — match
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    strings.Repeat("a", 32),
		SpanID:     strings.Repeat("1", 16),
		Name:       "match",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		Attributes: map[string]any{"http.route": "/api/books", "provider": "google_books"},
	})
	// route=/api/books, provider=tastedive — route matches, provider doesn't
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    strings.Repeat("b", 32),
		SpanID:     strings.Repeat("2", 16),
		Name:       "wrong-provider",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		Attributes: map[string]any{"http.route": "/api/books", "provider": "tastedive"},
	})
	// route=/api/authors, provider=google_books — provider matches, route doesn't
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    strings.Repeat("c", 32),
		SpanID:     strings.Repeat("3", 16),
		Name:       "wrong-route",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		Attributes: map[string]any{"http.route": "/api/authors", "provider": "google_books"},
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans?route=/api/books&provider=google_books")
	if got := len(resp.Data); got != 1 {
		t.Fatalf("len(spans) = %d, want 1 (AND semantics)", got)
	}
	if resp.Data[0].Name != "match" {
		t.Fatalf("span name = %q, want match", resp.Data[0].Name)
	}
}

// TestSpansHandler_NoFilters_PreservesBehavior ensures the default no-
// filter path remains a passthrough — every recorded span comes back.
// Wave 2 stream B's new filters are strictly additive.
func TestSpansHandler_NoFilters_PreservesBehavior(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	for i := 0; i < 5; i++ {
		ring.RecordSpan(ringbuf.SpanRecord{
			TraceID:   strings.Repeat("a", 32),
			SpanID:    strings.Repeat("b", 16),
			Name:      fmt.Sprintf("op-%d", i),
			StartTime: now,
			EndTime:   now.Add(time.Millisecond),
		})
	}

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans")
	if got := len(resp.Data); got != 5 {
		t.Fatalf("len(spans) = %d, want 5", got)
	}
}

// TestLogsHandler_MultipleLevels — repeated ?level= params return the
// union of records whose severity matches any value (exact, uppercase).
// `?level=err` (lowercase) also normalizes to `ERR`, which is NOT a
// substring of "ERROR" under exact-match semantics, so it returns zero.
func TestLogsHandler_MultipleLevels(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "info"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "WARN", Body: "warn"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "ERROR", Body: "boom"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "DEBUG", Body: "debug"})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	// Multi-level union.
	resp := getJSON[listResponse[api.LogDTO]](t, server.URL+"/api/otel/logs?level=WARN&level=ERROR")
	if got := len(resp.Data); got != 2 {
		t.Fatalf("len(logs) = %d, want 2", got)
	}
	got := map[string]bool{}
	for _, l := range resp.Data {
		got[l.Severity] = true
	}
	if !got["WARN"] || !got["ERROR"] {
		t.Fatalf("expected WARN and ERROR; got %+v", got)
	}

	// `level=err` normalizes to `ERR`. Under exact-match semantics
	// (post-Wave-2 stream C) `ERR` ≠ `ERROR`, so the result is empty.
	// This is the intentional break with the old substring filter.
	respErr := getJSON[listResponse[api.LogDTO]](t, server.URL+"/api/otel/logs?level=err")
	if got := len(respErr.Data); got != 0 {
		t.Fatalf("len(logs for ?level=err) = %d, want 0 (exact match; substring matching retired)", got)
	}
}

// TestLogsHandler_BeforeCursor pins the cursor pagination contract: the
// `before` query bounds the ring scan to records strictly older than the
// cursor.
func TestLogsHandler_BeforeCursor(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	t1 := time.Now().UTC().Add(-3 * time.Second).Truncate(time.Second)
	t2 := t1.Add(time.Second)
	t3 := t2.Add(time.Second)

	ring.RecordLog(ringbuf.LogRecord{Timestamp: t1, Severity: "INFO", Body: "t1"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: t2, Severity: "INFO", Body: "t2"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: t3, Severity: "INFO", Body: "t3"})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.LogDTO]](t, server.URL+"/api/otel/logs?before="+t3.Format(time.RFC3339))
	if got := len(resp.Data); got != 2 {
		t.Fatalf("len(logs) = %d, want 2 (t1 + t2)", got)
	}
	bodies := map[string]bool{}
	for _, l := range resp.Data {
		bodies[l.Body] = true
	}
	if !bodies["t1"] || !bodies["t2"] {
		t.Fatalf("expected t1 + t2; got %+v", bodies)
	}
	if bodies["t3"] {
		t.Fatalf("t3 must be excluded; cursor is exclusive")
	}
}

// TestLogsHandler_BeforeAndSince_Compose asserts the two cursor
// boundaries can be combined: ?since=lo&before=hi produces a left-
// closed / right-open interval [lo, hi).
func TestLogsHandler_BeforeAndSince_Compose(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	t1 := time.Now().UTC().Add(-4 * time.Second).Truncate(time.Second)
	t2 := t1.Add(time.Second)
	t3 := t2.Add(time.Second)
	t4 := t3.Add(time.Second)

	ring.RecordLog(ringbuf.LogRecord{Timestamp: t1, Severity: "INFO", Body: "t1"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: t2, Severity: "INFO", Body: "t2"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: t3, Severity: "INFO", Body: "t3"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: t4, Severity: "INFO", Body: "t4"})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	url := fmt.Sprintf("%s/api/otel/logs?since=%s&before=%s",
		server.URL,
		t2.Format(time.RFC3339),
		t4.Format(time.RFC3339),
	)
	resp := getJSON[listResponse[api.LogDTO]](t, url)
	if got := len(resp.Data); got != 2 {
		t.Fatalf("len(logs) = %d, want 2 (t2 + t3)", got)
	}
	bodies := map[string]bool{}
	for _, l := range resp.Data {
		bodies[l.Body] = true
	}
	if !bodies["t2"] || !bodies["t3"] {
		t.Fatalf("expected t2 + t3 in result; got %+v", bodies)
	}
}

// TestLogsHandler_DefaultPreservesBehavior — without any ?level= params,
// all records come through. Wave 2 stream C's multi-severity is strictly
// additive; the default response shape is unchanged.
func TestLogsHandler_DefaultPreservesBehavior(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	for _, sev := range []string{"INFO", "WARN", "ERROR", "DEBUG"} {
		ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: sev, Body: sev})
	}

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.LogDTO]](t, server.URL+"/api/otel/logs")
	if got := len(resp.Data); got != 4 {
		t.Fatalf("len(logs) = %d, want 4 (no filter)", got)
	}
}

// TestOTELHandlerMetricsFiltersByName checks the exact-match name filter.
func TestOTELHandlerMetricsFiltersByName(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "http.server.requests", Timestamp: now, Value: 1})
	ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "http.server.requests", Timestamp: now, Value: 2})
	ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "books.created", Timestamp: now, Value: 7})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.MetricPointDTO]](t, server.URL+"/api/otel/metrics?name=http.server.requests")
	if got := len(resp.Data); got != 2 {
		t.Fatalf("len(metrics) = %d, want 2", got)
	}
	for _, p := range resp.Data {
		if p.Name != "http.server.requests" {
			t.Fatalf("metric name = %q, want http.server.requests", p.Name)
		}
	}
}

// TestOTELHandlerEventsRespectsLimit asserts the events endpoint honours
// the `limit` parameter and that Meta.Total reports the unfiltered ring
// population (NOT the truncated `len(out)`). A previous regression had
// every handler call `unpagedListMetadata(len(out))` which made
// `meta.total` lie to callers asking `?limit=N`: with 5 records and
// `?limit=2` the response would falsely report `total=2`.
func TestOTELHandlerEventsRespectsLimit(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	for i := 0; i < 5; i++ {
		ring.RecordEvent(ringbuf.EventRecord{
			Topic:     "books",
			Action:    "created",
			Timestamp: now.Add(time.Duration(i) * time.Second),
			Sequence:  uint64(i + 1),
		})
	}

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := getJSON[listResponse[api.EventDTO]](t, server.URL+"/api/otel/events?limit=2")
	if got := len(resp.Data); got != 2 {
		t.Fatalf("len(events) = %d, want 2", got)
	}
	// Latest two should be sequences 4 and 5.
	if resp.Data[0].Sequence != 4 || resp.Data[1].Sequence != 5 {
		t.Fatalf("sequences = %d,%d, want 4,5", resp.Data[0].Sequence, resp.Data[1].Sequence)
	}
	// meta.total reflects the FULL ring population (5), not the page (2).
	if resp.Meta.Total != 5 {
		t.Fatalf("meta.total = %d, want 5 (truncation must not lie)", resp.Meta.Total)
	}
	if resp.Meta.Limit != 2 {
		t.Fatalf("meta.limit = %d, want 2", resp.Meta.Limit)
	}
	if resp.Meta.Offset != 0 {
		t.Fatalf("meta.offset = %d, want 0", resp.Meta.Offset)
	}
}

// TestOTELHandlerMetaTotalReflectsFilteredPopulation pins the
// total>limit invariant for every /api/otel/* endpoint that supports
// secondary filters. A request with `?limit=2&status=ERROR` against a
// ring containing four ERROR spans must report `total=4, limit=2`.
func TestOTELHandlerMetaTotalReflectsFilteredPopulation(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	// Spans: 4 ERROR, 1 OK. With ?status=error&limit=2 we expect
	// total=4 (matching the filter), limit=2, len(data)=2.
	for i := 0; i < 4; i++ {
		ring.RecordSpan(ringbuf.SpanRecord{
			TraceID:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			SpanID:     "bbbbbbbbbbbbbbbb",
			Name:       "err",
			StartTime:  now.Add(time.Duration(i) * time.Millisecond),
			EndTime:    now.Add(time.Duration(i+1) * time.Millisecond),
			StatusCode: "ERROR",
		})
	}
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:    "cccccccccccccccccccccccccccccccc",
		SpanID:     "dddddddddddddddd",
		Name:       "ok",
		StartTime:  now,
		EndTime:    now.Add(time.Millisecond),
		StatusCode: "OK",
	})

	// Logs: 3 WARN, 2 INFO. With ?level=WARN&limit=1 expect total=3.
	for i := 0; i < 3; i++ {
		ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "WARN", Body: "warn"})
	}
	for i := 0; i < 2; i++ {
		ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "info"})
	}

	// Metrics: 5 named, 1 other. With ?name=http.server.requests&limit=2
	// expect total=5.
	for i := 0; i < 5; i++ {
		ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "http.server.requests", Timestamp: now, Value: float64(i)})
	}
	ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "books.created", Timestamp: now, Value: 1})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	spans := getJSON[listResponse[api.SpanDTO]](t, server.URL+"/api/otel/spans?status=error&limit=2")
	if spans.Meta.Total != 4 {
		t.Fatalf("spans meta.total = %d, want 4", spans.Meta.Total)
	}
	if spans.Meta.Limit != 2 {
		t.Fatalf("spans meta.limit = %d, want 2", spans.Meta.Limit)
	}
	if got := len(spans.Data); got != 2 {
		t.Fatalf("spans len(data) = %d, want 2", got)
	}

	logs := getJSON[listResponse[api.LogDTO]](t, server.URL+"/api/otel/logs?level=WARN&limit=1")
	if logs.Meta.Total != 3 {
		t.Fatalf("logs meta.total = %d, want 3", logs.Meta.Total)
	}
	if logs.Meta.Limit != 1 {
		t.Fatalf("logs meta.limit = %d, want 1", logs.Meta.Limit)
	}
	if got := len(logs.Data); got != 1 {
		t.Fatalf("logs len(data) = %d, want 1", got)
	}

	metrics := getJSON[listResponse[api.MetricPointDTO]](t, server.URL+"/api/otel/metrics?name=http.server.requests&limit=2")
	if metrics.Meta.Total != 5 {
		t.Fatalf("metrics meta.total = %d, want 5", metrics.Meta.Total)
	}
	if metrics.Meta.Limit != 2 {
		t.Fatalf("metrics meta.limit = %d, want 2", metrics.Meta.Limit)
	}
	if got := len(metrics.Data); got != 2 {
		t.Fatalf("metrics len(data) = %d, want 2", got)
	}
}

// TestOTELHandlerDTOJSONTagsAreCamelCase pins that the wire shape uses
// camelCase keys for every field the project's other DTOs spell with
// camelCase. A regression to snake_case (`trace_id`, `span_id`,
// `start_time`, `error_message`, `resource_type`, ...) breaks the
// frontend's typed parser.
func TestOTELHandlerDTOJSONTagsAreCamelCase(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()

	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:      "11111111111111111111111111111111",
		SpanID:       "1111111111111111",
		Name:         "tag-shape",
		StartTime:    now,
		EndTime:      now.Add(5 * time.Millisecond),
		StatusCode:   "ERROR",
		ErrorMessage: "boom",
	})
	ring.RecordEvent(ringbuf.EventRecord{
		Topic:        "books",
		Action:       "created",
		Timestamp:    now,
		ResourceType: "book",
		ResourceID:   "42",
		Sequence:     7,
	})

	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	// Decode each response into a generic map so we can assert on the
	// raw key spellings rather than the typed Go struct (which would
	// hide a JSON-tag regression behind matching field names).
	spansResp := getJSON[map[string]any](t, server.URL+"/api/otel/spans")
	spansData := mustGetSlice(t, spansResp, "data")
	if len(spansData) == 0 {
		t.Fatal("no spans returned")
	}
	span := spansData[0].(map[string]any)
	for _, key := range []string{"traceId", "spanId", "startTime", "endTime", "durationMs", "statusCode", "errorMessage"} {
		if _, ok := span[key]; !ok {
			t.Fatalf("span JSON missing camelCase key %q; got keys %v", key, mapKeys(span))
		}
	}
	for _, snake := range []string{"trace_id", "span_id", "start_time", "end_time", "duration_ms", "status_code", "error_message"} {
		if _, present := span[snake]; present {
			t.Fatalf("span JSON still emits snake_case key %q", snake)
		}
	}

	eventsResp := getJSON[map[string]any](t, server.URL+"/api/otel/events")
	eventsData := mustGetSlice(t, eventsResp, "data")
	if len(eventsData) == 0 {
		t.Fatal("no events returned")
	}
	ev := eventsData[0].(map[string]any)
	for _, key := range []string{"resourceType", "resourceId"} {
		if _, ok := ev[key]; !ok {
			t.Fatalf("event JSON missing camelCase key %q; got keys %v", key, mapKeys(ev))
		}
	}
	for _, snake := range []string{"resource_type", "resource_id"} {
		if _, present := ev[snake]; present {
			t.Fatalf("event JSON still emits snake_case key %q", snake)
		}
	}
}

func mustGetSlice(t *testing.T, m map[string]any, key string) []any {
	t.Helper()
	v, ok := m[key]
	if !ok {
		t.Fatalf("response missing key %q; got keys %v", key, mapKeys(m))
	}
	s, ok := v.([]any)
	if !ok {
		t.Fatalf("response[%q] type = %T, want []any", key, v)
	}
	return s
}

func mapKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestOTELHandlerRejectsInvalidSince asserts a malformed `since` query
// parameter returns 400 instead of being silently treated as zero.
func TestOTELHandlerRejectsInvalidSince(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp, err := http.Get(server.URL + "/api/otel/spans?since=not-a-time") //nolint:gosec
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

// TestOTELHandlerRejectsLimitExceedingCapacity asserts the handler caps
// the requested limit at the ring capacity rather than silently returning
// fewer rows.
func TestOTELHandlerRejectsLimitExceedingCapacity(t *testing.T) {
	t.Parallel()

	ring := ringbuf.New(ringbuf.MinCapacity)
	server, cleanup := newOTELTestServer(t, ring)
	t.Cleanup(cleanup)

	resp, err := http.Get(server.URL + "/api/otel/events?limit=999999") //nolint:gosec
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func newOTELTestServer(t *testing.T, ring *ringbuf.Ring) (*httptest.Server, func()) {
	t.Helper()
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	handler := api.NewOTELHandler(ring)
	e.GET("/api/otel/spans", handler.Spans)
	e.GET("/api/otel/metrics", handler.Metrics)
	e.GET("/api/otel/logs", handler.Logs)
	e.GET("/api/otel/events", handler.Events)
	srv := httptest.NewServer(e)
	return srv, srv.Close
}

// listResponse mirrors api.ListResponse for test parsing without coupling
// to the generic-instantiated type at compile time.
type listResponse[T any] struct {
	Data []T `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

func getJSON[T any](t *testing.T, url string) T {
	t.Helper()
	resp, err := http.Get(url) //nolint:gosec
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status = %d", url, resp.StatusCode)
	}
	var out T
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}
