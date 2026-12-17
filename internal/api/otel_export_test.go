package api_test

import (
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/httpheader"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
)

// expected CSV headers — duplicated here intentionally so a regression to
// the source table fails the contract test by byte mismatch rather than
// quietly co-evolving with the assertion.
var (
	wantHeadersLogs    = "timestamp_rfc3339,severity,body,attributes_json"
	wantHeadersEvents  = "timestamp_rfc3339,topic,action,resource_type,resource_id,sequence"
	wantHeadersSpans   = "trace_id,span_id,name,start_time_rfc3339,end_time_rfc3339,duration_ms,status_code,error_message,attributes_json"
	wantHeadersMetrics = "timestamp_rfc3339,name,value,attributes_json"
)

// newOTELExportTestServer wires every export endpoint against the supplied
// ring. Mirrors the dashboard router registration so the export routes
// follow the same contract surface integration tests use for the list
// endpoints.
func newOTELExportTestServer(t *testing.T, ring *ringbuf.Ring) (*httptest.Server, func()) {
	t.Helper()
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	handler := api.NewOTELHandler(ring)
	e.GET("/api/otel/spans/export", handler.ExportSpans)
	e.GET("/api/otel/metrics/export", handler.ExportMetrics)
	e.GET("/api/otel/logs/export", handler.ExportLogs)
	e.GET("/api/otel/events/export", handler.ExportEvents)
	srv := httptest.NewServer(e)
	return srv, srv.Close
}

func mustGet(t *testing.T, url string) *http.Response {
	t.Helper()
	resp, err := http.Get(url) //nolint:gosec
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	return resp
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(body)
}

// ---------------------------------------------------------------------------
// JSON shape: bare array, no envelope, no Content-Disposition.
// ---------------------------------------------------------------------------

func TestExportLogs_JSONShape(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "hello"})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=json")
	if got := resp.Header.Get("Content-Type"); !httpheader.MediaTypeEqual(got, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	if got := resp.Header.Get("Content-Disposition"); got != "" {
		t.Fatalf("Content-Disposition = %q, want empty (json should render inline)", got)
	}
	body := readBody(t, resp)

	var arr []map[string]any
	if err := json.Unmarshal([]byte(body), &arr); err != nil {
		t.Fatalf("expected bare JSON array; decode failed: %v\nbody=%s", err, body)
	}
	if len(arr) != 1 {
		t.Fatalf("len(arr) = %d, want 1", len(arr))
	}
	// Make absolutely sure the response is NOT an envelope object.
	var maybeEnvelope map[string]any
	if err := json.Unmarshal([]byte(body), &maybeEnvelope); err == nil {
		if _, hasData := maybeEnvelope["data"]; hasData {
			t.Fatalf("export must be bare array, not ListResponse envelope; got %s", body)
		}
	}
}

