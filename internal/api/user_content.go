package api

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

type setRatingRequest struct {
	Rating int `json:"rating"`
}

type setReviewRequest struct {
	ReviewText       string `json:"reviewText"`
	ContainsSpoilers bool   `json:"containsSpoilers"`
}

type setReadingStatusRequest struct {
	Status string `json:"status"`
}

type recommendToContactRequest struct {
	ContactID int64  `json:"contactId"`
	Note      string `json:"note"`
}

// UserContentHandler handles HTTP requests for user-generated content.
type UserContentHandler struct {
	svc *services.UserContentService
}

// NewUserContentHandler returns a UserContentHandler backed by the given service.
func NewUserContentHandler(svc *services.UserContentService) *UserContentHandler {
	requireNonNilDependency("NewUserContentHandler", "UserContentService", svc)
	return &UserContentHandler{svc: svc}
}

// GetRating returns the user's rating for a book.
func (h *UserContentHandler) GetRating(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	rating, err := h.svc.GetRating(c.Request().Context(), principal.User.ID, bookID)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.UserRating]{Data: *rating})
}

// SetRating creates or updates a rating for a book.
func (h *UserContentHandler) SetRating(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req setRatingRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	rating, err := h.svc.SetRating(c.Request().Context(), principal.User.ID, bookID, req.Rating)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.UserRating]{Data: *rating})
}

// DeleteRating removes the user's rating for a book.
func (h *UserContentHandler) DeleteRating(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteRating(c.Request().Context(), principal.User.ID, bookID); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// ListRatings returns a paginated list of the user's ratings.
func (h *UserContentHandler) ListRatings(c echo.Context) error {
	limit, offset := parsePagination(c)
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	ratings, total, err := h.svc.ListRatings(c.Request().Context(), principal.User.ID, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if ratings == nil {
		ratings = []models.UserRating{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.UserRating]{
		Data: ratings,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetReview returns the user's review for a book.
func (h *UserContentHandler) GetReview(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	review, err := h.svc.GetReview(c.Request().Context(), principal.User.ID, bookID)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.UserReview]{Data: *review})
}

// SetReview creates or updates a review for a book.
func (h *UserContentHandler) SetReview(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req setReviewRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	review, err := h.svc.SetReview(c.Request().Context(), principal.User.ID, bookID, req.ReviewText, req.ContainsSpoilers)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.UserReview]{Data: *review})
}

// DeleteReview removes the user's review for a book.
func (h *UserContentHandler) DeleteReview(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteReview(c.Request().Context(), principal.User.ID, bookID); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// ListReviews returns a paginated list of the user's reviews.
func (h *UserContentHandler) ListReviews(c echo.Context) error {
	limit, offset := parsePagination(c)
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	reviews, total, err := h.svc.ListReviews(c.Request().Context(), principal.User.ID, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if reviews == nil {
		reviews = []models.UserReview{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.UserReview]{
		Data: reviews,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetReadingStatus returns the reading status for a book.
func (h *UserContentHandler) GetReadingStatus(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	status, err := h.svc.GetReadingStatus(c.Request().Context(), principal.User.ID, bookID)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.ReadingStatus]{Data: *status})
}

// SetReadingStatus creates or updates the reading status for a book.
func (h *UserContentHandler) SetReadingStatus(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req setReadingStatusRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	status, err := h.svc.SetReadingStatus(c.Request().Context(), principal.User.ID, bookID, req.Status)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.ReadingStatus]{Data: *status})
}

// DeleteReadingStatus removes the reading status for a book.
func (h *UserContentHandler) DeleteReadingStatus(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteReadingStatus(c.Request().Context(), principal.User.ID, bookID); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// ListReadingStatuses returns a paginated list of the user's reading statuses, optionally filtered by status.
func (h *UserContentHandler) ListReadingStatuses(c echo.Context) error {
	limit, offset := parsePagination(c)
	statusFilter := c.QueryParam("status")

	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var statuses []models.ReadingStatus
	var total int

	if statusFilter != "" {
		statuses, total, err = h.svc.ListByStatus(c.Request().Context(), principal.User.ID, statusFilter, limit, offset)
	} else {
		statuses, total, err = h.svc.ListReadingStatuses(c.Request().Context(), principal.User.ID, limit, offset)
	}
	if err != nil {
		return handleError(c, err)
	}
	if statuses == nil {
		statuses = []models.ReadingStatus{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.ReadingStatus]{
		Data: statuses,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// ReadingStatusCounts returns the number of the user's books in each reading status.
func (h *UserContentHandler) ReadingStatusCounts(c echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	counts, err := h.svc.ReadingStatusCounts(c.Request().Context(), principal.User.ID)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, counts)
}

// RecommendToContact creates a personal recommendation for a contact owned by the caller.
func (h *UserContentHandler) RecommendToContact(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req recommendToContactRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	rec, err := h.svc.RecommendToContact(c.Request().Context(), principal.User.ID, bookID, req.ContactID, req.Note)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.PersonalRecommendation]{Data: *rec})
}

// GetPersonalRecommendation returns the caller's personal recommendation by ID.
func (h *UserContentHandler) GetPersonalRecommendation(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	rec, err := h.svc.GetPersonalRecommendation(c.Request().Context(), principal.User.ID, id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.PersonalRecommendation]{Data: *rec})
}

// ListBookRecommendations returns all of the caller's personal recommendations for a book.
func (h *UserContentHandler) ListBookRecommendations(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}

	recs, err := h.svc.ListRecommendationsForBook(c.Request().Context(), principal.User.ID, bookID)
	if err != nil {
		return handleError(c, err)
	}
	if recs == nil {
		recs = []models.PersonalRecommendation{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.PersonalRecommendation]{
		Data: recs,
		Meta: unpagedListMetadata(len(recs)),
	})
}

// ListContactRecommendations returns all of the caller's personal recommendations for a contact.
func (h *UserContentHandler) ListContactRecommendations(c echo.Context) error {
	contactID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}

	recs, err := h.svc.ListRecommendationsForContact(c.Request().Context(), principal.User.ID, contactID)
	if err != nil {
		return handleError(c, err)
	}
	if recs == nil {
		recs = []models.PersonalRecommendation{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.PersonalRecommendation]{
		Data: recs,
		Meta: unpagedListMetadata(len(recs)),
	})
}

// DeletePersonalRecommendation removes the caller's personal recommendation by ID.
func (h *UserContentHandler) DeletePersonalRecommendation(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeletePersonalRecommendation(c.Request().Context(), principal.User.ID, id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}
