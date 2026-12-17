package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability/ringbuf"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// otelDefaultLimit is the default page size for the read-only ring views
// when the caller omits the limit query parameter. Kept small so the
// observability dashboard's first paint is cheap.
const otelDefaultLimit = 200

// SpanDTO is the wire shape returned by the spans endpoint. It mirrors
// [ringbuf.SpanRecord] so internal storage types do not leak through the
// JSON surface. JSON tags use camelCase to match the project-wide DTO
// convention (see `bookId`, `coverImageUrl`, `isRead`, `createdAt`, ...).
type SpanDTO struct {
	TraceID      string            `json:"traceId"`
	SpanID       string            `json:"spanId"`
	Name         string            `json:"name"`
	StartTime    time.Time         `json:"startTime"`
	EndTime      time.Time         `json:"endTime"`
	DurationMS   float64           `json:"durationMs"`
	StatusCode   string            `json:"statusCode,omitempty"`
	ErrorMessage string            `json:"errorMessage,omitempty"`
	Attributes   map[string]string `json:"attributes,omitempty"`
}

// MetricPointDTO is the wire shape returned by the metrics endpoint. It
// mirrors [ringbuf.MetricPoint].
type MetricPointDTO struct {
	Name       string            `json:"name"`
	Timestamp  time.Time         `json:"timestamp"`
	Value      float64           `json:"value"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// LogDTO is the wire shape returned by the logs endpoint. It mirrors
// [ringbuf.LogRecord].
type LogDTO struct {
	Timestamp  time.Time         `json:"timestamp"`
	Severity   string            `json:"severity"`
	Body       string            `json:"body"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// EventDTO is the wire shape returned by the events endpoint. It mirrors
// [ringbuf.EventRecord] minus the opaque [ringbuf.EventRecord.Payload],
// which is a private snapshot consumed by the SSE fan-out path. JSON
// tags use camelCase to match the project-wide DTO convention.
//
// Attributes carries the activity-correlation key pair
// (`lit_ledger.activity.kind` + `lit_ledger.activity.id`) when the
// originating event was published from an activity-tagged ctx. The
// field is populated from the event payload's `activityKind` /
// `activityId` keys when present, OR from the event's
// ResourceType/ResourceID pair when the resource itself is an activity
// (enrichment_job/calibre_sync/mega_backup/dep). This is what powers
// the `?activityKind=&activityId=` filter so the Activity drill-down
// page can show every event tied to one activity.
type EventDTO struct {
	Timestamp    time.Time         `json:"timestamp"`
	Topic        string            `json:"topic"`
	Action       string            `json:"action"`
	ResourceType string            `json:"resourceType,omitempty"`
	ResourceID   string            `json:"resourceId,omitempty"`
	Sequence     uint64            `json:"sequence,omitempty"`
	Attributes   map[string]string `json:"attributes,omitempty"`
}

// OTELHandler exposes read-only views over the in-process observability
// ring buffer for the in-app dashboard. Every method paginates via the
// `since` and `limit` query parameters and returns [ListResponse] envelopes.
type OTELHandler struct {
	ring *ringbuf.Ring
}

// NewOTELHandler builds an [OTELHandler] backed by ring. Panics if ring is
// nil to surface a wiring bug at boot rather than at first request.
func NewOTELHandler(ring *ringbuf.Ring) *OTELHandler {
	requireNonNilDependency("NewOTELHandler", "ringbuf.Ring", ring)
	return &OTELHandler{ring: ring}
}

// Spans returns recent span records, optionally filtered by `since`
// (RFC3339) and `status` (`OK` / `ERROR` / `UNSET`, case-insensitive).
// `limit` is bounded by the ring capacity. `offset` is not supported
// (the ring is a FIFO; arbitrary offsets cannot be expressed) and is
// rejected via [rejectOffsetParam].
//
// Meta.Total reports the count of records matching `since`+`status`
// across the entire ring window — NOT the truncated `len(out)`. A
// caller asking `?limit=5` against a ring with 200 matching records
// must see `total=200, limit=5` so the dashboard's "showing 5 of 200"
// affordance is truthful. Meta.Offset is hard-coded 0 (the ring is a
// "tail" view: limit-only, no offset; `?offset=` is rejected above).
//
// Drill-down filters (Wave 2 stream B):
//
//   - `route` — exact match against `attributes["http.route"]`. Repeatable
//     (`?route=/api/books&route=/api/authors`); the union of matches is
//     returned.
//   - `provider` — exact match against `attributes["provider"]`.
//     Repeatable. Provider tags are added by
//     [observability.NewProviderClient] on every outbound HTTP call.
//   - `scope` — derived from the provider attribute: `internal` keeps only
//     spans whose provider attribute is empty/missing (i.e. lit-ledger's
//     own work); `external` keeps only provider-tagged spans; `all`
//     (default) is no filter. Saves the client from enumerating every
//     known provider name to express "show me only outbound traffic".
//
// Combining `route` and `provider`/`scope` narrows the result via AND
// semantics — a span must satisfy every filter that was supplied.
//
// Activity drill-down (Wave 3 stream E):
//
//   - `activityKind` + `activityId` together pin the response to spans
//     emitted under one specific in-flight activity (job/sync/backup/dep).
//     Both must be non-empty to take effect; the filter compares against
//     the span's `lit_ledger.activity.{kind,id}` attribute pair stamped
//     by [services.WithActivity]-wrapped contexts.
func (h *OTELHandler) Spans(c *echo.Context) error {
	if err := rejectOffsetParam(c); err != nil {
		return handleError(c, err)
	}
	since, err := parseSince(c)
	if err != nil {
		return handleError(c, err)
	}
	limit, err := parseRingLimit(c, h.ring.SpanCapacity())
	if err != nil {
		return handleError(c, err)
	}
	statusFilter := strings.ToUpper(strings.TrimSpace(c.QueryParam("status")))
	routeFilter := stringSetFromQuery(c.QueryParams()["route"])
	providerFilter := stringSetFromQuery(c.QueryParams()["provider"])
	scope, err := parseScopeFilter(c)
	if err != nil {
		return handleError(c, err)
	}
	activityKind, activityID := parseActivityFilter(c)

	records := h.ring.Spans(since, 0)
	out := make([]SpanDTO, 0, len(records))
	for _, rec := range records {
		if statusFilter != "" && !strings.EqualFold(rec.StatusCode, statusFilter) {
			continue
		}
		if !spanMatchesRoute(rec, routeFilter) {
			continue
		}
		if !spanMatchesProvider(rec, providerFilter, scope) {
			continue
		}
		if !spanMatchesActivity(rec, activityKind, activityID) {
			continue
		}
		out = append(out, spanRecordToDTO(rec))
	}
	matched := len(out)
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return c.JSON(http.StatusOK, ListResponse[SpanDTO]{
		Data: out,
		Meta: ListMetadata{Total: matched, Limit: limit, Offset: 0},
	})
}

// Metrics returns recent metric points, optionally filtered by `since`
// (RFC3339) and `name` (exact match against [ringbuf.MetricPoint.Name]).
// `offset` is rejected via [rejectOffsetParam]. See [OTELHandler.Spans]
// for the Meta.Total semantics: total counts matching records across
// the full ring, the limit truncates the returned slice.
func (h *OTELHandler) Metrics(c *echo.Context) error {
	if err := rejectOffsetParam(c); err != nil {
		return handleError(c, err)
	}
	since, err := parseSince(c)
	if err != nil {
		return handleError(c, err)
	}
	limit, err := parseRingLimit(c, h.ring.MetricCapacity())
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
	matched := len(out)
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return c.JSON(http.StatusOK, ListResponse[MetricPointDTO]{
		Data: out,
		Meta: ListMetadata{Total: matched, Limit: limit, Offset: 0},
	})
}

// Logs returns recent log records, optionally filtered by `since`
// (RFC3339) and one or more `level` values (exact, case-insensitive
// match against [ringbuf.LogRecord.Severity]; repeatable). `offset` is
// rejected via [rejectOffsetParam]. See [OTELHandler.Spans] for the
// Meta.Total semantics: total counts matching records across the full
// ring, the limit truncates the returned slice.
//
// Multi-severity + cursor pagination (Wave 2 stream C):
//
//   - `level` is repeatable (`?level=WARN&level=ERROR`) and the comparison
//     is exact after uppercasing. Single `?level=ERROR` still works. The
//     legacy substring semantics (`?level=err` matched both ERROR and
//     WARNING) are intentionally retired so the dashboard's multi-select
//     cluster aggregates without overlap.
//   - `before=<rfc3339>` is an exclusive upper bound on the record
//     timestamp; together with `since` (inclusive lower bound) it forms a
//     cursor pair the dashboard's "Load older" affordance walks
//     backwards through.
//   - `activityKind` + `activityId` together pin the response to logs
//     emitted under one specific in-flight activity. Both must be
//     non-empty to take effect; matched against the log's
//     `lit_ledger.activity.{kind,id}` attribute pair (Wave 3 stream E).
func (h *OTELHandler) Logs(c *echo.Context) error {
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
	limit, err := parseRingLimit(c, h.ring.LogCapacity())
	if err != nil {
		return handleError(c, err)
	}
	levelFilter := uppercaseStringSet(c.QueryParams()["level"])
	activityKind, activityID := parseActivityFilter(c)

	records := h.ring.Logs(since, 0)
	out := make([]LogDTO, 0, len(records))
	for _, rec := range records {
		if !logMatchesLevel(rec, levelFilter) {
			continue
		}
		if !before.IsZero() && !rec.Timestamp.Before(before) {
			continue
		}
		if !logMatchesActivity(rec, activityKind, activityID) {
			continue
		}
		out = append(out, logRecordToDTO(rec))
	}
	matched := len(out)
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return c.JSON(http.StatusOK, ListResponse[LogDTO]{
		Data: out,
		Meta: ListMetadata{Total: matched, Limit: limit, Offset: 0},
	})
}

// Events returns recent eventbus events recorded in the ring, optionally
// filtered by `since` (RFC3339). `offset` is rejected via
// [rejectOffsetParam]. See [OTELHandler.Spans] for the Meta.Total
// semantics: total counts matching records across the full ring, the
// limit truncates the returned slice.
//
// Activity drill-down (Wave 3 stream E):
//
//   - `activityKind` + `activityId` together pin the response to events
//     whose ResourceType+ResourceID identifies a specific in-flight
//     activity. The filter is satisfied by activity-shaped resources
//     (`enrichment_job`, `calibre_sync`, `mega_backup`, `dep`,
//     `schedule`); generic resource events are dropped when the filter
//     is set.
func (h *OTELHandler) Events(c *echo.Context) error {
	if err := rejectOffsetParam(c); err != nil {
		return handleError(c, err)
	}
	since, err := parseSince(c)
	if err != nil {
		return handleError(c, err)
	}
	limit, err := parseRingLimit(c, h.ring.EventCapacity())
	if err != nil {
		return handleError(c, err)
	}
	activityKind, activityID := parseActivityFilter(c)

	// Pull the unbounded matching set first, project + filter, then
	// truncate to limit so Meta.Total reflects the post-filter
	// population. Passing 0 for Events' `limit` argument disables
	// ring-side truncation.
	records := h.ring.Events(since, 0)
	dtos := make([]EventDTO, 0, len(records))
	for _, rec := range records {
		dto := eventRecordToDTO(rec)
		if !eventDTOMatchesActivity(dto, activityKind, activityID) {
			continue
		}
		dtos = append(dtos, dto)
	}
	matched := len(dtos)
	if limit > 0 && len(dtos) > limit {
		dtos = dtos[len(dtos)-limit:]
	}
	return c.JSON(http.StatusOK, ListResponse[EventDTO]{
		Data: dtos,
		Meta: ListMetadata{Total: matched, Limit: limit, Offset: 0},
	})
}

// stringSetFromQuery normalizes a repeatable query-parameter slice into a
// trimmed-string set. Empty entries are dropped. Returns nil for an empty
// input so callers can use a nil check as the "no filter" sentinel.
func stringSetFromQuery(values []string) map[string]bool {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]bool, len(values))
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		out[v] = true
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// uppercaseStringSet is stringSetFromQuery with an additional ToUpper
// step applied to each member. Used by the logs handler so the
// multi-severity filter compares exact-match against the canonical
// uppercase severity form (`WARN`, `ERROR`, ...). Caller-side input may
// arrive as `warn`, `WARN`, or `Warn`; we normalize once at the boundary
// rather than at every comparison.
func uppercaseStringSet(values []string) map[string]bool {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]bool, len(values))
	for _, raw := range values {
		v := strings.ToUpper(strings.TrimSpace(raw))
		if v == "" {
			continue
		}
		out[v] = true
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// scopeFilter enumerates the derived knob exposed by the spans handler.
// scopeAll (default) is no filter; scopeInternal keeps only spans whose
// `provider` attribute is empty/missing; scopeExternal keeps only spans
// whose `provider` attribute is non-empty.
type scopeFilter int

const (
	scopeAll scopeFilter = iota
	scopeInternal
	scopeExternal
)

// parseScopeFilter validates the optional `scope` query parameter. An
// empty value defaults to scopeAll. Unknown values surface as a structured
// validation error so the operator sees a 400 rather than a silently
// no-op filter.
func parseScopeFilter(c *echo.Context) (scopeFilter, error) {
	raw := strings.ToLower(strings.TrimSpace(c.QueryParam("scope")))
	switch raw {
	case "", "all":
		return scopeAll, nil
	case "internal":
		return scopeInternal, nil
	case "external":
		return scopeExternal, nil
	default:
		return scopeAll, &services.ValidationError{
			Field:   "scope",
			Message: "must be one of internal, external, all",
			Detail:  "got " + strconv.Quote(raw),
		}
	}
}

// spanMatchesRoute reports whether a span passes the route filter. A nil
// filter is "no filter" (always matches). Otherwise the span must carry an
// `http.route` attribute whose stringified value is in the set.
func spanMatchesRoute(rec ringbuf.SpanRecord, routes map[string]bool) bool {
	if routes == nil {
		return true
	}
	route := stringifyAttributeValue(rec.Attributes["http.route"])
	if route == "" {
		return false
	}
	return routes[route]
}

// spanMatchesProvider applies both the explicit `provider` set filter
// (when supplied) and the derived `scope` knob. The two compose: a
// caller may ask `?provider=tastedive&scope=external` and the AND
// semantics holds (the span must be provider-tagged AND tagged
// `tastedive`). When the explicit set is non-nil, scope=internal is
// vacuously unsatisfiable and we return false up front rather than walk
// the attribute lookup.
func spanMatchesProvider(rec ringbuf.SpanRecord, providers map[string]bool, scope scopeFilter) bool {
	provider := stringifyAttributeValue(rec.Attributes["provider"])
	switch scope {
	case scopeInternal:
		if provider != "" {
			return false
		}
	case scopeExternal:
		if provider == "" {
			return false
		}
	}
	if providers == nil {
		return true
	}
	if provider == "" {
		return false
	}
	return providers[provider]
}

// logMatchesLevel reports whether a log record passes the (multi-)level
// filter. A nil set is "no filter" (always matches). Comparison is exact
// after the severity is uppercased, mirroring the boundary normalization
// in [uppercaseStringSet].
func logMatchesLevel(rec ringbuf.LogRecord, levels map[string]bool) bool {
	if levels == nil {
		return true
	}
	return levels[strings.ToUpper(rec.Severity)]
}

// parseBefore parses the optional `before` query parameter as RFC3339.
// Empty returns the zero time (no upper bound). Malformed values raise a
// structured validation error so the dashboard's "Load older" affordance
// surfaces a 400 instead of silently ignoring its cursor.
func parseBefore(c *echo.Context) (time.Time, error) {
	raw := strings.TrimSpace(c.QueryParam("before"))
	if raw == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, &services.ValidationError{
			Field:   "before",
			Message: "must be an RFC3339 timestamp",
			Detail:  "got " + strconv.Quote(raw) + ": " + err.Error(),
		}
	}
	return parsed, nil
}