func TestExportEvents_JSONShape(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	ring.RecordEvent(ringbuf.EventRecord{Topic: "books", Action: "created", Timestamp: time.Now().UTC()})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/events/export")
	if got := resp.Header.Get("Content-Type"); !httpheader.MediaTypeEqual(got, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	if resp.Header.Get("Content-Disposition") != "" {
		t.Fatalf("Content-Disposition should be empty for JSON")
	}
	var arr []map[string]any
	if err := json.Unmarshal([]byte(readBody(t, resp)), &arr); err != nil {
		t.Fatalf("expected bare JSON array: %v", err)
	}
	if len(arr) != 1 {
		t.Fatalf("len(arr) = %d, want 1", len(arr))
	}
}

func TestExportSpans_JSONShape(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	ring.RecordSpan(ringbuf.SpanRecord{TraceID: "t", SpanID: "s", Name: "n", StartTime: now, EndTime: now.Add(time.Millisecond)})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/spans/export")
	if got := resp.Header.Get("Content-Type"); !httpheader.MediaTypeEqual(got, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	if resp.Header.Get("Content-Disposition") != "" {
		t.Fatalf("Content-Disposition should be empty for JSON")
	}
	var arr []map[string]any
	if err := json.Unmarshal([]byte(readBody(t, resp)), &arr); err != nil {
		t.Fatalf("expected bare JSON array: %v", err)
	}
	if len(arr) != 1 {
		t.Fatalf("len(arr) = %d, want 1", len(arr))
	}
}

func TestExportMetrics_JSONShape(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "m", Timestamp: time.Now().UTC(), Value: 1.5})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/metrics/export")
	if got := resp.Header.Get("Content-Type"); !httpheader.MediaTypeEqual(got, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	if resp.Header.Get("Content-Disposition") != "" {
		t.Fatalf("Content-Disposition should be empty for JSON")
	}
	var arr []map[string]any
	if err := json.Unmarshal([]byte(readBody(t, resp)), &arr); err != nil {
		t.Fatalf("expected bare JSON array: %v", err)
	}
	if len(arr) != 1 {
		t.Fatalf("len(arr) = %d, want 1", len(arr))
	}
}

// ---------------------------------------------------------------------------
// CSV header rows are byte-stable (locked contract).
// ---------------------------------------------------------------------------

func TestExportLogs_CSVHeaderStable(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=csv")
	body := readBody(t, resp)
	firstLine := strings.SplitN(body, "\n", 2)[0]
	firstLine = strings.TrimRight(firstLine, "\r")
	if firstLine != wantHeadersLogs {
		t.Fatalf("logs csv header = %q, want %q", firstLine, wantHeadersLogs)
	}
}

func TestExportEvents_CSVHeaderStable(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/events/export?format=csv")
	body := readBody(t, resp)
	firstLine := strings.SplitN(body, "\n", 2)[0]
	firstLine = strings.TrimRight(firstLine, "\r")
	if firstLine != wantHeadersEvents {
		t.Fatalf("events csv header = %q, want %q", firstLine, wantHeadersEvents)
	}
}

func TestExportSpans_CSVHeaderStable(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/spans/export?format=csv")
	body := readBody(t, resp)
	firstLine := strings.SplitN(body, "\n", 2)[0]
	firstLine = strings.TrimRight(firstLine, "\r")
	if firstLine != wantHeadersSpans {
		t.Fatalf("spans csv header = %q, want %q", firstLine, wantHeadersSpans)
	}
}

func TestExportMetrics_CSVHeaderStable(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/metrics/export?format=csv")
	body := readBody(t, resp)
	firstLine := strings.SplitN(body, "\n", 2)[0]
	firstLine = strings.TrimRight(firstLine, "\r")
	if firstLine != wantHeadersMetrics {
		t.Fatalf("metrics csv header = %q, want %q", firstLine, wantHeadersMetrics)
	}
}

// ---------------------------------------------------------------------------
// CSV rows: cell-level round-trip via encoding/csv.
// ---------------------------------------------------------------------------

func TestExportLogs_CSVRowsRoundTrip(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "first"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now.Add(time.Second), Severity: "WARN", Body: "second, with comma"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now.Add(2 * time.Second), Severity: "ERROR", Body: `quotes"in"body`})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=csv")
	rows, err := csv.NewReader(strings.NewReader(readBody(t, resp))).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 4 { // 1 header + 3 data
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	if rows[2][2] != "second, with comma" {
		t.Fatalf("row 2 body = %q, want comma-containing literal", rows[2][2])
	}
	if rows[3][2] != `quotes"in"body` {
		t.Fatalf("row 3 body = %q, want quote-containing literal", rows[3][2])
	}
}

func TestExportEvents_CSVRowsRoundTrip(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		ring.RecordEvent(ringbuf.EventRecord{
			Timestamp:    now.Add(time.Duration(i) * time.Second),
			Topic:        "books",
			Action:       "created",
			ResourceType: "book",
			ResourceID:   "42",
			Sequence:     uint64(i + 1),
		})
	}
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/events/export?format=csv")
	rows, err := csv.NewReader(strings.NewReader(readBody(t, resp))).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 4 { // 1 header + 3 data
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	if rows[1][1] != "books" || rows[1][2] != "created" {
		t.Fatalf("row 1 topic/action = %q/%q", rows[1][1], rows[1][2])
	}
	if rows[3][5] != "3" {
		t.Fatalf("row 3 sequence = %q, want 3", rows[3][5])
	}
}

func TestExportSpans_CSVRowsRoundTrip(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	for i := 0; i < 3; i++ {
		ring.RecordSpan(ringbuf.SpanRecord{
			TraceID:    "trace" + string(rune('0'+i)),
			SpanID:     "span" + string(rune('0'+i)),
			Name:       "op",
			StartTime:  now.Add(time.Duration(i) * time.Second),
			EndTime:    now.Add(time.Duration(i)*time.Second + 5*time.Millisecond),
			StatusCode: "OK",
		})
	}
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/spans/export?format=csv")
	rows, err := csv.NewReader(strings.NewReader(readBody(t, resp))).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	// duration_ms is column 5 (zero-indexed) — span ran for 5ms exactly.
	if rows[1][5] != "5" {
		t.Fatalf("row 1 duration_ms = %q, want 5", rows[1][5])
	}
	if rows[1][6] != "OK" {
		t.Fatalf("row 1 status_code = %q, want OK", rows[1][6])
	}
}

