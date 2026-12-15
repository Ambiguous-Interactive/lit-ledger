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
	"fmt"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// enqueueRequest is the JSON body accepted by POST /api/enrichment/jobs and
// POST /api/enrichment/jobs/preview. The filter shape lives on the model
// type so the wire format mirrors the persisted filter_json verbatim.
//
// ConfidenceFloor / MergeStrategy are optional per-job overrides for
// the bulk apply policy. Omitting either field falls back to the
// process-wide settings (and ultimately the package defaults). Both
// are validated by [EnrichmentJobsHandler.Enqueue] before the job is
// persisted; rejection surfaces a structured services.ValidationError
// (literal Message, dynamic context in Detail).
type enqueueRequest struct {
	Filter models.EnrichmentFilter `json:"filter"`
	// LibraryID names the target library the job is scoped to. Omitting it
	// defaults to the shared DefaultLibraryID (mirroring the repository
	// default). The caller names the target, so a forbidden target is a
	// deliberate 403 — matching SyncHandler.CreateConfig.
	LibraryID       int64    `json:"libraryId,omitempty"`
	ConfidenceFloor *float64 `json:"confidenceFloor,omitempty"`
	MergeStrategy   *string  `json:"mergeStrategy,omitempty"`
}

// enqueueResponse is returned on a successful 202 Accepted Enqueue and on
// the 409 Conflict path so the UI can surface the active job's id either
// way. The resolved (effective) policy is echoed on success so the
// frontend can render the values the worker will use without a
// follow-up GetJob.
type enqueueResponse struct {
	JobID           int64    `json:"jobId"`
	ConfidenceFloor *float64 `json:"confidenceFloor,omitempty"`
	MergeStrategy   *string  `json:"mergeStrategy,omitempty"`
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
func (h *EnrichmentJobsHandler) rejectIfRateLimited(c *echo.Context) bool {
	limiter := h.rateLimit()
	identifier := requestRateLimitIdentifier(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)
	if limiter.allow(identifier) {
		return false
	}
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("rate limited enrichment job request: identifier=%q", identifier))
	if err := c.JSON(http.StatusTooManyRequests, ErrorResponse{
		Error: ErrorDetail{
			Code:    http.StatusTooManyRequests,
			Message: "too many requests",
		},
	}); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON 429 response: %v", err))
	}
	return true
}

// authorizeTargetLibrary resolves the caller-named target library (defaulting
// to DefaultLibraryID when omitted) and authorizes the principal as a
// library_admin of it. The caller names the target, so a forbidden target is a
// deliberate 403 (no pre-existing resource's existence is revealed) — mirroring
// SyncHandler.CreateConfig / SourcesHandlerV2.CreateConfig. Used by both the
// Enqueue and Preview entrypoints, which each resolve a filter against (and, for
// Enqueue, mutate the metadata of) the target library's books.
func (h *EnrichmentJobsHandler) authorizeTargetLibrary(c *echo.Context, requested int64) (int64, error) {
	libraryID := requested
	if libraryID == 0 {
		libraryID = models.DefaultLibraryID
	}
	if libraryID <= 0 {
		return 0, &services.ValidationError{Field: "libraryId", Message: "must be a positive library id"}
	}
	if _, err := requireLibraryAdmin(c, libraryID); err != nil {
		return 0, err
	}
	return libraryID, nil
}

// activeJobIDVisibleTo returns jobID only when the caller may administer the
// library that owns that active job; otherwise it returns 0. This hides the id
// of an active job in a library the caller cannot access on the Enqueue 409
// path — the single-active-job invariant is server-wide, so a library_admin of
// library A enqueuing while library B holds the active slot must get a generic
// conflict, not B's job id. An instance admin (IsLibraryAdminOf always true)
// keeps seeing the id, preserving the "switch to the running job" UI affordance.
func (h *EnrichmentJobsHandler) activeJobIDVisibleTo(c *echo.Context, jobID int64) int64 {
	if jobID <= 0 {
		return 0
	}
	principal, ok := AuthenticatedPrincipal(c)
	if !ok {
		return 0
	}
	job, err := h.svc.GetJob(c.Request().Context(), jobID)
	if err != nil || job == nil {
		return 0
	}
	if !principal.IsLibraryAdminOf(job.LibraryID) {
		return 0
	}
	return jobID
}

