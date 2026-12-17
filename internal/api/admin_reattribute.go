package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// AdminHandler exposes operator endpoints guarded by the unsafe-admin
// middleware. Currently only source reattribution lives here; additional
// maintenance operations can be added alongside.
type AdminHandler struct {
	bookSvc *services.BookService
}

// NewAdminHandler returns an AdminHandler backed by the given book service.
func NewAdminHandler(bookSvc *services.BookService) *AdminHandler {
	requireNonNilDependency("NewAdminHandler", "BookService", bookSvc)
	return &AdminHandler{bookSvc: bookSvc}
}

// reattributeSourceRequest is the JSON payload for
// POST /api/admin/reattribute-source.
//
// fromDate / toDate are ISO-8601 timestamps. They bound the `books.created_at`
// window that will be flipped. The target source is validated against the
// registry by the service layer and must not be 'manual'.
//
// A bare `YYYY-MM-DD` date on `toDate` is interpreted as end-of-day UTC
// (23:59:59.999999999Z) so the entire calendar day is included. A bare
// `YYYY-MM-DD` date on `fromDate` is interpreted as midnight UTC. Use
// RFC3339 for precise instant semantics on either side.
type reattributeSourceRequest struct {
	Source   string `json:"source"`
	FromDate string `json:"fromDate"`
	ToDate   string `json:"toDate"`
}

type reattributeSourceResponse struct {
	Source   string `json:"source"`
	FromDate string `json:"fromDate"`
	ToDate   string `json:"toDate"`
	Updated  int64  `json:"updated"`
}

// ReattributeSource flips `source='manual'` rows whose `created_at` falls in
// the supplied [fromDate, toDate] window to the requested source. Returns the
// number of rows flipped. Intended for re-running LibraryThing backfill with
// a tighter or looser window than migration 016 used.
//
// A bare `YYYY-MM-DD` date on `toDate` is interpreted as end-of-day UTC
// (23:59:59.999999999Z). Use RFC3339 for precise instant semantics.
//
// Unlike migration 016, this endpoint flips every `source='manual'` book
// whose `created_at` lies in the supplied window regardless of whether a
// matching `import_history` row exists. Operators should confirm that the
// window does not overlap periods of genuine manual book creation before
// running.
func (h *AdminHandler) ReattributeSource(c *echo.Context) error {
	var req reattributeSourceRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{Code: http.StatusBadRequest, Message: "invalid request body"},
		})
	}

	from, err := parseReattributeDate(req.FromDate)
	if err != nil {
		// parseReattributeDateWithFlag authors the err text in-line (see
		// the two errors.New calls at the bottom of this file); it is
		// known-safe for client display.
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{Code: http.StatusBadRequest, Message: clientSafeMessage("fromDate: " + err.Error())},
		})
	}
	to, err := parseReattributeDateEnd(req.ToDate)
	if err != nil {
		// Same rationale as fromDate above.
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{Code: http.StatusBadRequest, Message: clientSafeMessage("toDate: " + err.Error())},
		})
	}
	if from.After(to) {
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusBadRequest,
				Message: "fromDate must be <= toDate",
			},
		})
	}

	n, err := h.bookSvc.ReattributeManualSource(c.Request().Context(), req.Source, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		// handleError already maps *services.ValidationError to 400 with the
		// sanitized Error() text and logs any Detail server-side, so there is
		// no need for a duplicate branch here.
		return handleError(c, err)
	}

	// Audit trail: record caller identity, target source, window, and rows
	// flipped before returning 200. This endpoint mutates book rows in bulk,
	// and having a log line per invocation lets operators reconstruct what
	// happened without having to replay DB state. Caller identity is the
	// admin-token prefix when configured, otherwise the remote IP.
	c.Logger().InfoContext(c.Request().Context(), fmt.Sprintf(
		"admin reattribute-source: caller=%q target=%q from=%q to=%q updated=%d",
		adminCallerIdentifier(c),
		req.Source,
		from.UTC().Format(time.RFC3339Nano),
		to.UTC().Format(time.RFC3339Nano),
		n,
	))

	return c.JSON(http.StatusOK, reattributeSourceResponse{
		Source:   req.Source,
		FromDate: from.UTC().Format(time.RFC3339),
		ToDate:   to.UTC().Format(time.RFC3339),
		Updated:  n,
	})
}