func TestExportMetrics_CSVRowsRoundTrip(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		ring.RecordMetricPoint(ringbuf.MetricPoint{
			Name:      "http.server.requests",
			Timestamp: now.Add(time.Duration(i) * time.Second),
			Value:     float64(i) + 0.5,
		})
	}
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/metrics/export?format=csv")
	rows, err := csv.NewReader(strings.NewReader(readBody(t, resp))).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	if rows[1][1] != "http.server.requests" {
		t.Fatalf("row 1 name = %q", rows[1][1])
	}
	if rows[1][2] != "0.5" {
		t.Fatalf("row 1 value = %q, want 0.5", rows[1][2])
	}
}

// ---------------------------------------------------------------------------
// TXT line formats: regex anchored start/end.
// ---------------------------------------------------------------------------

func TestExportLogs_TXTLineFormat(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "ERROR", Body: "failed to apply"})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=txt")
	body := strings.TrimSpace(readBody(t, resp))
	want := regexp.MustCompile(`^\[2026-04-29T10:30:15Z\] ERROR msg="failed to apply"$`)
	if !want.MatchString(body) {
		t.Fatalf("txt line = %q, want match against %s", body, want)
	}
}

func TestExportEvents_TXTLineFormat(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	ring.RecordEvent(ringbuf.EventRecord{
		Timestamp:    now,
		Topic:        "jobs",
		Action:       "progress",
		ResourceType: "enrichment_job",
		ResourceID:   "42",
		Sequence:     17,
	})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/events/export?format=txt")
	body := strings.TrimSpace(readBody(t, resp))
	want := regexp.MustCompile(`^\[2026-04-29T10:30:15Z\] topic=jobs action=progress resource=enrichment_job/42 seq=17$`)
	if !want.MatchString(body) {
		t.Fatalf("txt line = %q, want match against %s", body, want)
	}
}

func TestExportSpans_TXTLineFormat(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	ring.RecordSpan(ringbuf.SpanRecord{
		TraceID:      "tid",
		SpanID:       "sid",
		Name:         "MergeMetadata",
		StartTime:    now,
		EndTime:      now.Add(7 * time.Millisecond),
		StatusCode:   "ERROR",
		ErrorMessage: "boom",
	})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/spans/export?format=txt")
	body := strings.TrimSpace(readBody(t, resp))
	want := regexp.MustCompile(`^\[2026-04-29T10:30:15Z -> 2026-04-29T10:30:15\.007Z \(7ms\)\] ERROR name="MergeMetadata" trace=tid span=sid error="boom"$`)
	if !want.MatchString(body) {
		t.Fatalf("txt line = %q, want match against %s", body, want)
	}
}

func TestExportMetrics_TXTLineFormat(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	ring.RecordMetricPoint(ringbuf.MetricPoint{
		Name:       "http.server.requests",
		Timestamp:  now,
		Value:      42,
		Attributes: map[string]any{"route": "/api/books", "method": "GET"},
	})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/metrics/export?format=txt")
	body := strings.TrimSpace(readBody(t, resp))
	want := regexp.MustCompile(`^\[2026-04-29T10:30:15Z\] http.server.requests=42 method=GET route=/api/books$`)
	if !want.MatchString(body) {
		t.Fatalf("txt line = %q, want match against %s", body, want)
	}
}

// ---------------------------------------------------------------------------
// Content-Disposition is set for csv + txt (download) but not for json.
// ---------------------------------------------------------------------------

func TestExportLogs_ContentDispositionAttachment(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	for _, format := range []string{"csv", "txt"} {
		resp := mustGet(t, srv.URL+"/api/otel/logs/export?format="+format)
		cd := resp.Header.Get("Content-Disposition")
		if !strings.HasPrefix(cd, "attachment; filename=") {
			t.Fatalf("format=%s Content-Disposition = %q, want attachment; filename=...", format, cd)
		}
		if !strings.Contains(cd, `"logs-`) {
			t.Fatalf("format=%s Content-Disposition = %q, want filename starting with logs-", format, cd)
		}
		_ = readBody(t, resp)
	}
}

func TestExportEvents_ContentDispositionAttachment(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)
	for _, format := range []string{"csv", "txt"} {
		resp := mustGet(t, srv.URL+"/api/otel/events/export?format="+format)
		cd := resp.Header.Get("Content-Disposition")
		if !strings.HasPrefix(cd, "attachment; filename=") || !strings.Contains(cd, `"events-`) {
			t.Fatalf("format=%s Content-Disposition = %q", format, cd)
		}
		_ = readBody(t, resp)
	}
}