// Enqueue handles POST /api/enrichment/jobs.
//
// Returns:
//   - 202 Accepted with the new job id on success.
//   - 409 Conflict with the existing job id when an active job already exists.
//   - 400 Bad Request on filter validation failure.
//   - 429 Too Many Requests when the per-IP cooldown is active.
//
// The 202 response always echoes the RESOLVED bulk-apply policy
// (per-process settings + per-job overrides). Callers that omitted
// confidenceFloor / mergeStrategy still see the effective values the
// worker will use, so the UI doesn't need a follow-up GetJob to render
// "this job will run with floor=X, strategy=Y".
func (h *EnrichmentJobsHandler) Enqueue(c *echo.Context) error {
	var req enqueueRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	if err := validateEnqueuePolicyOverrides(req); err != nil {
		return handleError(c, err)
	}
	// Authorize the caller-named target library BEFORE the rate-limit side
	// effect and the enqueue work, so a caller forbidden for the target neither
	// consumes the shared cooldown nor reaches the service.
	libraryID, err := h.authorizeTargetLibrary(c, req.LibraryID)
	if err != nil {
		return handleError(c, err)
	}
	if h.rejectIfRateLimited(c) {
		return nil
	}
	jobID, resolved, err := h.svc.Enqueue(c.Request().Context(), services.EnqueueRequest{
		Filter:          req.Filter,
		LibraryID:       libraryID,
		ConfidenceFloor: req.ConfidenceFloor,
		MergeStrategy:   req.MergeStrategy,
	})
	if err != nil {
		if errors.Is(err, services.ErrJobInProgress) {
			// Echo the active job id ONLY when the caller may administer its
			// library; otherwise return a generic conflict so a cross-library
			// active job's id is not leaked.
			return c.JSON(http.StatusConflict, ItemResponse[enqueueResponse]{
				Data: enqueueResponse{JobID: h.activeJobIDVisibleTo(c, jobID)},
			})
		}
		return handleError(c, err)
	}
	// Echo the resolved (effective) policy unconditionally so callers
	// who omitted overrides still see the values the worker will use.
	resolvedFloor := resolved.Floor
	resolvedStrategy := resolved.Strategy
	return c.JSON(http.StatusAccepted, ItemResponse[enqueueResponse]{
		Data: enqueueResponse{
			JobID:           jobID,
			ConfidenceFloor: &resolvedFloor,
			MergeStrategy:   &resolvedStrategy,
		},
	})
}

// EnqueuePolicyValidationFloorRange is the literal Message returned
// when the caller's confidenceFloor is outside [0.0, 1.0]. Pinned as a
// constant so tests can assert against the exact wire string and a
// future copy-edit surfaces as a CI-visible drift in both files.
const EnqueuePolicyValidationFloorRange = "must be in [0.0, 1.0]"

// EnqueuePolicyValidationStrategyEnum is the literal Message returned
// when the caller's mergeStrategy is outside the closed enum.
const EnqueuePolicyValidationStrategyEnum = "is not a recognized merge strategy"

// EnqueuePolicyValidationConfidentOverwriteRequiresFloor is the
// literal Message returned when the caller pairs floor=0 with
// confident-overwrite. Floor=0 disables the per-field overwrite gate
// (`fieldConfident` short-circuits when policy.Floor <= 0), so this
// combination silently degrades confident-overwrite to a no-op
// blank-wins. Reject upfront so operators cannot stumble into the
// "I asked for overwrite and nothing happened" trap.
const EnqueuePolicyValidationConfidentOverwriteRequiresFloor = "confident-overwrite requires a positive confidence floor"

