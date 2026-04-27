// Package api exposes the HTTP surface of lit-ledger.
//
// enrichment_jobs.go wires the persistent bulk metadata enrichment endpoints.
// The single-active-job invariant is enforced at the service layer
// (services.EnrichmentJobService.Enqueue rejects with ErrJobInProgress when
// GetActiveJob returns non-nil); this handler maps that sentinel to HTTP
// 409 Conflict and includes the existing job's id in the response body so
// the UI can switch to "show progress for the running job" without an
// extra round-trip.
//
// The Enqueue and Cancel endpoints share a per-client-IP rate limiter
// (1 hit / 10 s) modeled on resetRateLimiter in config_reset.go. The
// /preview endpoint is INTENTIONALLY excluded — it is read-only, the
// only cost is one filter SQL query against the books table, and
// rate-limiting it would make the filter dialog's live preview count
// (which fires on filter changes) collide with the operator's actual
// Enqueue click and surface as a 429 on the submit button.
//
// IP extraction honors cfg.TrustProxyHeaders / cfg.TrustedProxyCIDRs
// (via the shared requestRateLimitIdentifier helper in admin_guard.go)
// so deployments behind a reverse proxy bucket per real client IP
// rather than the single proxy IP. Without this, two operators using
// the Library page through the same docker-compose proxy would step on
// each other's cooldown.
package api

import (
	"errors"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// enqueueRequest is the JSON body accepted by POST /api/enrichment/jobs and
// POST /api/enrichment/jobs/preview. The filter shape lives on the model
// type so the wire format mirrors the persisted filter_json verbatim.
type enqueueRequest struct {
	Filter models.EnrichmentFilter `json:"filter"`
}

// enqueueResponse is returned on a successful 202 Accepted Enqueue and on
// the 409 Conflict path so the UI can surface the active job's id either
// way.
type enqueueResponse struct {
	JobID int64 `json:"jobId"`
}

// previewResponse is returned by POST /api/enrichment/jobs/preview. The
// shape mirrors api.CountPayload but is named explicitly so the OpenAPI /
// TS shape generator emits a distinct type.
type previewResponse struct {
	Count int `json:"count"`
}

// jobDetailResponse is returned by GET /api/enrichment/jobs/:id. Books is
// the page of per-book outcome rows requested via ?limit/?offset.
type jobDetailResponse struct {
	Job   models.EnrichmentJob                   `json:"job"`
	Books ListResponse[models.EnrichmentJobBook] `json:"books"`
}

// EnrichmentJobsHandler serves the bulk-enrichment HTTP surface.
//
// rateLimiter / rateLimiterOnce back the per-client-IP cooldown enforced
// on Enqueue and Cancel (NOT Preview — see file-level docstring). Lazy
// init keeps the constructor a single-arg function and avoids
// allocating the limiter table for handlers that never see those
// endpoints.
//
// trustProxyHeaders + trustedProxyCIDRs are passed through to
// requestRateLimitIdentifier so deployments behind a reverse proxy
// bucket per real client IP rather than collapsing every browser tab
// onto the proxy's IP.
type EnrichmentJobsHandler struct {
	svc *services.EnrichmentJobService

	trustProxyHeaders bool
	trustedProxyCIDRs []netip.Prefix

	rateLimiterOnce sync.Once
	rateLimiter     *resetRateLimiter
}

// NewEnrichmentJobsHandler returns a handler backed by the given service.
// trustProxyHeaders + trustedProxyCIDRs MUST mirror the values plumbed
// into the rest of the router (see router.go's middleware.RateLimiter
// IdentifierExtractor) so the rate-limit bucketing is consistent across
// every endpoint that consults the proxy chain.
func NewEnrichmentJobsHandler(
	svc *services.EnrichmentJobService,
	trustProxyHeaders bool,
	trustedProxyCIDRs []netip.Prefix,
) *EnrichmentJobsHandler {
	requireNonNilDependency("NewEnrichmentJobsHandler", "EnrichmentJobService", svc)
	return &EnrichmentJobsHandler{
		svc:               svc,
		trustProxyHeaders: trustProxyHeaders,
		trustedProxyCIDRs: trustedProxyCIDRs,
	}
}

// rateLimit returns the lazily-allocated rate limiter. Cooldown matches
// configResetCooldown (10 s) so operators see a uniform "1 / 10 s per IP"
// policy across all maintenance endpoints.
func (h *EnrichmentJobsHandler) rateLimit() *resetRateLimiter {
	h.rateLimiterOnce.Do(func() {
		h.rateLimiter = newResetRateLimiter(10 * time.Second)
	})
	return h.rateLimiter
}

// rejectIfRateLimited writes a 429 response and returns true when the
// caller's IP is currently in cooldown. Mirrors the helper of the same
// name on ConfigHandler — duplicated here (rather than promoted to a
// shared helper) so each handler retains independent ownership of its
// limiter state. The IP identifier honors trusted proxy headers so a
// reverse-proxy deployment buckets per real client IP.
func (h *EnrichmentJobsHandler) rejectIfRateLimited(c echo.Context) bool {
	limiter := h.rateLimit()
	identifier := requestRateLimitIdentifier(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)
	if limiter.allow(identifier) {
		return false
	}
	c.Logger().Warnf("rate limited enrichment job request: identifier=%q", identifier)
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().Errorf("failed to write JSON 429 response: %v", err)
	}
	return true
}