func TestExportSpans_ContentDispositionAttachment(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)
	for _, format := range []string{"csv", "txt"} {
		resp := mustGet(t, srv.URL+"/api/otel/spans/export?format="+format)
		cd := resp.Header.Get("Content-Disposition")
		if !strings.HasPrefix(cd, "attachment; filename=") || !strings.Contains(cd, `"spans-`) {
			t.Fatalf("format=%s Content-Disposition = %q", format, cd)
		}
		_ = readBody(t, resp)
	}
}

func TestExportMetrics_ContentDispositionAttachment(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)
	for _, format := range []string{"csv", "txt"} {
		resp := mustGet(t, srv.URL+"/api/otel/metrics/export?format="+format)
		cd := resp.Header.Get("Content-Disposition")
		if !strings.HasPrefix(cd, "attachment; filename=") || !strings.Contains(cd, `"metrics-`) {
			t.Fatalf("format=%s Content-Disposition = %q", format, cd)
		}
		_ = readBody(t, resp)
	}
}

// ---------------------------------------------------------------------------
// Cross-cutting behaviors.
// ---------------------------------------------------------------------------

func TestExport_RespectsSinceFilter(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	cutoff := now.Add(-time.Hour)
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now.Add(-2 * time.Hour), Severity: "INFO", Body: "old"})
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "new"})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=json&since="+cutoff.Format(time.RFC3339))
	var arr []map[string]any
	if err := json.Unmarshal([]byte(readBody(t, resp)), &arr); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(arr) != 1 {
		t.Fatalf("len(arr) = %d, want 1 (only the post-cutoff record)", len(arr))
	}
	if arr[0]["body"] != "new" {
		t.Fatalf("body = %v, want new", arr[0]["body"])
	}
}

func TestExport_IgnoresLimitParam(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Now().UTC()
	for i := 0; i < 50; i++ {
		ring.RecordLog(ringbuf.LogRecord{
			Timestamp: now.Add(time.Duration(i) * time.Millisecond),
			Severity:  "INFO",
			Body:      "line",
		})
	}
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=json&limit=10")
	var arr []map[string]any
	if err := json.Unmarshal([]byte(readBody(t, resp)), &arr); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(arr) != 50 {
		t.Fatalf("len(arr) = %d, want 50 (limit must be ignored on exports)", len(arr))
	}
}

func TestExport_RejectsUnknownFormat(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=parquet")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	var envelope struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("expected ValidationError envelope: %v\nbody=%s", err, body)
	}
	if envelope.Error.Code != http.StatusBadRequest {
		t.Fatalf("envelope.error.code = %d, want 400", envelope.Error.Code)
	}
	// The Message is the literal `<Field>: <Message>` produced by
	// services.ValidationError.Error(); dynamic content (the bad value
	// "parquet") lives in Detail (which is intentionally NOT serialized
	// — see services/validation.go). Asserting the exact literal pins
	// the contract: a refactor that re-templates the message will break
	// this test by design.
	const wantMessage = `format: must be one of json, csv, txt`
	if envelope.Error.Message != wantMessage {
		t.Fatalf("envelope.error.message = %q, want exact literal %q", envelope.Error.Message, wantMessage)
	}
	// The bad value "parquet" belongs in Detail, which is server-side
	// only and must NOT leak through the wire. If it appears anywhere in
	// the response body the validation contract has regressed.
	if strings.Contains(string(body), "parquet") {
		t.Fatalf("response body leaked Detail content (bad value %q): %s", "parquet", body)
	}
}

func TestExportLogs_AttributesSerializedSortedJSON(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	ring.RecordLog(ringbuf.LogRecord{
		Timestamp:  time.Now().UTC(),
		Severity:   "INFO",
		Body:       "x",
		Attributes: map[string]any{"b": 2, "a": 1, "c": "z"},
	})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=csv")
	rows, err := csv.NewReader(strings.NewReader(readBody(t, resp))).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	// Header + 1 row.
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	got := rows[1][3] // attributes_json column
	want := `{"a":"1","b":"2","c":"z"}`
	if got != want {
		t.Fatalf("attributes_json = %q, want %q", got, want)
	}
}

func TestExportLogs_TXTQuotesValuesWithSpaces(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	ring.RecordLog(ringbuf.LogRecord{
		Timestamp:  time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC),
		Severity:   "INFO",
		Body:       "did it",
		Attributes: map[string]any{"desc": "hello world"},
	})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=txt")
	body := strings.TrimSpace(readBody(t, resp))
	if !strings.Contains(body, `desc="hello world"`) {
		t.Fatalf("txt line = %q, want desc=\"hello world\"", body)
	}
}