// validateEnqueuePolicyOverrides enforces the [0.0, 1.0] range on
// ConfidenceFloor, the closed enum on MergeStrategy, and the cross-
// field "confident-overwrite needs a positive floor" rule. Both
// individual values are optional — nil pointers fall through to the
// per-process settings resolved at job start. Operator-facing
// diagnostics flow into Detail (logged but not serialized); the
// wire-visible Message is the corresponding `EnqueuePolicyValidation*`
// literal per CLAUDE.md rule 15.
func validateEnqueuePolicyOverrides(req enqueueRequest) error {
	if req.ConfidenceFloor != nil {
		v := *req.ConfidenceFloor
		if v < 0.0 || v > 1.0 {
			return &services.ValidationError{
				Field:   "confidenceFloor",
				Message: EnqueuePolicyValidationFloorRange,
				Detail:  fmt.Sprintf("rejected confidenceFloor=%v (must be in [0.0, 1.0])", v),
			}
		}
	}
	if req.MergeStrategy != nil {
		switch *req.MergeStrategy {
		case services.MergeStrategyBlankWins, services.MergeStrategyConfidentOverwrite:
		default:
			return &services.ValidationError{
				Field:   "mergeStrategy",
				Message: EnqueuePolicyValidationStrategyEnum,
				Detail:  fmt.Sprintf("rejected mergeStrategy=%q (allowed: %q, %q)", *req.MergeStrategy, services.MergeStrategyBlankWins, services.MergeStrategyConfidentOverwrite),
			}
		}
	}
	// Cross-field rule: confident-overwrite + floor=0 is a silent no-op
	// (the apply path's fieldConfident gate short-circuits when
	// policy.Floor <= 0). Reject upfront so the operator's intent is
	// not silently degraded to blank-wins.
	if req.MergeStrategy != nil && *req.MergeStrategy == services.MergeStrategyConfidentOverwrite &&
		req.ConfidenceFloor != nil && *req.ConfidenceFloor == 0.0 {
		return &services.ValidationError{
			Field:   "confidenceFloor",
			Message: EnqueuePolicyValidationConfidentOverwriteRequiresFloor,
			Detail:  fmt.Sprintf("rejected confidenceFloor=0 with mergeStrategy=%q (overwrite gate is disabled when floor<=0)", services.MergeStrategyConfidentOverwrite),
		}
	}
	return nil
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
func (h *EnrichmentJobsHandler) Preview(c *echo.Context) error {
	var req enqueueRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	// Preview resolves the filter against the target library's books, so it
	// requires the same per-library authorization as Enqueue (caller-named
	// target → 403 when forbidden).
	libraryID, err := h.authorizeTargetLibrary(c, req.LibraryID)
	if err != nil {
		return handleError(c, err)
	}
	count, err := h.svc.Preview(c.Request().Context(), req.Filter, libraryID)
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
func (h *EnrichmentJobsHandler) GetActive(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	// Instance admins see the server-wide active job; a library_admin sees the
	// active job only when it belongs to a library they administer (the
	// single-active-job invariant is server-wide, so a job active in another
	// library is hidden as "no active job").
	var job *models.EnrichmentJob
	if principal.InstanceAdmin {
		job, err = h.svc.GetActiveJob(c.Request().Context())
	} else {
		job, err = h.svc.GetActiveJobForLibraries(c.Request().Context(), principal.AdminLibraryIDs())
	}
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
func (h *EnrichmentJobsHandler) List(c *echo.Context) error {
	limit, offset := parsePagination(c)
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	// Instance admins see every job; a library_admin sees only jobs in the
	// libraries they administer, filtered at the SQL layer.
	var (
		jobs  []models.EnrichmentJob
		total int
	)
	if principal.InstanceAdmin {
		jobs, total, err = h.svc.ListJobs(c.Request().Context(), limit, offset)
	} else {
		jobs, total, err = h.svc.ListJobsByLibraryIDs(c.Request().Context(), principal.AdminLibraryIDs(), limit, offset)
	}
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
func (h *EnrichmentJobsHandler) GetJob(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	job, err := h.svc.GetJob(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	// Hide a job in a library the caller cannot administer (404, not 403) so a
	// library_admin cannot enumerate job ids across the library boundary —
	// matching the catalog/source-config read convention.
	if err := authorizeExistingLibraryResource(c, job.LibraryID); err != nil {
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
func (h *EnrichmentJobsHandler) CancelJob(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	// Fetch + authorize the job's own library BEFORE the rate-limit side effect
	// and the cancel mutation: a job in a library the caller cannot administer
	// is hidden (404), and a forbidden caller does not consume the shared
	// cooldown.
	job, err := h.svc.GetJob(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeExistingLibraryResource(c, job.LibraryID); err != nil {
		return handleError(c, err)
	}
	if h.rejectIfRateLimited(c) {
		return nil
	}
	if err := h.svc.Cancel(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}
