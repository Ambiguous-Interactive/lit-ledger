package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// exportFormat enumerates accepted ?format= values. The closed set keeps
// the wire contract narrow: a future "parquet" or "yaml" addition is an
// explicit code change rather than an unbounded expansion of the export
// surface.
type exportFormat string

const (
	formatJSON exportFormat = "json"
	formatCSV  exportFormat = "csv"
	formatTXT  exportFormat = "txt"
)

// CSV header rows. Locked in by the export contract tests; reorder /
// rename and the assertions break by design. Fixed-size arrays (rather
// than slices) prevent in-place mutation by tests or other importers
// that might otherwise reach in via index assignment.
var (
	csvHeadersLogs    = [4]string{"timestamp_rfc3339", "severity", "body", "attributes_json"}
	csvHeadersEvents  = [6]string{"timestamp_rfc3339", "topic", "action", "resource_type", "resource_id", "sequence"}
	csvHeadersSpans   = [9]string{"trace_id", "span_id", "name", "start_time_rfc3339", "end_time_rfc3339", "duration_ms", "status_code", "error_message", "attributes_json"}
	csvHeadersMetrics = [4]string{"timestamp_rfc3339", "name", "value", "attributes_json"}
)

// parseExportFormat enforces the closed enum; unknown values surface as a
// structured services.ValidationError so the HTTP layer returns 400 with
// the canonical envelope.
func parseExportFormat(c *echo.Context) (exportFormat, error) {
	raw := strings.TrimSpace(c.QueryParam("format"))
	if raw == "" {
		return formatJSON, nil
	}
	switch strings.ToLower(raw) {
	case string(formatJSON):
		return formatJSON, nil
	case string(formatCSV):
		return formatCSV, nil
	case string(formatTXT):
		return formatTXT, nil
	default:
		return "", &services.ValidationError{
			Field:   "format",
			Message: "must be one of json, csv, txt",
			Detail:  "got " + strconv.Quote(raw),
		}
	}
}

// ExportLogs serves the full ring window of log records as JSON, CSV, or
// plain text suitable for pasting into an LLM debugging session. Filters:
// `since` (RFC3339, inclusive lower bound), `before` (RFC3339, exclusive
// upper bound), and one or more `level` values (exact, case-insensitive,
// repeatable). The `limit` query param is intentionally ignored — exports
// always serve the entire matching ring window so an operator never gets
// a truncated paste.
//
// Multi-severity (Wave 2 stream C): the dashboard's multi-select cluster
// passes one `level=` per checked severity, and the exporter honors the
// same exact-match set semantics as [OTELHandler.Logs] so the downloaded
// file equals the rendered table by construction.
func (h *OTELHandler) ExportLogs(c *echo.Context) error {
	if err := rejectOffsetParam(c); err != nil {
		return handleError(c, err)
	}
	since, err := parseSince(c)
	if err != nil {
		return handleError(c, err)
	}
	before, err := parseBefore(c)
	if err != nil {
		return handleError(c, err)
	}
	format, err := parseExportFormat(c)
	if err != nil {
		return handleError(c, err)
	}
	levelFilter := uppercaseStringSet(c.QueryParams()["level"])

	records := h.ring.Logs(since, 0)
	out := make([]LogDTO, 0, len(records))
	for _, rec := range records {
		if !logMatchesLevel(rec, levelFilter) {
			continue
		}
		if !before.IsZero() && !rec.Timestamp.Before(before) {
			continue
		}
		out = append(out, logRecordToDTO(rec))
	}

	switch format {
	case formatJSON:
		return writeJSONArray(c, out)
	case formatCSV:
		rows := make([][]string, 0, len(out))
		for _, rec := range out {
			rows = append(rows, logRecordToCSVRow(rec))
		}
		return writeCSV(c, exportFilename("logs", "csv"), csvHeadersLogs[:], rows)
	case formatTXT:
		lines := make([]string, 0, len(out))
		for _, rec := range out {
			lines = append(lines, formatLogLine(rec))
		}
		return writeTXT(c, exportFilename("logs", "txt"), lines)
	}
	return nil
}

