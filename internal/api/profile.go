package api

import (
	"bytes"
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// notificationPreferencesPayload is the wire shape of a user's notification
// delivery toggles.
type notificationPreferencesPayload struct {
	EmailEnabled           bool `json:"emailEnabled"`
	PushEnabled            bool `json:"pushEnabled"`
	RecommendationsEnabled bool `json:"recommendationsEnabled"`
}

// readingPreferencesPayload is the wire shape of a user's reading/browse UX
// preferences.
type readingPreferencesPayload struct {
	Theme           string `json:"theme"`
	DefaultBookView string `json:"defaultBookView"`
}

// userPreferencesPayload aggregates a user's preference namespaces plus the
// stored row's timestamps (both zero for the default no-row preferences).
type userPreferencesPayload struct {
	NotificationPreferences notificationPreferencesPayload `json:"notificationPreferences"`
	ReadingPreferences      readingPreferencesPayload      `json:"readingPreferences"`
	CreatedAt               models.UnixTime                `json:"createdAt"`
	UpdatedAt               models.UnixTime                `json:"updatedAt"`
}

// profilePayload is the authenticated user's profile plus resolved
// preferences. The user block reuses authUserPayload so the profile and
// /api/auth/me principal share one user representation.
type profilePayload struct {
	User        authUserPayload        `json:"user"`
	Preferences userPreferencesPayload `json:"preferences"`
}

// updateProfileRequest carries optional profile and preference updates. A nil
// field is left untouched; a non-nil preferences sub-object replaces that whole
// namespace.
type updateProfileRequest struct {
	DisplayName             *string                         `json:"displayName,omitempty"`
	NotificationPreferences *notificationPreferencesPayload `json:"notificationPreferences,omitempty"`
	ReadingPreferences      *readingPreferencesPayload      `json:"readingPreferences,omitempty"`
}

// profileExportPayload is a full export of a user's profile and owned content.
// Ratings/Reviews/ReadingStatus are always non-nil arrays in the wire payload.
type profileExportPayload struct {
	ExportedAt        models.UnixTime                 `json:"exportedAt"`
	Profile           profilePayload                  `json:"profile"`
	Ratings           []models.UserRating             `json:"ratings"`
	Reviews           []models.UserReview             `json:"reviews"`
	ReadingStatus     []models.ReadingStatus          `json:"readingStatus"`
	KOReaderPositions []models.KOReaderPositionExport `json:"koReaderPositions"`
	UploadSessions    []uploadSessionResponse         `json:"uploadSessions"`
}

// ProfileHandler handles per-user profile reads/updates, data export, and
// self-service account deactivation.
type ProfileHandler struct {
	svc *services.ProfileService
}

// NewProfileHandler returns a ProfileHandler backed by the given service.
func NewProfileHandler(svc *services.ProfileService) *ProfileHandler {
	requireNonNilDependency("NewProfileHandler", "ProfileService", svc)
	return &ProfileHandler{svc: svc}
}

// Get returns the authenticated caller's profile and resolved preferences.
func (h *ProfileHandler) Get(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	view, err := h.svc.GetProfile(c.Request().Context(), principal.User.ID)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[profilePayload]{Data: profilePayloadFromView(*view)})
}

// Update applies the non-nil fields of the request to the caller's profile and
// preferences, then returns the updated profile. Omitting a field (including a
// whole preferences namespace) leaves it unchanged; a provided preferences
// namespace fully replaces that namespace, so any field omitted within it takes
// its zero value (e.g. {"notificationPreferences":{}} sets every channel to
// false).
func (h *ProfileHandler) Update(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req updateProfileRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "invalid request body",
		})
	}

	input := services.UpdateProfileInput{DisplayName: req.DisplayName}
	if req.NotificationPreferences != nil {
		input.NotificationPreferences = &models.NotificationPreferences{
			EmailEnabled:           req.NotificationPreferences.EmailEnabled,
			PushEnabled:            req.NotificationPreferences.PushEnabled,
			RecommendationsEnabled: req.NotificationPreferences.RecommendationsEnabled,
		}
	}
	if req.ReadingPreferences != nil {
		input.ReadingPreferences = &models.ReadingPreferences{
			Theme:           req.ReadingPreferences.Theme,
			DefaultBookView: req.ReadingPreferences.DefaultBookView,
		}
	}

	view, err := h.svc.UpdateProfile(c.Request().Context(), principal.User.ID, input)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[profilePayload]{Data: profilePayloadFromView(*view)})
}