// parseSince parses the optional `since` query parameter as RFC3339. An
// empty value returns the zero time so the ring lookup does not filter.
// Malformed values are surfaced as a structured [services.ValidationError]
// so the operator sees a 400 with the offending value rather than a silent
// "no results".
func parseSince(c *echo.Context) (time.Time, error) {
	raw := strings.TrimSpace(c.QueryParam("since"))
	if raw == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, &services.ValidationError{
			Field:   "since",
			Message: "must be an RFC3339 timestamp",
			Detail:  "got " + strconv.Quote(raw) + ": " + err.Error(),
		}
	}
	return parsed, nil
}

// parseRingLimit parses the `limit` query parameter, applying the
// observability default and rejecting values exceeding the ring's
// per-kind capacity. Negative or non-integer values produce a
// [services.ValidationError].
func parseRingLimit(c *echo.Context, capacity int) (int, error) {
	raw := strings.TrimSpace(c.QueryParam("limit"))
	if raw == "" {
		if otelDefaultLimit > capacity {
			return capacity, nil
		}
		return otelDefaultLimit, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return 0, &services.ValidationError{
			Field:   "limit",
			Message: "must be a positive integer",
			Detail:  "got " + strconv.Quote(raw) + ": " + err.Error(),
		}
	}
	if parsed <= 0 {
		return 0, &services.ValidationError{
			Field:   "limit",
			Message: "must be a positive integer",
			Detail:  "got " + strconv.Itoa(parsed),
		}
	}
	if parsed > capacity {
		return 0, &services.ValidationError{
			Field:   "limit",
			Message: "exceeds ring capacity",
			Detail:  "limit " + strconv.Itoa(parsed) + " > capacity " + strconv.Itoa(capacity),
		}
	}
	return parsed, nil
}