// Enqueue handles POST /api/enrichment/jobs.
//
// Returns:
//   - 202 Accepted with the new job id on success.
//   - 409 Conflict with the existing job id when an active job already exists.
//   - 400 Bad Request on filter validation failure.
//   - 429 Too Many Requests when the per-IP cooldown is active.
func (h *EnrichmentJobsHandler) Enqueue(c echo.Context) error {
	if h.rejectIfRateLimited(c) {
		return nil
	}
	var req enqueueRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	jobID, err := h.svc.Enqueue(c.Request().Context(), req.Filter)
	if err != nil {
		if errors.Is(err, services.ErrJobInProgress) {
			return c.JSON(http.StatusConflict, ItemResponse[enqueueResponse]{
				Data: enqueueResponse{JobID: jobID},
			})
		}
		return handleError(c, err)
	}
	return c.JSON(http.StatusAccepted, ItemResponse[enqueueResponse]{
		Data: enqueueResponse{JobID: jobID},
	})
}

// Preview handles POST /api/enrichment/jobs/preview. Returns the count of
// books matched by the filter without enqueuing.
//
// INTENTIONALLY NOT rate-limited: the endpoint is read-only (a single
// SQL filter against books) and is fired by the filter dialog's live
// "Will enrich N books" preview. Sharing the Enqueue cooldown caused
// the operator's submit click to 429 when the filter changed within
// the cooldown window. The client also debounces filter changes (see
// EnrichmentFilterDialog), so the practical request rate is one
// preview every 400ms even with continuous typing.
func (h *EnrichmentJobsHandler) Preview(c echo.Context) error {
	var req enqueueRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	count, err := h.svc.Preview(c.Request().Context(), req.Filter)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[previewResponse]{
		Data: previewResponse{Count: count},
	})
}

// GetActive handles GET /api/enrichment/jobs/active. Returns the currently
// running or queued job (or null when no active job exists). The endpoint
// hard-codes Meta.Offset=0; callers MUST NOT supply pagination params.
func (h *EnrichmentJobsHandler) GetActive(c echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	job, err := h.svc.GetActiveJob(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if job == nil {
		// A null payload is friendlier for the UI than a 404 — the
		// "no active job" case is the steady state, not an error.
		return c.JSON(http.StatusOK, ItemResponse[*models.EnrichmentJob]{
			Data: nil,
		})
	}
	return c.JSON(http.StatusOK, ItemResponse[models.EnrichmentJob]{Data: *job})
}

// List handles GET /api/enrichment/jobs. Paginated list of recent jobs in
// created_at DESC order.
func (h *EnrichmentJobsHandler) List(c echo.Context) error {
	limit, offset := parsePagination(c)
	jobs, total, err := h.svc.ListJobs(c.Request().Context(), limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ListResponse[models.EnrichmentJob]{
		Data: clampSlice(jobs, limit),
		Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

// GetJob handles GET /api/enrichment/jobs/:id. Returns the job + a page of
// per-book outcome rows. Pagination on books uses the standard ?limit/?offset
// query parameters.
func (h *EnrichmentJobsHandler) GetJob(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	job, err := h.svc.GetJob(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	limit, offset := parsePagination(c)
	books, total, err := h.svc.ListJobBooks(c.Request().Context(), id, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[jobDetailResponse]{
		Data: jobDetailResponse{
			Job: *job,
			Books: ListResponse[models.EnrichmentJobBook]{
				Data: clampSlice(books, limit),
				Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
			},
		},
	})
}

// CancelJob handles POST /api/enrichment/jobs/:id/cancel. Rate-limited
// per client IP (1 / 10 s, shared with Enqueue) so a stuck loop on the
// frontend cannot hammer the cancellation path.
func (h *EnrichmentJobsHandler) CancelJob(c echo.Context) error {
	if h.rejectIfRateLimited(c) {
		return nil
	}
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	if err := h.svc.Cancel(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