// Export returns a full export of the caller's profile and owned content.
func (h *ProfileHandler) Export(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	export, err := h.svc.ExportData(c.Request().Context(), principal.User.ID)
	if err != nil {
		return handleError(c, err)
	}

	// The service already returns non-nil empty slices, but re-enforce the
	// non-null array contract at the API boundary so a future service change
	// cannot emit a JSON `null` for these collections.
	ratings := export.Ratings
	if ratings == nil {
		ratings = []models.UserRating{}
	}
	reviews := export.Reviews
	if reviews == nil {
		reviews = []models.UserReview{}
	}
	readingStatus := export.ReadingStatus
	if readingStatus == nil {
		readingStatus = []models.ReadingStatus{}
	}
	uploads := make([]uploadSessionResponse, 0, len(export.UploadSessions))
	for _, upload := range export.UploadSessions {
		uploads = append(uploads, uploadSessionPayload(upload))
	}

	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.JSON(http.StatusOK, ItemResponse[profileExportPayload]{
		Data: profileExportPayload{
			ExportedAt:        export.ExportedAt,
			Profile:           profilePayloadFromView(export.Profile),
			Ratings:           ratings,
			Reviews:           reviews,
			ReadingStatus:     readingStatus,
			KOReaderPositions: export.KOReaderPositions,
			UploadSessions:    uploads,
		},
	})
}

// ExportStoryGraph downloads the caller's visible reading history as CSV.
func (h *ProfileHandler) ExportStoryGraph(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	var body bytes.Buffer
	if err := h.svc.ExportStoryGraph(c.Request().Context(), &body, principal.User.ID); err != nil {
		return handleError(c, err)
	}
	header := c.Response().Header()
	header.Set(echo.HeaderCacheControl, "no-store")
	header.Set("Content-Disposition", `attachment; filename="lit-ledger-storygraph.csv"`)
	return c.Blob(http.StatusOK, "text/csv; charset=utf-8", body.Bytes())
}

// Deactivate disables the caller's account and revokes every active session.
// Returns 409 when the caller is the last active instance admin.
func (h *ProfileHandler) Deactivate(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.svc.DeactivateAccount(c.Request().Context(), principal.User.ID); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[StatusPayload]{Data: StatusPayload{Status: "ok"}})
}

// Delete performs a GDPR right-to-erasure hard delete of the caller's own
// account: in one serializable transaction the users row is kept but anonymized
// (status=deleted, display name replaced, email/avatar nulled) and every
// per-user content row (ratings, reviews, reading status, push subscriptions,
// device registrations, notification read/hidden state, recommendation
// dismissals, preferences, personal recommendations, external identities,
// sessions, instance-admin grant) is irreversibly erased. The erasure is
// idempotent (a second call is a no-op) and revokes the caller's sessions, so
// the bearer used for this request can no longer authenticate. Returns 409 when
// the caller is the last active instance admin (nothing is erased) and 204 No
// Content on success.
func (h *ProfileHandler) Delete(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.svc.DeleteAccount(c.Request().Context(), principal.User.ID); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// profilePayloadFromView maps a services.ProfileView to its wire payload,
// reusing the authUserPayload field mapping from principalPayload.
func profilePayloadFromView(view services.ProfileView) profilePayload {
	return profilePayload{
		User: authUserPayload{
			ID:             view.User.ID,
			DisplayName:    view.User.DisplayName,
			Email:          view.User.Email,
			AvatarURL:      view.User.AvatarURL,
			AvatarAssetRef: view.User.AvatarAssetRef,
			Status:         view.User.Status,
			CreatedAt:      view.User.CreatedAt,
			UpdatedAt:      view.User.UpdatedAt,
		},
		Preferences: userPreferencesPayload{
			NotificationPreferences: notificationPreferencesPayload{
				EmailEnabled:           view.Preferences.NotificationPreferences.EmailEnabled,
				PushEnabled:            view.Preferences.NotificationPreferences.PushEnabled,
				RecommendationsEnabled: view.Preferences.NotificationPreferences.RecommendationsEnabled,
			},
			ReadingPreferences: readingPreferencesPayload{
				Theme:           view.Preferences.ReadingPreferences.Theme,
				DefaultBookView: view.Preferences.ReadingPreferences.DefaultBookView,
			},
			CreatedAt: view.Preferences.CreatedAt,
			UpdatedAt: view.Preferences.UpdatedAt,
		},
	}
}