// ExportEvents serves the full ring window of eventbus events. Filters:
// `since` (RFC3339). `limit` is ignored (see ExportLogs).
func (h *OTELHandler) ExportEvents(c *echo.Context) error {
	if err := rejectOffsetParam(c); err != nil {
		return handleError(c, err)
	}
	since, err := parseSince(c)
	if err != nil {
		return handleError(c, err)
	}
	format, err := parseExportFormat(c)
	if err != nil {
		return handleError(c, err)
	}

	records := h.ring.Events(since, 0)
	out := make([]EventDTO, 0, len(records))
	for _, rec := range records {
		out = append(out, eventRecordToDTO(rec))
	}

	switch format {
	case formatJSON:
		return writeJSONArray(c, out)
	case formatCSV:
		rows := make([][]string, 0, len(out))
		for _, rec := range out {
			rows = append(rows, eventRecordToCSVRow(rec))
		}
		return writeCSV(c, exportFilename("events", "csv"), csvHeadersEvents[:], rows)
	case formatTXT:
		lines := make([]string, 0, len(out))
		for _, rec := range out {
			lines = append(lines, formatEventLine(rec))
		}
		return writeTXT(c, exportFilename("events", "txt"), lines)
	}
	return nil
}

// ExportSpans serves the full ring window of span records. Filters:
// `since` (RFC3339), `status` (OK/ERROR/UNSET, case-insensitive). `limit`
// is ignored (see ExportLogs).
func (h *OTELHandler) ExportSpans(c *echo.Context) error {
	if err := rejectOffsetParam(c); err != nil {
		return handleError(c, err)
	}
	since, err := parseSince(c)
	if err != nil {
		return handleError(c, err)
	}
	format, err := parseExportFormat(c)
	if err != nil {
		return handleError(c, err)
	}
	statusFilter := strings.ToUpper(strings.TrimSpace(c.QueryParam("status")))

	records := h.ring.Spans(since, 0)
	out := make([]SpanDTO, 0, len(records))
	for _, rec := range records {
		if statusFilter != "" && !strings.EqualFold(rec.StatusCode, statusFilter) {
			continue
		}
		out = append(out, spanRecordToDTO(rec))
	}

	switch format {
	case formatJSON:
		return writeJSONArray(c, out)
	case formatCSV:
		rows := make([][]string, 0, len(out))
		for _, rec := range out {
			rows = append(rows, spanRecordToCSVRow(rec))
		}
		return writeCSV(c, exportFilename("spans", "csv"), csvHeadersSpans[:], rows)
	case formatTXT:
		lines := make([]string, 0, len(out))
		for _, rec := range out {
			lines = append(lines, formatSpanLine(rec))
		}
		return writeTXT(c, exportFilename("spans", "txt"), lines)
	}
	return nil
}

// ExportMetrics serves the full ring window of metric data points.
// Filters: `since` (RFC3339), `name` (exact match). `limit` is ignored
// (see ExportLogs).
func (h *OTELHandler) ExportMetrics(c *echo.Context) error {
	if err := rejectOffsetParam(c); err != nil {
		return handleError(c, err)
	}
	since, err := parseSince(c)
	if err != nil {
		return handleError(c, err)
	}
	format, err := parseExportFormat(c)
	if err != nil {
		return handleError(c, err)
	}
	nameFilter := strings.TrimSpace(c.QueryParam("name"))

	records := h.ring.Metrics(since, 0)
	out := make([]MetricPointDTO, 0, len(records))
	for _, rec := range records {
		if nameFilter != "" && rec.Name != nameFilter {
			continue
		}
		out = append(out, metricPointToDTO(rec))
	}

	switch format {
	case formatJSON:
		return writeJSONArray(c, out)
	case formatCSV:
		rows := make([][]string, 0, len(out))
		for _, rec := range out {
			rows = append(rows, metricPointToCSVRow(rec))
		}
		return writeCSV(c, exportFilename("metrics", "csv"), csvHeadersMetrics[:], rows)
	case formatTXT:
		lines := make([]string, 0, len(out))
		for _, rec := range out {
			lines = append(lines, formatMetricLine(rec))
		}
		return writeTXT(c, exportFilename("metrics", "txt"), lines)
	}
	return nil
}

