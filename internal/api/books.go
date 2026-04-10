package api

import (
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

type createBookRequest struct {
	Title           string `json:"title"`
	Subtitle        string `json:"subtitle"`
	Description     string `json:"description"`
	PageCount       int    `json:"pageCount"`
	Language        string `json:"language"`
	PublicationDate string `json:"publicationDate"`
	CoverImagePath  string `json:"coverImagePath"`
}

type updateBookRequest = createBookRequest

type setBookRelationshipsRequest struct {
	AuthorIDs   []int64 `json:"authorIds"`
	CategoryIDs []int64 `json:"categoryIds"`
	TagIDs      []int64 `json:"tagIds"`
}

type bookRelationshipsResponse struct {
	Authors     []models.BookAuthor `json:"authors"`
	CategoryIDs []int64             `json:"categoryIds"`
	TagIDs      []int64             `json:"tagIds"`
}

// BookHandler handles HTTP requests for book resources.
type BookHandler struct {
	svc *services.BookService
}

// NewBookHandler returns a BookHandler backed by the given service.
func NewBookHandler(svc *services.BookService) *BookHandler {
	requireNonNilDependency("NewBookHandler", "BookService", svc)
	return &BookHandler{svc: svc}
}

// List returns a paginated list of books with optional filters.
func (h *BookHandler) List(c echo.Context) error {
	limit, offset := parsePagination(c)

	var filter db.BookFilter
	if v := c.QueryParam("category"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return handleError(c, &services.ValidationError{Field: "category", Message: "must be a positive integer"})
		}
		filter.CategoryID = &id
	}
	if v := c.QueryParam("tag"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return handleError(c, &services.ValidationError{Field: "tag", Message: "must be a positive integer"})
		}
		filter.TagID = &id
	}
	filter.Language = c.QueryParam("language")
	filter.ReadingStatus = c.QueryParam("readingStatus")
	if filter.ReadingStatus != "" {
		switch filter.ReadingStatus {
		case "want_to_read", "reading", "read", "abandoned":
			// valid
		default:
			return handleError(c, &services.ValidationError{Field: "readingStatus", Message: "must be one of: want_to_read, reading, read, abandoned"})
		}
	}
	filter.Sort = c.QueryParam("sort")

	books, total, err := h.svc.List(c.Request().Context(), limit, offset, filter)
	if err != nil {
		return handleError(c, err)
	}
	if books == nil {
		books = []models.Book{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Book]{
		Data: books,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// Create inserts a new book and returns it.
func (h *BookHandler) Create(c echo.Context) error {
	var req createBookRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	book := &models.Book{
		Title:           req.Title,
		Subtitle:        req.Subtitle,
		Description:     req.Description,
		PageCount:       req.PageCount,
		Language:        req.Language,
		PublicationDate: req.PublicationDate,
		CoverImagePath:  req.CoverImagePath,
	}

	id, err := h.svc.Create(c.Request().Context(), book)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.Book]{Data: *created})
}

// GetByID returns a single book by ID.
func (h *BookHandler) GetByID(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	book, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Book]{Data: *book})
}

// Update modifies an existing book and returns the updated version.
func (h *BookHandler) Update(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	var req updateBookRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	book := &models.Book{
		ID:              id,
		Title:           req.Title,
		Subtitle:        req.Subtitle,
		Description:     req.Description,
		PageCount:       req.PageCount,
		Language:        req.Language,
		PublicationDate: req.PublicationDate,
		CoverImagePath:  req.CoverImagePath,
	}

	if err := h.svc.Update(c.Request().Context(), book); err != nil {
		return handleError(c, err)
	}

	updated, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Book]{Data: *updated})
}

// Delete removes a book by ID.
func (h *BookHandler) Delete(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// Search performs full-text search for books.
func (h *BookHandler) Search(c echo.Context) error {
	q := c.QueryParam("q")
	limit, offset := parsePagination(c)

	books, err := h.svc.Search(c.Request().Context(), q, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if books == nil {
		books = []models.Book{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.Book]{
		Data: books,
		Meta: ListMetadata{
			Total:  len(books),
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetRelationships returns the authors, categories, and tags linked to a book.
func (h *BookHandler) GetRelationships(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	ctx := c.Request().Context()

	authors, err := h.svc.GetBookAuthors(ctx, id)
	if err != nil {
		return handleError(c, err)
	}
	if authors == nil {
		authors = []models.BookAuthor{}
	}

	categoryIDs, err := h.svc.GetBookCategories(ctx, id)
	if err != nil {
		return handleError(c, err)
	}
	if categoryIDs == nil {
		categoryIDs = []int64{}
	}

	tagIDs, err := h.svc.GetBookTags(ctx, id)
	if err != nil {
		return handleError(c, err)
	}
	if tagIDs == nil {
		tagIDs = []int64{}
	}

	return c.JSON(http.StatusOK, bookRelationshipsResponse{
		Authors:     authors,
		CategoryIDs: categoryIDs,
		TagIDs:      tagIDs,
	})
}

// SetRelationships replaces the authors, categories, and tags linked to a book.
func (h *BookHandler) SetRelationships(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	var req setBookRelationshipsRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	ctx := c.Request().Context()

	// All three arrays are required to prevent accidental deletion of
	// unmentioned relationship types. Clients must explicitly send an
	// empty array to clear a relationship type.
	if req.AuthorIDs == nil || req.CategoryIDs == nil || req.TagIDs == nil {
		return handleError(c, &services.ValidationError{
			Field:   "body",
			Message: "authorIds, categoryIds, and tagIds are all required (use [] to clear)",
		})
	}

	authorIDs := req.AuthorIDs
	categoryIDs := req.CategoryIDs
	tagIDs := req.TagIDs

	if err := h.svc.SetBookRelationships(ctx, id, authorIDs, categoryIDs, tagIDs); err != nil {
		return handleError(c, err)
	}

	authors, err := h.svc.GetBookAuthors(ctx, id)
	if err != nil {
		return handleError(c, err)
	}
	if authors == nil {
		authors = []models.BookAuthor{}
	}

	respCategoryIDs, err := h.svc.GetBookCategories(ctx, id)
	if err != nil {
		return handleError(c, err)
	}
	if respCategoryIDs == nil {
		respCategoryIDs = []int64{}
	}

	respTagIDs, err := h.svc.GetBookTags(ctx, id)
	if err != nil {
		return handleError(c, err)
	}
	if respTagIDs == nil {
		respTagIDs = []int64{}
	}

	return c.JSON(http.StatusOK, bookRelationshipsResponse{
		Authors:     authors,
		CategoryIDs: respCategoryIDs,
		TagIDs:      respTagIDs,
	})
}
