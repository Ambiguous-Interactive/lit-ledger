package api

import (
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// AuditHandler handles administrative audit-log reads.
type AuditHandler struct {
	repo *db.AuditEventRepository
}

// NewAuditHandler returns an AuditHandler backed by the given repository.
func NewAuditHandler(repo *db.AuditEventRepository) *AuditHandler {
	requireNonNilDependency("NewAuditHandler", "AuditEventRepository", repo)
	return &AuditHandler{repo: repo}
}

// List returns newest-first audit events for instance admins.
func (h *AuditHandler) List(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if !principal.InstanceAdmin {
		return handleError(c, services.ErrForbidden)
	}

	limit, offset := parsePagination(c)
	filter := db.AuditEventListFilter{
		EventType: strings.TrimSpace(c.QueryParam("eventType")),
		Limit:     limit,
		Offset:    offset,
	}
	if filter.ActorUserID, err = parseOptionalAuditInt64Param(c, "actorUserId"); err != nil {
		return handleError(c, err)
	}
	if filter.TargetUserID, err = parseOptionalAuditInt64Param(c, "targetUserId"); err != nil {
		return handleError(c, err)
	}
	if filter.LibraryID, err = parseOptionalAuditInt64Param(c, "libraryId"); err != nil {
		return handleError(c, err)
	}

	events, total, err := h.repo.List(c.Request().Context(), filter)
	if err != nil {
		return handleError(c, err)
	}
	if events == nil {
		events = []models.AuditEvent{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.AuditEvent]{
		Data: events,
		Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

func parseOptionalAuditInt64Param(c *echo.Context, field string) (int64, error) {
	raw := strings.TrimSpace(c.QueryParam(field))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return 0, &services.ValidationError{
			Field:   apiValidationField(field),
			Message: "must be a positive integer",
		}
	}
	return value, nil
}

func recordAuditEventWithClientIP(
	c *echo.Context,
	repo *db.AuditEventRepository,
	event models.AuditEvent,
	trustProxyHeaders bool,
	trustedProxyCIDRs []netip.Prefix,
) error {
	if repo == nil {
		return nil
	}
	if principal, ok := AuthenticatedPrincipal(c); ok {
		if event.ActorUserID == nil && principal.User.ID > 0 {
			event.ActorUserID = int64Ptr(principal.User.ID)
		}
		if event.ActorSessionID == nil && principal.Session.ID > 0 {
			event.ActorSessionID = int64Ptr(principal.Session.ID)
		}
	}
	if event.IPAddress == "" {
		event.IPAddress = requestAuditIPAddress(c.Request(), trustProxyHeaders, trustedProxyCIDRs)
	}
	if event.UserAgent == "" {
		event.UserAgent = c.Request().UserAgent()
	}
	event.UserAgent = models.NormalizeAuditUserAgent(event.UserAgent)
	if _, err := repo.Record(c.Request().Context(), &event); err != nil {
		return fmt.Errorf("recording audit event %q: %w", event.EventType, err)
	}
	return nil
}

func recordAuditEventBestEffort(
	c *echo.Context,
	repo *db.AuditEventRepository,
	event models.AuditEvent,
	trustProxyHeaders bool,
	trustedProxyCIDRs []netip.Prefix,
) {
	if err := recordAuditEventWithClientIP(c, repo, event, trustProxyHeaders, trustedProxyCIDRs); err != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("recording audit event %q failed: %v", event.EventType, err))
	}
}

func requestAuditIPAddress(r *http.Request, trustProxyHeaders bool, trustedProxyCIDRs []netip.Prefix) string {
	if clientIP, _, ok := requestUnsafeAdminClientIP(r, trustProxyHeaders, trustedProxyCIDRs); ok {
		return clientIP.Unmap().String()
	}
	return requestRemoteIdentifier(r)
}

func int64Ptr(value int64) *int64 {
	return &value
}