// exportFilename returns "<kind>-<YYYY-MM-DD>.<ext>" using the current
// UTC date so an operator pasting the file into a debugging session sees
// when the snapshot was taken.
func exportFilename(kind, ext string) string {
	return kind + "-" + time.Now().UTC().Format("2006-01-02") + "." + ext
}

// writeJSONArray emits a bare JSON array to the response writer. Exports
// intentionally do NOT use the ListResponse envelope: an LLM consuming a
// CSV/JSON paste does not need pagination metadata, and a flat shape
// keeps the export wire contract orthogonal to the dashboard's
// list-endpoint shape.
//
// We marshal into an in-memory buffer FIRST and only write headers /
// status / body on success. The records slice is already fully
// materialized (no streaming benefit) and a mid-write encoding failure
// would otherwise leave the client with `200 OK` plus a truncated body
// — a silent contract break that surfaces as garbled CSV downstream.
func writeJSONArray(c *echo.Context, records any) error {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(records); err != nil {
		return fmt.Errorf("encoding json export: %w", err)
	}
	c.Response().Header().Set(echo.HeaderContentType, "application/json; charset=utf-8")
	c.Response().WriteHeader(http.StatusOK)
	if _, err := c.Response().Write(buf.Bytes()); err != nil {
		return fmt.Errorf("writing json export: %w", err)
	}
	return nil
}

// writeCSV streams `headers` followed by every row to the response,
// using encoding/csv so commas, quotes, and embedded newlines in cell
// values are properly escaped. Headers are set BEFORE any body bytes —
// once Echo's response writer flushes the first byte the headers are
// frozen.
//
// Mid-stream errors (after the response status was written) are surfaced
// to the operator's terminal via a structured warning so a truncated
// download does not silently disappear into the client's network stack.
func writeCSV(c *echo.Context, filename string, headers []string, rows [][]string) error {
	c.Response().Header().Set(echo.HeaderContentType, "text/csv; charset=utf-8")
	c.Response().Header().Set(echo.HeaderContentDisposition, fmt.Sprintf("attachment; filename=%q", filename))
	c.Response().WriteHeader(http.StatusOK)

	writer := csv.NewWriter(c.Response())
	if err := writer.Write(headers); err != nil {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("csv export %q: header write failed mid-stream: %v", filename, err))
		return fmt.Errorf("writing csv header: %w", err)
	}
	for _, row := range rows {
		if err := writer.Write(row); err != nil {
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("csv export %q: row write failed mid-stream: %v", filename, err))
			return fmt.Errorf("writing csv row: %w", err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("csv export %q: flush failed mid-stream: %v", filename, err))
		return fmt.Errorf("flushing csv: %w", err)
	}
	return nil
}

// writeTXT writes one newline-terminated line per row to the response.
// Mid-stream write errors are logged so an operator notices a truncated
// download instead of debugging from a silent 200.
func writeTXT(c *echo.Context, filename string, lines []string) error {
	c.Response().Header().Set(echo.HeaderContentType, "text/plain; charset=utf-8")
	c.Response().Header().Set(echo.HeaderContentDisposition, fmt.Sprintf("attachment; filename=%q", filename))
	c.Response().WriteHeader(http.StatusOK)

	for _, line := range lines {
		if _, err := c.Response().Write([]byte(line + "\n")); err != nil {
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("txt export %q: line write failed mid-stream: %v", filename, err))
			return fmt.Errorf("writing txt line: %w", err)
		}
	}
	return nil
}

// marshalSortedAttrs returns the attribute map serialized as a JSON
// object with keys in lexical order. Sorted keys keep the CSV cell byte-
// stable across runs so a regression that re-orders the map iteration
// does not silently break diff-based tooling consuming the export.
//
// Marshal errors are converted into a panic: the input type is
// statically `string`, which json.Marshal cannot fail on under any
// non-pathological condition (no NaN, no unsupported types). Reaching
// the panic indicates a programmer bug — for example, a future caller
// changing the value type to a struct that contains an unmarshalable
// channel — and a silent `_ = err` would mask that bug as a malformed
// export cell.
func marshalSortedAttrs(attrs map[string]string) string {
	if len(attrs) == 0 {
		return "{}"
	}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		keyJSON, err := json.Marshal(k)
		if err != nil {
			panic(fmt.Errorf("marshalSortedAttrs: marshal key %q: %w", k, err))
		}
		b.Write(keyJSON)
		b.WriteByte(':')
		valJSON, err := json.Marshal(attrs[k])
		if err != nil {
			panic(fmt.Errorf("marshalSortedAttrs: marshal value for key %q: %w", k, err))
		}
		b.Write(valJSON)
	}
	b.WriteByte('}')
	return b.String()
}