func spanRecordToDTO(rec ringbuf.SpanRecord) SpanDTO {
	dto := SpanDTO{
		TraceID:      rec.TraceID,
		SpanID:       rec.SpanID,
		Name:         rec.Name,
		StartTime:    rec.StartTime,
		EndTime:      rec.EndTime,
		StatusCode:   rec.StatusCode,
		ErrorMessage: rec.ErrorMessage,
		Attributes:   stringifyAttributes(rec.Attributes),
	}
	if !rec.EndTime.IsZero() && !rec.StartTime.IsZero() {
		dto.DurationMS = float64(rec.EndTime.Sub(rec.StartTime).Microseconds()) / 1000.0
	}
	return dto
}

func metricPointToDTO(rec ringbuf.MetricPoint) MetricPointDTO {
	return MetricPointDTO{
		Name:       rec.Name,
		Timestamp:  rec.Timestamp,
		Value:      rec.Value,
		Attributes: stringifyAttributes(rec.Attributes),
	}
}

func logRecordToDTO(rec ringbuf.LogRecord) LogDTO {
	return LogDTO{
		Timestamp:  rec.Timestamp,
		Severity:   rec.Severity,
		Body:       rec.Body,
		Attributes: stringifyAttributes(rec.Attributes),
	}
}

func eventRecordToDTO(rec ringbuf.EventRecord) EventDTO {
	return EventDTO{
		Timestamp:    rec.Timestamp,
		Topic:        rec.Topic,
		Action:       rec.Action,
		ResourceType: rec.ResourceType,
		ResourceID:   rec.ResourceID,
		Sequence:     rec.Sequence,
		Attributes:   eventActivityAttributes(rec),
	}
}

