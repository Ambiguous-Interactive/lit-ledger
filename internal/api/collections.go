package api

import (
	"net/http"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type collectionWriteRequest struct {
	CollectionID int64  `json:"collectionId,omitempty"`
	LibraryID    int64  `json:"libraryId,omitempty"`
	Name         string `json:"name"`
	Description  string `json:"description"`
}

type collectionBookRequest struct {
	CollectionID int64 `json:"collectionId"`
	BookID       int64 `json:"bookId"`
}

// CollectionHandler exposes collection metadata and book assignment APIs.
type CollectionHandler struct {
	collectionRepo *db.CollectionRepository
	libraryRepo    *db.LibraryRepository
}

// NewCollectionHandler returns a CollectionHandler backed by the given repositories.
func NewCollectionHandler(collectionRepo *db.CollectionRepository, libraryRepo *db.LibraryRepository) *CollectionHandler {
	requireNonNilDependency("NewCollectionHandler", "CollectionRepository", collectionRepo)
	requireNonNilDependency("NewCollectionHandler", "LibraryRepository", libraryRepo)
	return &CollectionHandler{collectionRepo: collectionRepo, libraryRepo: libraryRepo}
}

// List returns collections in a library visible to the current principal.
func (h *CollectionHandler) List(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	libraryID, err := parsePositiveInt64QueryParam(c, "libraryId")
	if err != nil {
		return handleError(c, err)
	}
	limit, offset := parsePagination(c)

	var (
		collections []models.Collection
		total       int
	)
	if principal.InstanceAdmin {
		collections, total, err = h.collectionRepo.ListByLibrary(c.Request().Context(), libraryID, limit, offset)
	} else {
		collections, total, err = h.collectionRepo.ListVisibleByLibraryForUser(c.Request().Context(), libraryID, principal.User.ID, limit, offset)
	}
	if err != nil {
		return handleError(c, err)
	}
	if collections == nil {
		collections = []models.Collection{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Collection]{
		Data: collections,
		Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

// Get returns one visible collection by collectionId query parameter.
func (h *CollectionHandler) Get(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	collectionID, err := parsePositiveInt64QueryParam(c, "collectionId")
	if err != nil {
		return handleError(c, err)
	}
	collection, err := h.collectionVisibleToPrincipal(c, principal, collectionID)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[models.Collection]{Data: *collection})
}

// Create creates a collection in a library the principal can contribute to.
func (h *CollectionHandler) Create(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	var req collectionWriteRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	if err := validateCreateCollectionRequest(req); err != nil {
		return handleError(c, err)
	}
	if err := requireCollectionLibraryWriter(principal, req.LibraryID); err != nil {
		return handleError(c, err)
	}
	if _, err := h.libraryRepo.GetByID(c.Request().Context(), req.LibraryID); err != nil {
		return handleError(c, err)
	}

	collection := &models.Collection{
		LibraryID:       req.LibraryID,
		Name:            req.Name,
		Description:     req.Description,
		CreatedByUserID: &principal.User.ID,
	}
	if _, err := h.collectionRepo.Create(c.Request().Context(), collection); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusCreated, ItemResponse[models.Collection]{Data: *collection})
}

// Update rewrites mutable collection metadata.
func (h *CollectionHandler) Update(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	var req collectionWriteRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	if err := validateUpdateCollectionRequest(req); err != nil {
		return handleError(c, err)
	}

	collection, err := h.collectionRepo.GetByID(c.Request().Context(), req.CollectionID)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeCollectionMutation(principal, collection.LibraryID); err != nil {
		return handleError(c, err)
	}
	collection.Name = req.Name
	collection.Description = req.Description
	if err := h.collectionRepo.Update(c.Request().Context(), collection); err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[models.Collection]{Data: *collection})
}

// Delete removes a collection and its book assignments.
func (h *CollectionHandler) Delete(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	collectionID, err := parsePositiveInt64QueryParam(c, "collectionId")
	if err != nil {
		return handleError(c, err)
	}
	collection, err := h.collectionRepo.GetByID(c.Request().Context(), collectionID)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeCollectionMutation(principal, collection.LibraryID); err != nil {
		return handleError(c, err)
	}
	if err := h.collectionRepo.Delete(c.Request().Context(), collectionID); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// ListBooks returns book assignments for one visible collection.
func (h *CollectionHandler) ListBooks(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	collectionID, err := parsePositiveInt64QueryParam(c, "collectionId")
	if err != nil {
		return handleError(c, err)
	}
	if _, err := h.collectionVisibleToPrincipal(c, principal, collectionID); err != nil {
		return handleError(c, err)
	}
	limit, offset := parsePagination(c)
	books, total, err := h.collectionRepo.ListBooks(c.Request().Context(), collectionID, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if books == nil {
		books = []models.CollectionBook{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.CollectionBook]{
		Data: books,
		Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

// AddBook assigns a same-library book to a collection.
func (h *CollectionHandler) AddBook(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	var req collectionBookRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	if err := validateCollectionBookRequest(req); err != nil {
		return handleError(c, err)
	}
	collection, err := h.collectionRepo.GetByID(c.Request().Context(), req.CollectionID)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeCollectionMutation(principal, collection.LibraryID); err != nil {
		return handleError(c, err)
	}
	if err := h.collectionRepo.AddBook(c.Request().Context(), req.CollectionID, req.BookID, &principal.User.ID); err != nil {
		return handleError(c, err)
	}
	book, err := h.collectionRepo.GetBook(c.Request().Context(), req.CollectionID, req.BookID)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, ItemResponse[models.CollectionBook]{Data: *book})
}

// RemoveBook removes a book assignment from a collection.
func (h *CollectionHandler) RemoveBook(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	collectionID, err := parsePositiveInt64QueryParam(c, "collectionId")
	if err != nil {
		return handleError(c, err)
	}
	bookID, err := parsePositiveInt64QueryParam(c, "bookId")
	if err != nil {
		return handleError(c, err)
	}
	collection, err := h.collectionRepo.GetByID(c.Request().Context(), collectionID)
	if err != nil {
		return handleError(c, err)
	}
	if err := authorizeCollectionMutation(principal, collection.LibraryID); err != nil {
		return handleError(c, err)
	}
	if err := h.collectionRepo.RemoveBook(c.Request().Context(), collectionID, bookID); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h *CollectionHandler) collectionVisibleToPrincipal(c *echo.Context, principal *services.AuthPrincipal, collectionID int64) (*models.Collection, error) {
	if principal.InstanceAdmin {
		return h.collectionRepo.GetByID(c.Request().Context(), collectionID)
	}
	return h.collectionRepo.GetVisibleByID(c.Request().Context(), collectionID, principal.User.ID)
}

func validateCreateCollectionRequest(req collectionWriteRequest) error {
	if req.CollectionID != 0 {
		return &services.ValidationError{Field: "collectionId", Message: "must be omitted"}
	}
	if req.LibraryID <= 0 {
		return &services.ValidationError{Field: "libraryId", Message: "must be a positive integer"}
	}
	return validateCollectionWriteRequest(req)
}

func validateUpdateCollectionRequest(req collectionWriteRequest) error {
	if req.CollectionID <= 0 {
		return &services.ValidationError{Field: "collectionId", Message: "must be a positive integer"}
	}
	if req.LibraryID != 0 {
		return &services.ValidationError{Field: "libraryId", Message: "must be omitted"}
	}
	return validateCollectionWriteRequest(req)
}

func validateCollectionWriteRequest(req collectionWriteRequest) error {
	if req.Name == "" {
		return &services.ValidationError{Field: "name", Message: "must not be empty"}
	}
	return nil
}

func validateCollectionBookRequest(req collectionBookRequest) error {
	if req.CollectionID <= 0 {
		return &services.ValidationError{Field: "collectionId", Message: "must be a positive integer"}
	}
	if req.BookID <= 0 {
		return &services.ValidationError{Field: "bookId", Message: "must be a positive integer"}
	}
	return nil
}

func requireCollectionLibraryWriter(principal *services.AuthPrincipal, libraryID int64) error {
	if principal == nil {
		return services.ErrUnauthenticated
	}
	if principal.InstanceAdmin {
		return nil
	}
	role, ok := principal.LibraryRole(libraryID)
	if !ok || (role != models.InvitationRoleLibraryAdmin && role != models.InvitationRoleContributor) {
		return services.ErrForbidden
	}
	return nil
}

func authorizeCollectionMutation(principal *services.AuthPrincipal, libraryID int64) error {
	if principal == nil {
		return services.ErrUnauthenticated
	}
	if principal.InstanceAdmin {
		return nil
	}
	role, ok := principal.LibraryRole(libraryID)
	if !ok {
		return db.ErrNotFound
	}
	switch role {
	case models.InvitationRoleLibraryAdmin, models.InvitationRoleContributor:
		return nil
	case models.InvitationRoleReader:
		return services.ErrForbidden
	default:
		return db.ErrNotFound
	}
}