// logRecordToCSVRow maps a LogDTO to the locked CSV column order:
// timestamp_rfc3339, severity, body, attributes_json.
func logRecordToCSVRow(rec LogDTO) []string {
	return []string{
		rec.Timestamp.UTC().Format(time.RFC3339Nano),
		rec.Severity,
		rec.Body,
		marshalSortedAttrs(rec.Attributes),
	}
}

// eventRecordToCSVRow maps an EventDTO to the locked CSV column order:
// timestamp_rfc3339, topic, action, resource_type, resource_id, sequence.
func eventRecordToCSVRow(rec EventDTO) []string {
	return []string{
		rec.Timestamp.UTC().Format(time.RFC3339Nano),
		rec.Topic,
		rec.Action,
		rec.ResourceType,
		rec.ResourceID,
		strconv.FormatUint(rec.Sequence, 10),
	}
}

// spanRecordToCSVRow maps a SpanDTO to the locked CSV column order:
// trace_id, span_id, name, start_time_rfc3339, end_time_rfc3339,
// duration_ms, status_code, error_message, attributes_json.
func spanRecordToCSVRow(rec SpanDTO) []string {
	return []string{
		rec.TraceID,
		rec.SpanID,
		rec.Name,
		rec.StartTime.UTC().Format(time.RFC3339Nano),
		rec.EndTime.UTC().Format(time.RFC3339Nano),
		strconv.FormatFloat(rec.DurationMS, 'f', -1, 64),
		rec.StatusCode,
		rec.ErrorMessage,
		marshalSortedAttrs(rec.Attributes),
	}
}

// metricPointToCSVRow maps a MetricPointDTO to the locked CSV column
// order: timestamp_rfc3339, name, value, attributes_json.
func metricPointToCSVRow(rec MetricPointDTO) []string {
	return []string{
		rec.Timestamp.UTC().Format(time.RFC3339Nano),
		rec.Name,
		strconv.FormatFloat(rec.Value, 'f', -1, 64),
		marshalSortedAttrs(rec.Attributes),
	}
}

// formatLogLine renders a single LogDTO as the operator-pasteable text
// shape: bracketed RFC3339Nano timestamp, severity, sorted key=value
// attribute pairs, then msg="<body>" at the tail. Values that contain
// space, equals, or quote characters are quoted via strconv.Quote so the
// line round-trips unambiguously through copy/paste; empty values are
// skipped to keep the line scannable. When `Severity` is empty the
// severity-and-trailing-space pair is suppressed so the line does not
// emit a stray double space (e.g. "[ts]  msg=...").
func formatLogLine(rec LogDTO) string {
	var b strings.Builder
	b.WriteByte('[')
	b.WriteString(rec.Timestamp.UTC().Format(time.RFC3339Nano))
	b.WriteByte(']')
	if rec.Severity != "" {
		b.WriteByte(' ')
		b.WriteString(rec.Severity)
	}
	for _, kv := range sortedAttrPairs(rec.Attributes) {
		if kv.value == "" {
			continue
		}
		if strings.EqualFold(kv.key, "msg") {
			continue
		}
		b.WriteByte(' ')
		b.WriteString(maybeQuote(kv.key))
		b.WriteByte('=')
		b.WriteString(maybeQuote(kv.value))
	}
	b.WriteString(` msg=`)
	b.WriteString(strconv.Quote(rec.Body))
	return b.String()
}