func TestFormatLogLine_StableUnderEmptyAttributes(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	ring.RecordLog(ringbuf.LogRecord{
		Timestamp: time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC),
		Severity:  "INFO",
		Body:      "body",
	})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=txt")
	body := strings.TrimSpace(readBody(t, resp))
	want := `[2026-04-29T10:30:15Z] INFO msg="body"`
	if body != want {
		t.Fatalf("txt = %q, want %q", body, want)
	}
}

// TestFormatLogLine_StableWhenSeverityEmpty pins the absence of a
// double-space when Severity is "". The previous formatter unconditionally
// emitted ' ' + severity, which produced "[ts]  msg=..." for OTEL bridges
// that omit severity (e.g. raw `slog.Info` calls without a SeverityNumber).
func TestFormatLogLine_StableWhenSeverityEmpty(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	ring.RecordLog(ringbuf.LogRecord{
		Timestamp:  time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC),
		Severity:   "",
		Body:       "body",
		Attributes: map[string]any{"k": "v"},
	})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=txt")
	body := strings.TrimSpace(readBody(t, resp))
	want := `[2026-04-29T10:30:15Z] k=v msg="body"`
	if body != want {
		t.Fatalf("txt = %q, want %q (no double-space when severity empty)", body, want)
	}
	// Defense-in-depth: explicitly assert no double-space anywhere in the
	// rendered line. Future refactors that re-introduce the trailing
	// space-after-severity emit pattern will fail here.
	if strings.Contains(body, "  ") {
		t.Fatalf("txt line contains double-space: %q", body)
	}
}

// TestFormatLogLine_QuotesAttributeKeysContainingSpace pins that a
// key containing a space (or other line-breaking character) is routed
// through the same maybeQuote helper as values, so a malicious or buggy
// emitter cannot inject `key1=v1 key2=v2` style smuggling into a line by
// stuffing the space into the key half of a single attribute pair.
func TestFormatLogLine_QuotesAttributeKeysContainingSpace(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	ring.RecordLog(ringbuf.LogRecord{
		Timestamp:  time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC),
		Severity:   "INFO",
		Body:       "body",
		Attributes: map[string]any{"weird key": "v"},
	})
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=txt")
	body := strings.TrimSpace(readBody(t, resp))
	if !strings.Contains(body, `"weird key"=v`) {
		t.Fatalf("txt = %q, want quoted key %q", body, `"weird key"=v`)
	}
}

// ---------------------------------------------------------------------------
// Filter-coverage tests (Findings #2): level / status / name filters
// must apply across every supported export format.
// ---------------------------------------------------------------------------

// TestExportLogs_RespectsLevelFilter pins that ?level=ERROR returns
// exactly the ERROR records across all three export formats. The mix
// of severity strings — INFO, ERROR, WARN — exercises the case-
// insensitive substring match the dashboard contract requires.
func TestExportLogs_RespectsLevelFilter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	mkRing := func() *ringbuf.Ring {
		ring := ringbuf.New(ringbuf.MinCapacity)
		ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "info-body"})
		ring.RecordLog(ringbuf.LogRecord{Timestamp: now.Add(time.Second), Severity: "ERROR", Body: "error-body"})
		ring.RecordLog(ringbuf.LogRecord{Timestamp: now.Add(2 * time.Second), Severity: "WARN", Body: "warn-body"})
		return ring
	}

	for _, format := range []string{"json", "csv", "txt"} {
		format := format
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			srv, cleanup := newOTELExportTestServer(t, mkRing())
			t.Cleanup(cleanup)

			resp := mustGet(t, srv.URL+"/api/otel/logs/export?format="+format+"&level=ERROR")
			body := readBody(t, resp)

			switch format {
			case "json":
				var arr []map[string]any
				if err := json.Unmarshal([]byte(body), &arr); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if len(arr) != 1 {
					t.Fatalf("len(arr) = %d, want 1 (ERROR-only)", len(arr))
				}
				if arr[0]["severity"] != "ERROR" {
					t.Fatalf("severity = %v, want ERROR", arr[0]["severity"])
				}
			case "csv":
				rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
				if err != nil {
					t.Fatalf("parse csv: %v", err)
				}
				// 1 header + 1 data row.
				if len(rows) != 2 {
					t.Fatalf("rows = %d, want 2 (header + 1 ERROR)", len(rows))
				}
				if rows[1][1] != "ERROR" {
					t.Fatalf("severity cell = %q, want ERROR", rows[1][1])
				}
				if rows[1][2] != "error-body" {
					t.Fatalf("body cell = %q, want error-body", rows[1][2])
				}
			case "txt":
				lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
				if len(lines) != 1 {
					t.Fatalf("lines = %d, want 1: %q", len(lines), body)
				}
				if !strings.Contains(lines[0], "ERROR") || !strings.Contains(lines[0], `msg="error-body"`) {
					t.Fatalf("line = %q, want ERROR + error-body", lines[0])
				}
				if strings.Contains(body, "info-body") || strings.Contains(body, "warn-body") {
					t.Fatalf("body leaked non-ERROR content: %q", body)
				}
			}
		})
	}
}

