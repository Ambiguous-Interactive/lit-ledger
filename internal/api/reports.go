package api

import (
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type createBookReportRequest struct {
	Reason string `json:"reason"`
}

type createMemberReportRequest struct {
	LibraryID int64  `json:"libraryId"`
	UserID    int64  `json:"userId"`
	Reason    string `json:"reason"`
}

type dismissReportRequest struct {
	Note string `json:"note"`
}

// ReportHandler handles member-filed content reports and the
// library-admin review queue behind them.
type ReportHandler struct {
	svc               *services.ReportService
	auditRepo         *db.AuditEventRepository
	trustProxyHeaders bool
	trustedProxyCIDRs []netip.Prefix
}

// NewReportHandler returns a ReportHandler backed by the given service.
func NewReportHandler(svc *services.ReportService) *ReportHandler {
	requireNonNilDependency("NewReportHandler", "ReportService", svc)
	return &ReportHandler{svc: svc}
}

// WithAudit wires audit-event recording for report create/dismiss actions.
func (h *ReportHandler) WithAudit(repo *db.AuditEventRepository, trustProxyHeaders bool, trustedProxyCIDRs []netip.Prefix) *ReportHandler {
	h.auditRepo = repo
	h.trustProxyHeaders = trustProxyHeaders
	h.trustedProxyCIDRs = trustedProxyCIDRs
	return h
}

// CreateBookReport handles POST /api/books/:id/report. Any active member of
// the book's library may file the report; a missing book is a 404.
func (h *ReportHandler) CreateBookReport(c *echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req createBookReportRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	report, err := h.svc.CreateBookReportForPrincipal(c.Request().Context(), principal, bookID, req.Reason)
	if err != nil {
		return handleError(c, err)
	}
	h.recordReportAudit(c, models.AuditEventContentReportCreated, report)
	return c.JSON(http.StatusCreated, ItemResponse[models.ContentReport]{Data: *report})
}

// CreateMemberReport handles POST /api/library-memberships/report. A missing
// library or a target user without an active membership in it is a 404.
func (h *ReportHandler) CreateMemberReport(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req createMemberReportRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	report, err := h.svc.CreateMemberReportForPrincipal(c.Request().Context(), principal, req.LibraryID, req.UserID, req.Reason)
	if err != nil {
		return handleError(c, err)
	}
	h.recordReportAudit(c, models.AuditEventContentReportCreated, report)
	return c.JSON(http.StatusCreated, ItemResponse[models.ContentReport]{Data: *report})
}

// List handles GET /api/reports?libraryId=<n>. Library-admin scoped: the
// handler resolves the caller-named library and enforces the per-library
// admin grant (403 for a non-admin of that library) before reading the queue.
func (h *ReportHandler) List(c *echo.Context) error {
	libraryID, err := parseLibraryIDQueryParam(c)
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireLibraryAdmin(c, libraryID)
	if err != nil {
		return handleError(c, err)
	}

	limit, offset := parsePagination(c)
	reports, total, err := h.svc.ListReportsForLibrary(c.Request().Context(), principal, libraryID, limit, offset)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ListResponse[models.ContentReportView]{
		Data: reports,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// Dismiss handles POST /api/reports/:id/dismiss. A report in a library the
// caller cannot administer is hidden (404, not 403) so report ids cannot be
// probed across the library boundary.
func (h *ReportHandler) Dismiss(c *echo.Context) error {
	reportID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	report, err := h.svc.GetReport(c.Request().Context(), reportID)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeExistingLibraryResource(c, report.LibraryID); err != nil {
		return handleError(c, err)
	}

	var req dismissReportRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	stored, transitioned, err := h.svc.DismissReportForPrincipal(c.Request().Context(), principal, reportID, req.Note)
	if err != nil {
		return handleError(c, err)
	}
	// A racing admin's losing dismissal returns the winner's row: the
	// transitioned flag keeps the audit trail honest (one dismissed event
	// per actual open→dismissed transition).
	if transitioned {
		h.recordReportAudit(c, models.AuditEventContentReportDismissed, stored)
	}
	return c.JSON(http.StatusOK, ItemResponse[models.ContentReport]{Data: *stored})
}

// recordReportAudit writes a best-effort audit row scoped to the report's
// library with the report id as the audit target.
func (h *ReportHandler) recordReportAudit(c *echo.Context, eventType string, report *models.ContentReport) {
	recordAuditEventBestEffort(c, h.auditRepo, models.AuditEvent{
		EventType:  eventType,
		Outcome:    models.AuditOutcomeSuccess,
		LibraryID:  int64Ptr(report.LibraryID),
		TargetType: models.AuditTargetContentReport,
		TargetID:   strconv.FormatInt(report.ID, 10),
	}, h.trustProxyHeaders, h.trustedProxyCIDRs)
}

// parseLibraryIDQueryParam reads the caller-named ?libraryId= target for the
// admin-scoped report queue. A missing value is a validation error, not a
// silent default, so a client can never read another library's queue by
// omitting the scope.
func parseLibraryIDQueryParam(c *echo.Context) (int64, error) {
	raw := strings.TrimSpace(c.QueryParam("libraryId"))
	if raw == "" {
		return 0, &services.ValidationError{Field: "libraryId", Message: "is required"}
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return 0, &services.ValidationError{Field: "libraryId", Message: "must be a positive integer"}
	}
	return value, nil
}