// adminCallerIdentifier returns a short, log-safe identifier for the admin
// caller: the first 8 characters of the X-Admin-Token header when present,
// otherwise the remote IP. Never logs the full token.
func adminCallerIdentifier(c *echo.Context) string {
	req := c.Request()
	if req != nil {
		token := strings.TrimSpace(req.Header.Get(adminTokenHeader))
		if token != "" {
			prefix := token
			if len(prefix) > 8 {
				prefix = prefix[:8]
			}
			return "token:" + prefix + "..."
		}
	}
	if ip := requestRemoteIdentifier(req); ip != "" {
		return "ip:" + ip
	}
	return "unknown"
}

// parseReattributeDate accepts RFC3339 (with or without timezone) or a bare
// date ("2025-01-01"); the bare-date form is promoted to midnight UTC. The
// zone-less RFC3339 form ("2026-01-01T15:04:05") is interpreted as UTC —
// time.Parse returns a time.Time with Location == time.UTC when the layout
// has no zone specifier, which is the semantics documented on the endpoint.
//
// Use parseReattributeDateEnd when parsing the `to` side of a range so that
// a bare `YYYY-MM-DD` is promoted to end-of-day UTC instead of midnight.
func parseReattributeDate(raw string) (time.Time, error) {
	t, _, err := parseReattributeDateWithFlag(raw)
	return t, err
}

// parseReattributeDateEnd parses a date intended as the closed upper bound of
// a window. RFC3339 input is returned as-is (zone-less input is interpreted
// as UTC by parseReattributeDateWithFlag). A bare `YYYY-MM-DD` is promoted
// to 23:59:59.999999999 UTC so the entire calendar day is included;
// otherwise operators are surprised when "toDate=2026-01-01" only matches
// the midnight instant.
func parseReattributeDateEnd(raw string) (time.Time, error) {
	t, bareDate, err := parseReattributeDateWithFlag(raw)
	if err != nil {
		return time.Time{}, err
	}
	if bareDate {
		// Promote to 23:59:59.999999999 UTC so the whole day is included.
		t = t.Add(24*time.Hour - time.Nanosecond)
	}
	return t, nil
}

// parseReattributeDateWithFlag is the shared parser backing both
// parseReattributeDate and parseReattributeDateEnd. The boolean return
// indicates whether the input was a bare `YYYY-MM-DD` date (no time
// component). Parsing order:
//
//  1. RFC3339 (with timezone), e.g. "2026-01-01T15:04:05Z" or
//     "2026-01-01T15:04:05-08:00".
//  2. Zone-less RFC3339, e.g. "2026-01-01T15:04:05". Interpreted as UTC
//     per the endpoint contract. time.Parse with a layout that has no
//     zone specifier returns a time.Time whose Location is time.UTC, so
//     no explicit conversion is required.
//  3. Bare date, e.g. "2026-01-01". Interpreted as midnight UTC.
func parseReattributeDateWithFlag(raw string) (time.Time, bool, error) {
	if raw == "" {
		return time.Time{}, false, errors.New("must not be empty")
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, false, nil
	}
	// Zone-less RFC3339 form. time.Parse with a zone-less layout returns
	// a time.Time with Location == time.UTC, which is what the endpoint
	// documents.
	if t, err := time.Parse("2006-01-02T15:04:05", raw); err == nil {
		return t.UTC(), false, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.UTC(), true, nil
	}
	return time.Time{}, false, errors.New("must be RFC3339, RFC3339 without timezone (interpreted as UTC), or YYYY-MM-DD")
}