// TestExportSpans_RespectsStatusFilter pins that ?status=ERROR returns
// exactly the ERROR spans across all three formats. The OK + ERROR +
// UNSET mix exercises case-insensitive equality (EqualFold) used by the
// span filter, which differs from the substring match used for logs.
func TestExportSpans_RespectsStatusFilter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	mkRing := func() *ringbuf.Ring {
		ring := ringbuf.New(ringbuf.MinCapacity)
		ring.RecordSpan(ringbuf.SpanRecord{TraceID: "t1", SpanID: "s1", Name: "ok-op", StartTime: now, EndTime: now.Add(time.Millisecond), StatusCode: "OK"})
		ring.RecordSpan(ringbuf.SpanRecord{TraceID: "t2", SpanID: "s2", Name: "err-op", StartTime: now.Add(time.Second), EndTime: now.Add(time.Second + time.Millisecond), StatusCode: "ERROR", ErrorMessage: "boom"})
		ring.RecordSpan(ringbuf.SpanRecord{TraceID: "t3", SpanID: "s3", Name: "unset-op", StartTime: now.Add(2 * time.Second), EndTime: now.Add(2*time.Second + time.Millisecond), StatusCode: "UNSET"})
		return ring
	}

	for _, format := range []string{"json", "csv", "txt"} {
		format := format
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			srv, cleanup := newOTELExportTestServer(t, mkRing())
			t.Cleanup(cleanup)

			resp := mustGet(t, srv.URL+"/api/otel/spans/export?format="+format+"&status=ERROR")
			body := readBody(t, resp)

			switch format {
			case "json":
				var arr []map[string]any
				if err := json.Unmarshal([]byte(body), &arr); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if len(arr) != 1 {
					t.Fatalf("len(arr) = %d, want 1 (ERROR-only)", len(arr))
				}
				if arr[0]["statusCode"] != "ERROR" {
					t.Fatalf("statusCode = %v, want ERROR", arr[0]["statusCode"])
				}
				if arr[0]["name"] != "err-op" {
					t.Fatalf("name = %v, want err-op", arr[0]["name"])
				}
			case "csv":
				rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
				if err != nil {
					t.Fatalf("parse csv: %v", err)
				}
				if len(rows) != 2 {
					t.Fatalf("rows = %d, want 2 (header + 1 ERROR)", len(rows))
				}
				// status_code is column 6 (zero-indexed).
				if rows[1][6] != "ERROR" {
					t.Fatalf("status_code cell = %q, want ERROR", rows[1][6])
				}
				if rows[1][2] != "err-op" {
					t.Fatalf("name cell = %q, want err-op", rows[1][2])
				}
			case "txt":
				lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
				if len(lines) != 1 {
					t.Fatalf("lines = %d, want 1: %q", len(lines), body)
				}
				if !strings.Contains(lines[0], "ERROR") || !strings.Contains(lines[0], `name="err-op"`) {
					t.Fatalf("line = %q, want ERROR + err-op", lines[0])
				}
				if strings.Contains(body, "ok-op") || strings.Contains(body, "unset-op") {
					t.Fatalf("body leaked non-ERROR span: %q", body)
				}
			}
		})
	}
}