// formatEventLine renders an EventDTO as the operator-pasteable text
// shape: [ts] topic=... action=... resource=type/id seq=N. Resource is
// omitted when neither field is set; sequence is omitted when zero so
// noisy zeros don't pollute the paste.
func formatEventLine(rec EventDTO) string {
	var b strings.Builder
	b.WriteByte('[')
	b.WriteString(rec.Timestamp.UTC().Format(time.RFC3339Nano))
	b.WriteByte(']')
	b.WriteString(" topic=")
	b.WriteString(maybeQuote(rec.Topic))
	b.WriteString(" action=")
	b.WriteString(maybeQuote(rec.Action))
	if rec.ResourceType != "" || rec.ResourceID != "" {
		b.WriteString(" resource=")
		switch {
		case rec.ResourceType != "" && rec.ResourceID != "":
			b.WriteString(maybeQuote(rec.ResourceType + "/" + rec.ResourceID))
		case rec.ResourceType != "":
			b.WriteString(maybeQuote(rec.ResourceType))
		default:
			b.WriteString(maybeQuote(rec.ResourceID))
		}
	}
	if rec.Sequence != 0 {
		b.WriteString(" seq=")
		b.WriteString(strconv.FormatUint(rec.Sequence, 10))
	}
	return b.String()
}

// formatSpanLine renders a SpanDTO as the operator-pasteable text shape:
// [<start> -> <end> (<duration>ms)] STATUS name="..." trace=... span=...
// error="<msg>" is appended only when status is ERROR and the message is
// non-empty so the line stays compact for the OK case.
func formatSpanLine(rec SpanDTO) string {
	var b strings.Builder
	b.WriteByte('[')
	b.WriteString(rec.StartTime.UTC().Format(time.RFC3339Nano))
	b.WriteString(" -> ")
	b.WriteString(rec.EndTime.UTC().Format(time.RFC3339Nano))
	b.WriteString(" (")
	b.WriteString(strconv.FormatFloat(rec.DurationMS, 'f', -1, 64))
	b.WriteString("ms)] ")
	status := rec.StatusCode
	if status == "" {
		status = "UNSET"
	}
	b.WriteString(strings.ToUpper(status))
	b.WriteString(" name=")
	b.WriteString(strconv.Quote(rec.Name))
	b.WriteString(" trace=")
	b.WriteString(rec.TraceID)
	b.WriteString(" span=")
	b.WriteString(rec.SpanID)
	if strings.EqualFold(rec.StatusCode, "ERROR") && rec.ErrorMessage != "" {
		b.WriteString(" error=")
		b.WriteString(strconv.Quote(rec.ErrorMessage))
	}
	return b.String()
}

// formatMetricLine renders a MetricPointDTO as the operator-pasteable
// text shape: [ts] name=value sorted-attr-pairs. Attribute keys flow
// through the same maybeQuote helper as values so a key containing
// whitespace, `=`, or `"` cannot corrupt the line.
func formatMetricLine(rec MetricPointDTO) string {
	var b strings.Builder
	b.WriteByte('[')
	b.WriteString(rec.Timestamp.UTC().Format(time.RFC3339Nano))
	b.WriteByte(']')
	b.WriteByte(' ')
	b.WriteString(rec.Name)
	b.WriteByte('=')
	b.WriteString(strconv.FormatFloat(rec.Value, 'f', -1, 64))
	for _, kv := range sortedAttrPairs(rec.Attributes) {
		if kv.value == "" {
			continue
		}
		b.WriteByte(' ')
		b.WriteString(maybeQuote(kv.key))
		b.WriteByte('=')
		b.WriteString(maybeQuote(kv.value))
	}
	return b.String()
}

// attrPair is the ordered (key, value) pair used by the txt renderers so
// the line output is deterministic.
type attrPair struct{ key, value string }

func sortedAttrPairs(attrs map[string]string) []attrPair {
	if len(attrs) == 0 {
		return nil
	}
	out := make([]attrPair, 0, len(attrs))
	for k, v := range attrs {
		out = append(out, attrPair{key: k, value: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

// maybeQuote wraps a value in strconv.Quote when it contains a character
// that would otherwise make the line ambiguous to a naive parser
// (spaces, equals, double-quote, hash, backslash). Plain bare tokens
// pass through unmodified for readability.
func maybeQuote(v string) string {
	if v == "" {
		return `""`
	}
	if strings.ContainsAny(v, " \t\"=\\") {
		return strconv.Quote(v)
	}
	return v
}