// eventActivityAttributes derives the activity-correlation attribute
// pair for an event record. The ringbuf.EventRecord wire shape does NOT
// carry an Attributes map of its own — events flow through the
// eventbus, which encodes activity context implicitly via the
// (ResourceType, ResourceID) pair when the resource itself is an
// activity (`enrichment_job` / `calibre_sync` / `mega_backup` / `dep`
// / `schedule`). We surface that pair as Attributes so the
// `?activityKind=&activityId=` filter and the Activity drill-down's
// Events tab can join on the same key shape used for logs/spans
// (`lit_ledger.activity.{kind,id}`).
//
// Returns nil (omitted on the wire) when the resource is not an
// activity-shaped resource — generic resource events still render but
// don't pollute the drill-down filter.
func eventActivityAttributes(rec ringbuf.EventRecord) map[string]string {
	if rec.ResourceType == "" || rec.ResourceID == "" {
		return nil
	}
	switch rec.ResourceType {
	case "enrichment_job", "calibre_sync", "mega_backup", "dep", "schedule":
		return map[string]string{
			observability.ActivityAttrKind: rec.ResourceType,
			observability.ActivityAttrID:   rec.ResourceID,
		}
	}
	return nil
}

// parseActivityFilter reads the optional `activityKind` + `activityId`
// query parameters used by the Activity drill-down page to narrow
// logs/spans/events to one in-flight job. Both must be set for the
// filter to fire — a half-set filter (`?activityKind=enrichment_job`
// with no id) returns ("", "") so the call site treats it as
// "no filter" rather than the silently-unsatisfiable
// kind-but-no-id state.
func parseActivityFilter(c *echo.Context) (kind, id string) {
	kind = strings.TrimSpace(c.QueryParam("activityKind"))
	id = strings.TrimSpace(c.QueryParam("activityId"))
	if kind == "" || id == "" {
		return "", ""
	}
	return kind, id
}