// TestExportMetrics_RespectsNameFilter pins that ?name=foo returns
// exactly the matching metric points across all three formats. The
// metrics filter is exact-match (rec.Name == nameFilter), unlike the
// logs/spans which use substring/EqualFold — this test pins that
// contract too.
func TestExportMetrics_RespectsNameFilter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	mkRing := func() *ringbuf.Ring {
		ring := ringbuf.New(ringbuf.MinCapacity)
		ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "foo", Timestamp: now, Value: 1})
		ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "bar", Timestamp: now.Add(time.Second), Value: 2})
		ring.RecordMetricPoint(ringbuf.MetricPoint{Name: "foo.qualified", Timestamp: now.Add(2 * time.Second), Value: 3})
		return ring
	}

	for _, format := range []string{"json", "csv", "txt"} {
		format := format
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			srv, cleanup := newOTELExportTestServer(t, mkRing())
			t.Cleanup(cleanup)

			resp := mustGet(t, srv.URL+"/api/otel/metrics/export?format="+format+"&name=foo")
			body := readBody(t, resp)

			switch format {
			case "json":
				var arr []map[string]any
				if err := json.Unmarshal([]byte(body), &arr); err != nil {
					t.Fatalf("decode: %v", err)
				}
				if len(arr) != 1 {
					t.Fatalf("len(arr) = %d, want 1 (exact match on foo)", len(arr))
				}
				if arr[0]["name"] != "foo" {
					t.Fatalf("name = %v, want foo", arr[0]["name"])
				}
			case "csv":
				rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
				if err != nil {
					t.Fatalf("parse csv: %v", err)
				}
				if len(rows) != 2 {
					t.Fatalf("rows = %d, want 2 (header + 1 foo)", len(rows))
				}
				if rows[1][1] != "foo" {
					t.Fatalf("name cell = %q, want foo", rows[1][1])
				}
			case "txt":
				lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
				if len(lines) != 1 {
					t.Fatalf("lines = %d, want 1: %q", len(lines), body)
				}
				// Substring "foo=" pins exact-match: foo.qualified would
				// produce "foo.qualified=" so a substring "foo=" is unique
				// to the bare-foo line.
				if !strings.Contains(lines[0], "foo=1") {
					t.Fatalf("line = %q, want foo=1", lines[0])
				}
				if strings.Contains(body, "bar") || strings.Contains(body, "foo.qualified") {
					t.Fatalf("body leaked non-matching metric: %q", body)
				}
			}
		})
	}
}

// TestExport_RejectsOffsetParam pins that every export endpoint rejects
// ?offset= with a structured services.ValidationError, mirroring the
// invariant the sibling list endpoints enforce. The exports return the
// full ring window — there is no offset semantics — so any present
// offset is unambiguously a client misuse and must surface as 400.
func TestExport_RejectsOffsetParam(t *testing.T) {
	t.Parallel()

	cases := []struct {
		kind string
		path string
	}{
		{kind: "logs", path: "/api/otel/logs/export"},
		{kind: "events", path: "/api/otel/events/export"},
		{kind: "spans", path: "/api/otel/spans/export"},
		{kind: "metrics", path: "/api/otel/metrics/export"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			ring := ringbuf.New(ringbuf.MinCapacity)
			srv, cleanup := newOTELExportTestServer(t, ring)
			t.Cleanup(cleanup)

			resp := mustGet(t, srv.URL+tc.path+"?offset=10")
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 for %s", resp.StatusCode, tc.kind)
			}
			body, _ := io.ReadAll(resp.Body)
			var envelope struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(body, &envelope); err != nil {
				t.Fatalf("expected ValidationError envelope: %v\nbody=%s", err, body)
			}
			if envelope.Error.Code != http.StatusBadRequest {
				t.Fatalf("envelope.error.code = %d, want 400", envelope.Error.Code)
			}
			// Message starts with "offset:" — the Field portion of the
			// services.ValidationError.Error() output. Anchoring to the
			// prefix proves the rejection came from the offset guard
			// rather than another validation path.
			if !strings.HasPrefix(envelope.Error.Message, "offset:") {
				t.Fatalf("envelope.error.message = %q, want offset:-prefixed message", envelope.Error.Message)
			}
		})
	}
}

// TestExport_CapacityOverflowKeepsMostRecent pins that pushing more
// records into the ring than its capacity correctly drops the oldest
// entries — and the export then serves only the most-recent capacity-
// many records. Uses the smallest ring (MinCapacity = 100) and pushes
// 101 records so the assertion is unambiguous.
func TestExport_CapacityOverflowKeepsMostRecent(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity) // 100
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)
	const total = ringbuf.MinCapacity + 1
	for i := 0; i < total; i++ {
		ring.RecordLog(ringbuf.LogRecord{
			Timestamp: now.Add(time.Duration(i) * time.Millisecond),
			Severity:  "INFO",
			Body:      strconv.Itoa(i),
		})
	}
	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=json")
	var arr []map[string]any
	if err := json.Unmarshal([]byte(readBody(t, resp)), &arr); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(arr) != ringbuf.MinCapacity {
		t.Fatalf("len(arr) = %d, want %d (ring capacity)", len(arr), ringbuf.MinCapacity)
	}
	// The oldest record (body="0") must have been evicted; the newest
	// (body="100") must be present. This guards against a regression in
	// either the ring's eviction or the export's "serve everything"
	// promise.
	if arr[0]["body"] == "0" {
		t.Fatalf("oldest record was not evicted: %v", arr[0])
	}
	if arr[len(arr)-1]["body"] != strconv.Itoa(total-1) {
		t.Fatalf("newest record body = %v, want %d", arr[len(arr)-1]["body"], total-1)
	}
}

