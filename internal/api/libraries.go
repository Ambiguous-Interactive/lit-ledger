package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

type upsertLibraryMembershipRequest struct {
	LibraryID int64  `json:"libraryId"`
	UserID    int64  `json:"userId"`
	Role      string `json:"role"`
}

// LibraryHandler exposes shared-library discovery and membership management.
type LibraryHandler struct {
	libraryRepo    *db.LibraryRepository
	membershipRepo *db.LibraryMembershipRepository
	userRepo       *db.UserRepository
	trustProxy     bool
	trustedProxies []netip.Prefix
}

// NewLibraryHandler returns a LibraryHandler backed by the given repositories.
func NewLibraryHandler(libraryRepo *db.LibraryRepository, membershipRepo *db.LibraryMembershipRepository, userRepo *db.UserRepository) *LibraryHandler {
	requireNonNilDependency("NewLibraryHandler", "LibraryRepository", libraryRepo)
	requireNonNilDependency("NewLibraryHandler", "LibraryMembershipRepository", membershipRepo)
	requireNonNilDependency("NewLibraryHandler", "UserRepository", userRepo)
	return &LibraryHandler{libraryRepo: libraryRepo, membershipRepo: membershipRepo, userRepo: userRepo}
}

// WithAudit wires request attribution for direct membership audit rows.
func (h *LibraryHandler) WithAudit(trustProxyHeaders bool, trustedProxyCIDRs []netip.Prefix) *LibraryHandler {
	h.trustProxy = trustProxyHeaders
	h.trustedProxies = trustedProxyCIDRs
	return h
}

// List returns libraries visible to the current principal.
func (h *LibraryHandler) List(c echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	limit, offset := parsePagination(c)
	var (
		libraries []models.Library
		total     int
	)
	if principal.InstanceAdmin {
		libraries, total, err = h.libraryRepo.List(c.Request().Context(), limit, offset)
	} else {
		libraries, total, err = h.libraryRepo.ListVisibleToUser(c.Request().Context(), principal.User.ID, limit, offset)
	}
	if err != nil {
		return handleError(c, err)
	}
	if libraries == nil {
		libraries = []models.Library{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Library]{
		Data: libraries,
		Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

// ListMemberships returns memberships for one administered library.
func (h *LibraryHandler) ListMemberships(c echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	libraryID, err := parsePositiveInt64QueryParam(c, "libraryId")
	if err != nil {
		return handleError(c, err)
	}
	if _, err := requireLibraryAdmin(c, libraryID); err != nil {
		return handleError(c, err)
	}
	if _, err := h.libraryRepo.GetByID(c.Request().Context(), libraryID); err != nil {
		return handleError(c, err)
	}
	memberships, err := h.membershipRepo.ListByLibraryWithUsers(c.Request().Context(), libraryID)
	if err != nil {
		return handleError(c, err)
	}
	if memberships == nil {
		memberships = []models.LibraryMembershipWithUser{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.LibraryMembershipWithUser]{
		Data: memberships,
		Meta: unpagedListMetadata(len(memberships)),
	})
}

// UpsertMembership grants, changes, or revokes one user's library membership.
func (h *LibraryHandler) UpsertMembership(c echo.Context) error {
	var req upsertLibraryMembershipRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	req.Role = strings.TrimSpace(req.Role)
	if err := validateUpsertLibraryMembershipRequest(req); err != nil {
		return handleError(c, err)
	}
	principal, err := requireLibraryAdmin(c, req.LibraryID)
	if err != nil {
		return handleError(c, err)
	}
	if _, err := h.libraryRepo.GetByID(c.Request().Context(), req.LibraryID); err != nil {
		return handleError(c, err)
	}
	existingMembership, err := h.membershipRepo.Get(c.Request().Context(), req.LibraryID, req.UserID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return handleError(c, err)
	}
	if req.Role == models.InvitationRoleRevoked {
		if err != nil {
			return handleError(c, err)
		}
	} else if !activeLibraryMembershipRoleMatches(existingMembership, req.Role) {
		targetUser, err := h.userRepo.GetByID(c.Request().Context(), req.UserID)
		if err != nil {
			return handleError(c, err)
		}
		if targetUser.Status != models.UserStatusActive {
			return handleError(c, &services.ValidationError{Field: "userId", Message: "must reference an active user"})
		}
	}

	membership := &models.LibraryMembership{
		LibraryID:       req.LibraryID,
		UserID:          req.UserID,
		Role:            req.Role,
		GrantedByUserID: &principal.User.ID,
	}
	eventType := models.AuditEventMembershipGranted
	if req.Role == models.InvitationRoleRevoked {
		eventType = models.AuditEventMembershipRevoked
	}
	if err := h.membershipRepo.UpsertWithAudit(c.Request().Context(), membership, models.AuditEvent{
		EventType:      eventType,
		Outcome:        models.AuditOutcomeSuccess,
		ActorUserID:    &principal.User.ID,
		ActorSessionID: &principal.Session.ID,
		TargetUserID:   &req.UserID,
		LibraryID:      &req.LibraryID,
		TargetType:     models.AuditTargetLibraryMembership,
		TargetID:       libraryMembershipAuditTargetID(req.LibraryID, req.UserID),
		IPAddress:      requestAuditIPAddress(c.Request(), h.trustProxy, h.trustedProxies),
		UserAgent:      c.Request().UserAgent(),
		Metadata: map[string]string{
			"role": req.Role,
		},
	}); err != nil {
		return handleError(c, err)
	}
	updated, err := h.membershipRepo.GetWithUser(c.Request().Context(), req.LibraryID, req.UserID)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[models.LibraryMembershipWithUser]{Data: *updated})
}

func validateUpsertLibraryMembershipRequest(req upsertLibraryMembershipRequest) error {
	if req.LibraryID <= 0 {
		return &services.ValidationError{Field: "libraryId", Message: "must be a positive integer"}
	}
	if req.UserID <= 0 {
		return &services.ValidationError{Field: "userId", Message: "must be a positive integer"}
	}
	if !models.IsLibraryMembershipRole(req.Role) {
		return &services.ValidationError{Field: "role", Message: "must be a valid library membership role"}
	}
	return nil
}

func activeLibraryMembershipRoleMatches(membership *models.LibraryMembership, role string) bool {
	return membership != nil &&
		role != models.InvitationRoleRevoked &&
		membership.Role == role &&
		membership.RevokedAt == nil
}

func parsePositiveInt64QueryParam(c echo.Context, field string) (int64, error) {
	raw := strings.TrimSpace(c.QueryParam(field))
	if raw == "" {
		return 0, &services.ValidationError{Field: apiValidationField(field), Message: "is required"}
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return 0, &services.ValidationError{Field: apiValidationField(field), Message: "must be a positive integer"}
	}
	return value, nil
}

func libraryMembershipAuditTargetID(libraryID, userID int64) string {
	return fmt.Sprintf("%s:user:%d", models.FormatLibraryScope(libraryID), userID)
}