// spanMatchesActivity reports whether a span passes the activity
// filter. Empty filterKind/filterID means "no filter" and always
// matches. Otherwise the span's
// `lit_ledger.activity.{kind,id}` attribute pair must match exactly.
func spanMatchesActivity(rec ringbuf.SpanRecord, filterKind, filterID string) bool {
	if filterKind == "" || filterID == "" {
		return true
	}
	kind := stringifyAttributeValue(rec.Attributes[observability.ActivityAttrKind])
	id := stringifyAttributeValue(rec.Attributes[observability.ActivityAttrID])
	return kind == filterKind && id == filterID
}

// logMatchesActivity reports whether a log record passes the activity
// filter. Empty filterKind/filterID means "no filter" and always
// matches. Otherwise the log's `lit_ledger.activity.{kind,id}`
// attribute pair must match exactly.
func logMatchesActivity(rec ringbuf.LogRecord, filterKind, filterID string) bool {
	if filterKind == "" || filterID == "" {
		return true
	}
	kind := stringifyAttributeValue(rec.Attributes[observability.ActivityAttrKind])
	id := stringifyAttributeValue(rec.Attributes[observability.ActivityAttrID])
	return kind == filterKind && id == filterID
}

// eventDTOMatchesActivity reports whether an event DTO passes the
// activity filter. Empty filterKind/filterID means "no filter" and
// always matches. Otherwise the DTO's Attributes map (populated by
// [eventActivityAttributes]) must match.
func eventDTOMatchesActivity(dto EventDTO, filterKind, filterID string) bool {
	if filterKind == "" || filterID == "" {
		return true
	}
	if dto.Attributes == nil {
		return false
	}
	return dto.Attributes[observability.ActivityAttrKind] == filterKind &&
		dto.Attributes[observability.ActivityAttrID] == filterID
}

// stringifyAttributes coerces ring-buffer attribute maps (whose values are
// typed as `any` to mirror OTEL's polymorphic attribute set) into a
// JSON-stable string-only map. The dashboard renders these verbatim, and
// stringification keeps the wire format compatible with naive viewers.
func stringifyAttributes(attrs map[string]any) map[string]string {
	if len(attrs) == 0 {
		return nil
	}
	out := make(map[string]string, len(attrs))
	for k, v := range attrs {
		out[k] = stringifyAttributeValue(v)
	}
	return out
}

func stringifyAttributeValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int32:
		return strconv.FormatInt(int64(t), 10)
	case int64:
		return strconv.FormatInt(t, 10)
	case uint64:
		return strconv.FormatUint(t, 10)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case []byte:
		return string(t)
	default:
		// Fallback for slice/map/struct attribute values: fmt.Sprintf("%v")
		// is JSON-stable enough for the dashboard's read-only audit table.
		return fmt.Sprintf("%v", t)
	}
}