// TestExportLogs_RespectsMultiLevel pins the Wave 2 stream C contract:
// ExportLogs honors a repeatable `level=` set with the same exact-match
// uppercase semantics as the list endpoint, so the downloaded CSV row
// count equals the rendered table by construction. A regression here
// would diverge the dashboard view from the file an operator pastes
// into a debugging session.
func TestExportLogs_RespectsMultiLevel(t *testing.T) {
	t.Parallel()
	ring := ringbuf.New(ringbuf.MinCapacity)
	now := time.Date(2026, 4, 29, 10, 30, 15, 0, time.UTC)

	// 1 INFO + 2 WARN + 3 ERROR + 1 DEBUG = 7 records. ?level=WARN&level=ERROR
	// should return 5.
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "INFO", Body: "info-1"})
	for i := 0; i < 2; i++ {
		ring.RecordLog(ringbuf.LogRecord{
			Timestamp: now.Add(time.Duration(i) * time.Millisecond),
			Severity:  "WARN",
			Body:      "warn",
		})
	}
	for i := 0; i < 3; i++ {
		ring.RecordLog(ringbuf.LogRecord{
			Timestamp: now.Add(time.Duration(i) * time.Millisecond),
			Severity:  "ERROR",
			Body:      "boom",
		})
	}
	ring.RecordLog(ringbuf.LogRecord{Timestamp: now, Severity: "DEBUG", Body: "debug"})

	srv, cleanup := newOTELExportTestServer(t, ring)
	t.Cleanup(cleanup)

	// CSV: row count must equal 1 (header) + 5 (data).
	resp := mustGet(t, srv.URL+"/api/otel/logs/export?format=csv&level=WARN&level=ERROR")
	rows, err := csv.NewReader(strings.NewReader(readBody(t, resp))).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 1+5 {
		t.Fatalf("csv rows = %d, want 6 (1 header + 5 WARN/ERROR)", len(rows))
	}
	// Severity column is index 1 per csvHeadersLogs.
	for _, row := range rows[1:] {
		if row[1] != "WARN" && row[1] != "ERROR" {
			t.Fatalf("csv leaked a non-WARN/ERROR severity: %v", row)
		}
	}

	// JSON: parity check — same set semantics, same row count.
	respJSON := mustGet(t, srv.URL+"/api/otel/logs/export?format=json&level=WARN&level=ERROR")
	var arr []map[string]any
	if err := json.Unmarshal([]byte(readBody(t, respJSON)), &arr); err != nil {
		t.Fatalf("decode json: %v", err)
	}
	if len(arr) != 5 {
		t.Fatalf("json rows = %d, want 5", len(arr))
	}

	// TXT: parity check — the rendered line stream must contain the
	// WARN+ERROR records and exclude the INFO/DEBUG records. Asserting
	// the multi-level filter applies to TXT too closes the format-coverage
	// gap (Findings #1: prior coverage tested CSV+JSON only) — a
	// regression that disables level filtering on the TXT renderer would
	// silently leak INFO/DEBUG into a downloaded debug bundle.
	respTXT := mustGet(t, srv.URL+"/api/otel/logs/export?format=txt&level=WARN&level=ERROR")
	bodyTXT := readBody(t, respTXT)
	lines := strings.Split(strings.TrimRight(bodyTXT, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("txt lines = %d, want 5 (2 WARN + 3 ERROR): %q", len(lines), bodyTXT)
	}
	// Every emitted line must carry one of the requested severities.
	for _, line := range lines {
		if !strings.Contains(line, " WARN ") && !strings.Contains(line, " ERROR ") {
			t.Fatalf("txt line missing WARN/ERROR severity: %q", line)
		}
	}
	// And none of the excluded severities or bodies leak through.
	if strings.Contains(bodyTXT, "info-1") {
		t.Fatalf("txt leaked INFO body: %q", bodyTXT)
	}
	if strings.Contains(bodyTXT, `msg="debug"`) {
		t.Fatalf("txt leaked DEBUG body: %q", bodyTXT)
	}
	if strings.Contains(bodyTXT, " INFO ") || strings.Contains(bodyTXT, " DEBUG ") {
		t.Fatalf("txt leaked INFO/DEBUG severity: %q", bodyTXT)
	}
}
