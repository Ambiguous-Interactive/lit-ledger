package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

type createBookRequest struct {
	Title           string `json:"title"`
	Subtitle        string `json:"subtitle"`
	Description     string `json:"description"`
	PageCount       int    `json:"pageCount"`
	Language        string `json:"language"`
	PublicationDate string `json:"publicationDate"`
	CoverImagePath  string `json:"coverImagePath"`
	Source          string `json:"source"`
	LibraryID       *int64 `json:"libraryId"`
}

// updateBookRequest is the wire format for PUT /api/books/{id}. Every field
// is a pointer so an absent JSON key is distinguishable from a zero value —
// the Update handler merges only the fields the client explicitly sent onto
// the current persisted row, preserving enrichment metadata (summary,
// rating, cover_image_url, publisher_id, series_id, series_position) that
// the client did not touch. This is deliberately NOT an alias of
// createBookRequest: aliasing means a PUT that only sets `title` would
// silently wipe every enrichment column to NULL/0 because Update writes
// every column unconditionally.
type updateBookRequest struct {
	Title           *string  `json:"title"`
	Subtitle        *string  `json:"subtitle"`
	Description     *string  `json:"description"`
	PageCount       *int     `json:"pageCount"`
	Language        *string  `json:"language"`
	PublicationDate *string  `json:"publicationDate"`
	CoverImagePath  *string  `json:"coverImagePath"`
	Source          *string  `json:"source"`
	Summary         *string  `json:"summary"`
	Rating          *float64 `json:"rating"`
	CoverImageURL   *string  `json:"coverImageUrl"`
	PublisherID     *int64   `json:"publisherId"`
	SeriesID        *int64   `json:"seriesId"`
	SeriesPosition  *float64 `json:"seriesPosition"`
}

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

// bookPublisherDTO is the inlined publisher representation attached to the
// GET /api/books/{id} response when the book has a resolvable publisher_id.
// Kept minimal — just id and name — because anything richer belongs in a
// future GET /api/publishers/{id} endpoint. Returning nil (omitted via
// `omitempty` on the parent struct) when the book is unpublished or the
// publisher row has been deleted (FK is ON DELETE SET NULL).
type bookPublisherDTO struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// bookSeriesDTO is the inlined series representation attached to the
// GET /api/books/{id} response. Position is copied verbatim from the book's
// `books.series_position` scalar column (not from any resolver view or join
// against book_series); it is nil when the book has no explicit position
// in the series. SortName is the series's canonical sort form and is
// omitted when unset.
type bookSeriesDTO struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	SortName string   `json:"sortName,omitempty"`
	Position *float64 `json:"position,omitempty"`
}

// bookDetailDTO is the wire format for GET /api/books/{id}. It embeds the
// Book model (preserving field tags and `omitempty` on every optional field)
// and layers the resolved publisher / series display objects on top. The
// embed rather than a wrapper struct lets every existing client that parses
// the book fields directly (there are several — the web UI, migration tests)
// keep working without changes.
//
// The embedded Book's CoverImagePath is the one field the payload strips
// per caller: it is operator-facing filesystem layout (a path relative to
// the active Calibre library root), so buildBookDetailDTO clears it unless
// the caller may administer the book's library — mirroring how bookListDTO
// never carries it at all. See principalMaySeeCoverPath.
//
// HasCover is a purely-derived boolean: true iff CoverImagePath or
// CoverImageURL is non-empty. It never touches the filesystem — the web UI
// uses it as a cheap gate for "should I request /api/books/{id}/cover or
// render the placeholder directly?" so the library grid doesn't round-trip
// a 404 for every coverless tile.
type bookDetailDTO struct {
	models.Book
	HasCover  bool                `json:"hasCover"`
	Publisher *bookPublisherDTO   `json:"publisher,omitempty"`
	Series    *bookSeriesDTO      `json:"series,omitempty"`
	Formats   []models.BookFormat `json:"formats,omitempty"`
	// Editions is the PR-4 cross-source edition set: one row per
	// (source, format) pair observed for this book. The list DTO
	// deliberately does NOT include editions — library-grid responses
	// stay light. Omitted when empty so pre-migration-021 rows that
	// have not yet been re-synced do not surface a bare "editions":[]
	// key.
	Editions               []models.Edition `json:"editions,omitempty"`
	CalibreDownloadFormats *[]string        `json:"calibreDownloadFormats,omitempty"`
}

// bookListDTO is the wire format for entries of GET /api/books. It
// INTENTIONALLY does NOT embed models.Book — the detail DTO does, but
// the list endpoint must not leak `coverImagePath` (filesystem layout
// detail) or an unvalidated `coverImageUrl` to clients. A validated remote
// cover URL is included because the browser must load it directly: fetching
// the authenticated cover endpoint follows its redirect and requires CORS
// from the remote host. Local covers still use the authenticated endpoint.
// Every scalar field the library grid actually renders is enumerated here
// explicitly so new columns on the Book model cannot silently escape to the
// list wire.
//
// The detail DTO keeps the raw paths for the admin edit flow
// (`GET /api/books/{id}` is consumed by BookForm.tsx which needs to
// pre-fill the CoverImagePath text input); the list endpoint has no
// such flow. On the detail surface the path is likewise admin-only:
// buildBookDetailDTO strips it for callers who may not administer the
// book's library.
type bookListDTO struct {
	ID              int64           `json:"id"`
	Title           string          `json:"title"`
	Subtitle        string          `json:"subtitle,omitempty"`
	Description     string          `json:"description,omitempty"`
	PageCount       int             `json:"pageCount,omitempty"`
	Language        string          `json:"language,omitempty"`
	PublicationDate string          `json:"publicationDate,omitempty"`
	Summary         string          `json:"summary,omitempty"`
	Rating          *float64        `json:"rating,omitempty"`
	PublisherID     *int64          `json:"publisherId,omitempty"`
	SeriesID        *int64          `json:"seriesId,omitempty"`
	SeriesPosition  *float64        `json:"seriesPosition,omitempty"`
	Source          string          `json:"source"`
	MediaType       string          `json:"mediaType"`
	CreatedAt       models.UnixTime `json:"createdAt"`
	UpdatedAt       models.UnixTime `json:"updatedAt"`
	HasCover        bool            `json:"hasCover"`
	CoverImageURL   string          `json:"coverImageUrl,omitempty"`
	// CoverGeneration is the additive cache-bust counter the
	// frontend cover URL bakes into `?v=${updatedAt}.${gen}` so the
	// browser refetches the cover image even on no-op apply paths.
	// Surfaced on the list DTO so the library grid does not need a
	// detail round-trip to bust stale covers.
	CoverGeneration int64 `json:"coverGeneration"`
}

// toListDTO converts a Book row into the list wire format, deliberately
// dropping coverImagePath / coverImageUrl so the list endpoint cannot
// leak filesystem paths or raw source-supplied URLs to clients.
func toListDTO(b models.Book) bookListDTO {
	return bookListDTO{
		ID:              b.ID,
		Title:           b.Title,
		Subtitle:        b.Subtitle,
		Description:     b.Description,
		PageCount:       b.PageCount,
		Language:        b.Language,
		PublicationDate: b.PublicationDate,
		Summary:         b.Summary,
		Rating:          b.Rating,
		PublisherID:     b.PublisherID,
		SeriesID:        b.SeriesID,
		SeriesPosition:  b.SeriesPosition,
		Source:          b.Source,
		MediaType:       b.MediaType,
		CreatedAt:       b.CreatedAt,
		UpdatedAt:       b.UpdatedAt,
		HasCover:        bookHasCover(b),
		CoverImageURL:   safeExternalCoverURL(b.CoverImageURL),
		CoverGeneration: b.CoverGeneration,
	}
}

// validMediaTypes is the frontend-mirrored enumeration of media_type values
// the API accepts on the `?mediaType=` filter. Adding a value here is a
// three-touchpoint change: models.MediaType* constants, migration 020
// CHECK list, and the frontend `MediaType` union (see
// `.llm/skills/media-type-coverage/SKILL.md`).
var validMediaTypes = map[string]struct{}{
	models.MediaTypeUnknown:  {},
	models.MediaTypeDigital:  {},
	models.MediaTypePhysical: {},
	models.MediaTypeBoth:     {},
}

// bookHasCover returns true when the book carries either a local cover path
// or a remote cover URL — the sole definition of "there is a cover to show"
// for wire-level DTOs. No filesystem access.
func bookHasCover(b models.Book) bool {
	return strings.TrimSpace(b.CoverImagePath) != "" ||
		safeExternalCoverURL(b.CoverImageURL) != ""
}

// safeExternalCoverURL returns only redirect-safe remote cover URLs. The
// list DTO uses this value to let browsers load remote covers directly,
// without exposing filesystem paths or propagating embedded credentials.
func safeExternalCoverURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil ||
		(u.Scheme != "http" && u.Scheme != "https") ||
		u.Host == "" || u.Opaque != "" || u.User != nil {
		return ""
	}
	return u.String()
}

// principalMaySeeCoverPath reports whether the caller may receive the
// operator-facing coverImagePath on a book detail payload: an instance
// admin, or an active library_admin of the book's own library. This mirrors
// the list DTO's standing rule that filesystem layout detail never reaches
// members — coverImagePath names the server's Calibre library layout, and
// the only client flow that consumes it (the BookForm admin edit pre-fill)
// belongs to those admins. Legacy read-side library id 0 is normalized by
// AuthPrincipal.IsLibraryAdminOf, so callers pass the book's raw owner id.
// Contributors keep their write path (PUT still accepts coverImagePath and
// an absent key preserves the stored column); they just no longer read the
// stored value back.
func principalMaySeeCoverPath(principal *services.AuthPrincipal, libraryID int64) bool {
	return principal != nil && principal.IsLibraryAdminOf(libraryID)
}

// BookHandler handles HTTP requests for book resources.
//
// formatRepo and calibreLibraryResolver are optional dependencies used by
// the cover / formats / download surfaces. They may be nil during unit
// tests that only exercise the CRUD paths; the corresponding handlers
// degrade gracefully (404 for missing cover, empty formats list).
//
// editionsRepo is the PR-4 dependency used by the detail handler to
// attach the cross-source edition list to bookDetailDTO. Nil-safe: when
// absent, the detail response simply omits the `editions` key.
type BookHandler struct {
	svc                    *services.BookService
	formatRepo             *db.BookFormatRepository
	editionsRepo           *db.EditionsRepository
	auditRepo              *db.AuditEventRepository
	trustProxyHeaders      bool
	trustedProxyCIDRs      []netip.Prefix
	calibreLibraryResolver calibreLibraryResolver
	calibreAssets          *db.CalibreRepository
	logger                 *slog.Logger
}

// calibreLibraryResolver returns the on-disk Calibre library roots that may
// hold a book's files, ordered most-likely-first, or nil when no library is
// configured.
//
// It is per-book rather than instance-wide because book_formats.relative_path
// is relative to the library the book synced from: resolving every book
// against one library root serves nothing for books in any other active
// library. The router wires the canonical resolver
// (newCalibreLibraryRootResolver); tests can inject a fake.
type calibreLibraryResolver func(ctx context.Context, bookID int64) []string

// NewBookHandler returns a BookHandler backed by the given service.
func NewBookHandler(svc *services.BookService) *BookHandler {
	requireNonNilDependency("NewBookHandler", "BookService", svc)
	return &BookHandler{svc: svc, logger: slog.New(slog.DiscardHandler)}
}

// WithLogger installs the slog.Logger used for the warn-level diagnostics that
// name which branch collapsed a cover / download request to 404. A nil logger
// is silently ignored.
func (h *BookHandler) WithLogger(logger *slog.Logger) *BookHandler {
	if logger != nil {
		h.logger = logger
	}
	return h
}

// WithFormats wires the optional book-format surfaces (cover / formats /
// download) onto the handler. Callers that omit this call get a handler
// whose Cover/ListFormats/Download endpoints return 404; that is the
// correct behaviour for installs without a Calibre library configured.
func (h *BookHandler) WithFormats(repo *db.BookFormatRepository, resolver calibreLibraryResolver) *BookHandler {
	h.formatRepo = repo
	h.calibreLibraryResolver = resolver
	return h
}

// WithCalibreAssets wires source-specific cover and format resolution.
func (h *BookHandler) WithCalibreAssets(repo *db.CalibreRepository) *BookHandler {
	h.calibreAssets = repo
	return h
}

// WithEditions wires the editions repository onto the handler so the
// GET /api/books/{id} detail response includes the cross-source edition
// set. Nil-safe: handlers constructed without this call simply omit the
// `editions` key.
func (h *BookHandler) WithEditions(repo *db.EditionsRepository) *BookHandler {
	h.editionsRepo = repo
	return h
}

// WithAudit wires authorized media download audit recording.
func (h *BookHandler) WithAudit(
	repo *db.AuditEventRepository,
	trustProxyHeaders bool,
	trustedProxyCIDRs []netip.Prefix,
) *BookHandler {
	h.auditRepo = repo
	h.trustProxyHeaders = trustProxyHeaders
	h.trustedProxyCIDRs = append([]netip.Prefix(nil), trustedProxyCIDRs...)
	return h
}

func (h *BookHandler) bookVisibleToPrincipal(c *echo.Context, id int64) (*models.Book, error) {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return nil, err
	}
	return h.svc.GetByIDForPrincipal(c.Request().Context(), principal, id)
}

// List returns a paginated list of books with optional filters.
func (h *BookHandler) List(c *echo.Context) error {
	limit, offset := parsePagination(c)
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var filter db.BookFilter
	if v := c.QueryParam("libraryId"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return handleError(c, &services.ValidationError{Field: "libraryId", Message: "must be a positive integer"})
		}
		filter.LibraryID = &id
	}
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
	if srcs := c.Request().URL.Query()["source"]; len(srcs) > 0 {
		// Expand comma-separated values so clients can pass ?source=a,b or
		// repeated ?source=a&source=b interchangeably.
		expanded := make([]string, 0, len(srcs))
		for _, raw := range srcs {
			for _, part := range strings.Split(raw, ",") {
				expanded = append(expanded, strings.TrimSpace(part))
			}
		}

		normalized := make([]string, 0, len(expanded))
		seen := make(map[string]struct{}, len(expanded))
		for _, s := range expanded {
			if s == "" {
				continue
			}
			if !sources.Valid(s) {
				return handleError(c, &services.ValidationError{Field: "source", Message: "must be a registered source id"})
			}
			if _, ok := seen[s]; ok {
				continue
			}
			seen[s] = struct{}{}
			normalized = append(normalized, s)
		}
		filter.Sources = normalized
	}
	if mts := c.Request().URL.Query()["mediaType"]; len(mts) > 0 {
		// Accept comma-form + repeated-key form symmetrically, matching the
		// `?source=` serialisation contract. Unknown values are rejected
		// with ValidationError so callers can't silently widen the filter.
		expanded := make([]string, 0, len(mts))
		for _, raw := range mts {
			for _, part := range strings.Split(raw, ",") {
				expanded = append(expanded, strings.TrimSpace(part))
			}
		}
		normalized := make([]string, 0, len(expanded))
		seen := make(map[string]struct{}, len(expanded))
		for _, mt := range expanded {
			if mt == "" {
				continue
			}
			if _, ok := validMediaTypes[mt]; !ok {
				return handleError(c, &services.ValidationError{Field: "mediaType", Message: "must be one of: unknown, digital, physical, both"})
			}
			if _, dup := seen[mt]; dup {
				continue
			}
			seen[mt] = struct{}{}
			normalized = append(normalized, mt)
		}
		filter.MediaTypes = normalized
	}
	if filter.ReadingStatus != "" {
		switch filter.ReadingStatus {
		case "want_to_read", "reading", "read", "abandoned":
			// valid
		default:
			return handleError(c, &services.ValidationError{Field: "readingStatus", Message: "must be one of: want_to_read, reading, read, abandoned"})
		}
		// reading_status is per-user (Phase 5): scope the filter join to the
		// authenticated principal so the books list reflects only this user's
		// reading state.
		filter.UserID = principal.User.ID
	}
	filter.Sort = c.QueryParam("sort")

	books, total, err := h.svc.ListForPrincipal(c.Request().Context(), principal, limit, offset, filter)
	if err != nil {
		return handleError(c, err)
	}
	if books == nil {
		books = []models.Book{}
	}
	data := make([]bookListDTO, 0, len(books))
	for _, b := range books {
		data = append(data, toListDTO(b))
	}
	return c.JSON(http.StatusOK, ListResponse[bookListDTO]{
		Data: data,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// Create inserts a new book and returns it.
func (h *BookHandler) Create(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	var req createBookRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	source := sources.DefaultID
	if trimmed := strings.TrimSpace(req.Source); trimmed != "" {
		if !sources.Valid(trimmed) {
			return handleError(c, &services.ValidationError{Field: "source", Message: "must be a registered source id"})
		}
		source = trimmed
	}

	book := &models.Book{
		Title:           req.Title,
		Subtitle:        req.Subtitle,
		Description:     req.Description,
		PageCount:       req.PageCount,
		Language:        req.Language,
		PublicationDate: req.PublicationDate,
		CoverImagePath:  req.CoverImagePath,
		Source:          source,
	}
	if req.LibraryID != nil {
		if *req.LibraryID <= 0 {
			return handleError(c, &services.ValidationError{Field: "libraryId", Message: "must be a positive integer"})
		}
		book.LibraryID = *req.LibraryID
	}

	id, err := h.svc.CreateForPrincipal(c.Request().Context(), principal, book)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.svc.GetByIDForPrincipal(c.Request().Context(), principal, id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.Book]{Data: *created})
}

// GetByID returns a single book by ID.
//
// The response is a bookDetailDTO: it embeds the Book model verbatim and
// layers resolved publisher / series display objects on top when the book's
// publisher_id / series_id are populated. Unresolvable ids (because a
// publisher or series row was deleted with ON DELETE SET NULL already
// nulling the book row's FK, or because the referenced row vanished
// out-of-band) are treated as "no publisher / series" and the nested object
// is simply omitted — the bare publisherId / seriesId on the embedded Book
// remains authoritative.
func (h *BookHandler) GetByID(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	ctx := c.Request().Context()
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	book, err := h.svc.GetByIDForPrincipal(ctx, principal, id)
	if err != nil {
		return handleError(c, err)
	}

	dto := h.buildBookDetailDTO(ctx, book, principal)
	return c.JSON(http.StatusOK, ItemResponse[bookDetailDTO]{Data: dto})
}

// buildBookDetailDTO assembles the GET /api/books/{id} response shape from
// a fetched models.Book, attaching resolved publisher / series objects, the
// observed format set, and the cross-source edition list when the
// corresponding repositories are wired and the row carries the relevant
// FK / observations. Pure read path — no writes. Reused by the Update
// handler so a successful PUT returns the same shape as initial fetches,
// which lets React Query mutations populate the cache with `hasCover`,
// `formats`, `editions`, etc. (otherwise the cache shape diverges and the
// detail page reverts on the next refetch).
//
// The operator-facing coverImagePath is cleared unless the principal may
// administer the book's library (see principalMaySeeCoverPath) — the one
// caller-dependent field on an otherwise caller-independent shape, so the
// React Query cache never mixes member-visible and admin-visible payload
// variants of the same key.
func (h *BookHandler) buildBookDetailDTO(ctx context.Context, book *models.Book, principal *services.AuthPrincipal) bookDetailDTO {
	dto := bookDetailDTO{Book: *book, HasCover: bookHasCover(*book)}
	if !principalMaySeeCoverPath(principal, book.LibraryID) {
		// omitempty drops the JSON key entirely, so member-facing payloads
		// carry no coverImagePath key at all rather than an empty string.
		dto.CoverImagePath = ""
	}
	if book.PublisherID != nil {
		if pub, err := h.svc.GetPublisherByID(ctx, *book.PublisherID); err == nil {
			dto.Publisher = &bookPublisherDTO{ID: pub.ID, Name: pub.Name}
		}
		// A publisher-not-found here is benign (race with a delete that
		// hasn't propagated SET NULL yet, or out-of-band deletion); we
		// deliberately drop the Publisher object rather than surface a 500.
	}
	if book.SeriesID != nil {
		if ser, err := h.svc.GetSeriesByID(ctx, *book.SeriesID); err == nil {
			dto.Series = &bookSeriesDTO{ID: ser.ID, Name: ser.Name, SortName: ser.SortName, Position: book.SeriesPosition}
		}
	}
	if h.formatRepo != nil {
		if formats, err := h.formatRepo.ListByBook(ctx, book.ID); err == nil && len(formats) > 0 {
			dto.Formats = formats
		}
	}
	if h.editionsRepo != nil {
		if editions, err := h.editionsRepo.ListByBookID(ctx, book.ID); err == nil && len(editions) > 0 {
			dto.Editions = editions
		}
	}
	if h.calibreAssets != nil && len(dto.Editions) > 0 {
		formats, err := h.calibreAssets.ListSplitDownloadFormats(ctx, book.ID)
		if err != nil {
			h.logger.WarnContext(ctx, "reading split Calibre downloads", "bookID", book.ID, "error", err)
		} else if formats != nil {
			dto.CalibreDownloadFormats = &formats
		}
	}

	return dto
}

// Cover serves the cover image for a book.
//
// Resolution order:
//  1. book.CoverImageURL — when non-empty and has an http(s) scheme, 302
//     to it. file:// and other schemes are rejected to prevent the
//     server from proxying local-filesystem reads via a URL.
//  2. book.CoverImagePath — joined under the active Calibre library
//     root, with SafeRelativeLibraryPath rejecting traversal, an
//     absolute-path check guarding against rooted inputs, and a
//     post-EvalSymlinks prefix check guarding against symlinks that
//     escape the root. The on-disk file is copied to the response.
//  3. Otherwise 404.
//
// Cache-Control is set to "private, max-age=3600" so the browser can
// cache per-session without a shared proxy hoarding the bytes.
func (h *BookHandler) Cover(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	ctx := c.Request().Context()

	book, err := h.bookVisibleToPrincipal(c, id)
	if err != nil {
		return handleError(c, err)
	}

	if trimmed := strings.TrimSpace(book.CoverImageURL); trimmed != "" {
		u, perr := url.Parse(trimmed)
		// Require a fully-qualified absolute URL: explicit http/https scheme,
		// a non-empty host, and an empty Opaque (so "https:opaque" does not
		// sneak past). Scheme-relative ("//evil/x"), path-only ("http:/x"),
		// and opaque forms ("https:x") all fail one of these checks and are
		// collapsed to 404.
		if perr != nil || u == nil ||
			(u.Scheme != "http" && u.Scheme != "https") ||
			u.Host == "" || u.Opaque != "" || u.User != nil {
			return c.JSON(http.StatusNotFound, ErrorResponse{
				Error: ErrorDetail{Code: http.StatusNotFound, Message: "no cover"},
			})
		}
		return c.Redirect(http.StatusFound, u.String())
	}

	relRaw := strings.TrimSpace(book.CoverImagePath)
	if relRaw == "" {
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{Code: http.StatusNotFound, Message: "no cover"},
		})
	}

	// Never leak filesystem detail — every resolution failure (traversal,
	// missing file, symlink-escape, permission error) collapses to 404.
	f, absPath, _, reason := h.openBookMedia(ctx, id, "", relRaw, 0)
	if reason != "" {
		h.logMediaMiss(ctx, "cover", reason, id)
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{Code: http.StatusNotFound, Message: "no cover"},
		})
	}
	defer f.Close()

	resp := c.Response()
	resp.Header().Set(echo.HeaderContentType, coverContentType(absPath))
	resp.Header().Set("X-Content-Type-Options", "nosniff")
	resp.Header().Set("Cache-Control", "private, max-age=3600")
	resp.WriteHeader(http.StatusOK)
	if _, err := io.Copy(resp, f); err != nil {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("books.Cover: streaming cover for book %d: %v", id, err))
	}
	return nil
}

// ListFormats returns the formats observed for a book.
func (h *BookHandler) ListFormats(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	ctx := c.Request().Context()
	if _, err := h.bookVisibleToPrincipal(c, id); err != nil {
		return handleError(c, err)
	}
	if h.formatRepo == nil {
		return c.JSON(http.StatusOK, ListResponse[models.BookFormat]{
			Data: []models.BookFormat{},
			Meta: unpagedListMetadata(0),
		})
	}
	formats, err := h.formatRepo.ListByBook(ctx, id)
	if err != nil {
		return handleError(c, err)
	}
	if formats == nil {
		formats = []models.BookFormat{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.BookFormat]{
		Data: formats,
		Meta: unpagedListMetadata(len(formats)),
	})
}

// DownloadFormat streams the file backing a book's format to the client
// as an attachment, using the same source-rooted file resolution as Cover.
func (h *BookHandler) DownloadFormat(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	format := strings.ToLower(strings.TrimSpace(c.Param("format")))
	if format == "" {
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{Code: http.StatusNotFound, Message: "format not found"},
		})
	}
	if h.formatRepo == nil {
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{Code: http.StatusNotFound, Message: "format not found"},
		})
	}
	ctx := c.Request().Context()
	book, err := h.bookVisibleToPrincipal(c, id)
	if err != nil {
		return handleError(c, err)
	}
	var relRaw string
	var legacySize int64
	bf, err := h.formatRepo.GetByBookAndFormat(ctx, id, format)
	if err == nil {
		relRaw, legacySize = strings.TrimSpace(bf.RelativePath), bf.SizeBytes
	} else if !errors.Is(err, db.ErrNotFound) {
		return handleError(c, err)
	}
	f, _, size, reason := h.openBookMedia(ctx, id, format, relRaw, legacySize)
	if reason != "" {
		h.logMediaMiss(ctx, "download", reason, id, slog.String("format", format))
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{Code: http.StatusNotFound, Message: "format not found"},
		})
	}
	defer f.Close()

	libraryID := models.NormalizeLibraryIDForRead(book.LibraryID)
	if err := recordAuditEventWithClientIP(c, h.auditRepo, models.AuditEvent{
		EventType:  models.AuditEventBookFormatDownloaded,
		Outcome:    models.AuditOutcomeSuccess,
		LibraryID:  &libraryID,
		TargetType: models.AuditTargetBookFormat,
		TargetID:   fmt.Sprintf("%d:%s", id, format),
		Metadata: map[string]string{
			"format":    format,
			"sizeBytes": strconv.FormatInt(size, 10),
		},
	}, h.trustProxyHeaders, h.trustedProxyCIDRs); err != nil {
		return handleError(c, err)
	}

	filename := sanitizeDownloadFilename(book.Title, format)
	resp := c.Response()
	resp.Header().Set(echo.HeaderContentType, "application/octet-stream")
	resp.Header().Set("X-Content-Type-Options", "nosniff")
	resp.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	resp.WriteHeader(http.StatusOK)
	if _, err := io.Copy(resp, f); err != nil {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("books.DownloadFormat: streaming %q for book %d: %v", format, id, err))
	}
	return nil
}

// openBookMedia resolves verified Calibre assets under their own roots and
// uses the saved catalog path for media that predates source tracking.
func (h *BookHandler) openBookMedia(ctx context.Context, bookID int64, format, rel string, size int64) (*os.File, string, int64, string) {
	var locations []db.CalibreMediaLocation
	var managed bool
	if h.calibreAssets != nil {
		var err error
		cover, legacyPath := "", rel
		if format == "" {
			cover, legacyPath = rel, ""
		}
		locations, managed, err = h.calibreAssets.ListMediaLocations(ctx, bookID, format, cover, legacyPath, size)
		if err != nil {
			return nil, "", 0, "asset-lookup-failed"
		}
	}
	if !managed {
		locations = nil
		if rel != "" {
			for _, root := range h.resolveLibraryRoots(ctx, bookID) {
				locations = append(locations, db.CalibreMediaLocation{Root: root, Path: rel, Size: size})
			}
		}
	}
	for _, location := range locations {
		relative, absPath, err := calibre.ResolveLibraryFile(location.Root, location.Path)
		if err != nil {
			continue
		}
		root, err := os.OpenRoot(location.Root)
		if err != nil {
			continue
		}
		file, err := calibre.OpenLibraryFile(root, relative)
		_ = root.Close()
		if err != nil {
			continue
		}
		if location.ExpectedHash != "" && !verifyLegacyMediaFile(ctx, file, location.ExpectedHash) {
			_ = file.Close()
			continue
		}
		return file, absPath, location.Size, ""
	}
	return nil, "", 0, "unresolvable-in-any-library-root"
}

// Verify and rewind the same open handle so a legacy root change cannot
// substitute different bytes at the saved relative path.
func verifyLegacyMediaFile(ctx context.Context, file *os.File, expectedHash string) bool {
	actual, err := calibre.NewHasher().HashReader(ctx, file)
	if err != nil || actual != expectedHash {
		return false
	}
	_, err = file.Seek(0, io.SeekStart)
	return err == nil
}

// resolveLibraryRoots returns the deduplicated, non-empty candidate Calibre
// library roots for a book.
func (h *BookHandler) resolveLibraryRoots(ctx context.Context, bookID int64) []string {
	if h.calibreLibraryResolver == nil {
		return nil
	}
	raw := h.calibreLibraryResolver(ctx, bookID)
	roots := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, root := range raw {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		if _, dup := seen[root]; dup {
			continue
		}
		seen[root] = struct{}{}
		roots = append(roots, root)
	}
	return roots
}

// logMediaMiss records which branch collapsed a media request to 404.
//
// Every failure path on these endpoints returns the same opaque body, which is
// correct (it leaks neither existence nor path layout) but leaves an operator
// with nothing to diagnose. The reason goes to the log only.
func (h *BookHandler) logMediaMiss(
	ctx context.Context,
	surface, reason string,
	bookID int64,
	attrs ...slog.Attr,
) {
	all := append([]slog.Attr{
		slog.String("surface", surface),
		slog.String("reason", reason),
		slog.Int64("bookId", bookID),
	}, attrs...)
	h.logger.LogAttrs(ctx, slog.LevelWarn, "book media request not served", all...)
}

// coverContentType returns the MIME type for a cover file based on its
// extension; defaults to application/octet-stream for unknown types so
// the browser treats the payload conservatively.
func coverContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}

// sanitizeDownloadFilename strips path separators, quote characters,
// every Unicode control rune, and the BIDI override / formatting code
// points so the Content-Disposition header value is never a vector for
// injection or filename-spoofing. The BIDI override set
// (U+202A–U+202E, U+2066–U+2069) and the LTR/RTL marks
// (U+200E / U+200F) are singled out explicitly because
// unicode.IsControl does NOT cover them — they are classed as
// formatting marks, not control characters — yet they are exactly the
// runes a "savvy.gpj\u202efdp" reversed-filename attack relies on.
func sanitizeDownloadFilename(title, ext string) string {
	safe := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', '"', '\n', '\r', '\t', 0:
			return '_'
		// BIDI overrides and embeddings.
		case '\u202a', '\u202b', '\u202c', '\u202d', '\u202e':
			return -1
		// Isolate controls.
		case '\u2066', '\u2067', '\u2068', '\u2069':
			return -1
		// LTR / RTL marks.
		case '\u200e', '\u200f':
			return -1
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, title)
	safe = strings.TrimSpace(safe)
	if safe == "" {
		safe = "book"
	}
	return safe + "." + ext
}

// routeCoverFieldsForUpdate is the backend mirror of the frontend
// `routeCoverValue` helper (`web/src/lib/cover-routing.ts`). The
// invariant: a URL-shaped string MUST never end up in the
// `coverImagePath` column, because the cover handler resolves that
// column against the Calibre library root and a URL string will
// silently 404. Defense in depth so any caller that forgets the
// frontend helper (CLI, scripts, alternate UI) gets the same
// "URL goes to the URL column" guarantee.
//
// The actual routing logic lives in `services.RouteCoverFields` so
// the bulk-enrichment auto-apply path can reuse it without dragging
// in the API package. This wrapper only adapts the
// `updateBookRequest` shape to the package-shared
// `services.CoverFieldUpdate` carrier and delegates.
//
// See `internal/services/cover_routing.go` for the full rule matrix
// and the URL-validity criteria pinned to the Cover handler's gate.
func routeCoverFieldsForUpdate(book *models.Book, req *updateBookRequest) {
	if req == nil {
		return
	}
	services.RouteCoverFields(book, services.CoverFieldUpdate{
		CoverImageURL:  req.CoverImageURL,
		CoverImagePath: req.CoverImagePath,
	})
}

// Update modifies an existing book and returns the updated version.
//
// The handler reads the current row first, then overlays only the fields
// the client explicitly set in the request body. When the cover is unchanged,
// the write leaves the cover columns alone so a concurrent sync can move it.
func (h *BookHandler) Update(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var req updateBookRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	ctx := c.Request().Context()
	book, err := h.svc.GetByIDForPrincipal(ctx, principal, id)
	if err != nil {
		return handleError(c, err)
	}

	coverPath, coverURL := book.CoverImagePath, book.CoverImageURL
	if req.Title != nil {
		book.Title = *req.Title
	}
	if req.Subtitle != nil {
		book.Subtitle = *req.Subtitle
	}
	if req.Description != nil {
		book.Description = *req.Description
	}
	if req.PageCount != nil {
		book.PageCount = *req.PageCount
	}
	if req.Language != nil {
		book.Language = *req.Language
	}
	if req.PublicationDate != nil {
		book.PublicationDate = *req.PublicationDate
	}
	if req.CoverImagePath != nil {
		book.CoverImagePath = *req.CoverImagePath
	}
	if req.Summary != nil {
		book.Summary = *req.Summary
	}
	if req.Rating != nil {
		v := *req.Rating
		book.Rating = &v
	}
	if req.CoverImageURL != nil {
		book.CoverImageURL = *req.CoverImageURL
	}
	// Defense in depth for clients that route a URL into coverImagePath
	// (the EnrichmentPanel did this before fix 3; the helper
	// `routeCoverValue` in `web/src/lib/cover-routing.ts` is the canonical
	// fix on the frontend, but any future caller — CLI, scripts, alternate
	// UI — gets the same protection here so the URL-in-path-column class
	// of bug cannot reappear silently. The reroute only fires when the
	// caller did NOT also set coverImageUrl; an explicit URL set wins.
	routeCoverFieldsForUpdate(book, &req)
	if req.PublisherID != nil {
		v := *req.PublisherID
		book.PublisherID = &v
	}
	if req.SeriesID != nil {
		v := *req.SeriesID
		book.SeriesID = &v
	}
	if req.SeriesPosition != nil {
		v := *req.SeriesPosition
		book.SeriesPosition = &v
	}
	if req.Source != nil {
		trimmed := strings.TrimSpace(*req.Source)
		if trimmed == "" {
			book.Source = sources.DefaultID
		} else {
			if !sources.Valid(trimmed) {
				return handleError(c, &services.ValidationError{Field: "source", Message: "must be a registered source id"})
			}
			book.Source = trimmed
		}
	}
	book.ID = id
	// Edition changes can update the classification after the initial read.
	book.MediaType = ""

	update := h.svc.UpdateMetadataForPrincipal
	if coverPath != book.CoverImagePath || coverURL != book.CoverImageURL {
		update = h.svc.UpdateForPrincipal
	}
	if err := update(ctx, principal, book); err != nil {
		return handleError(c, err)
	}

	updated, err := h.svc.GetByIDForPrincipal(ctx, principal, id)
	if err != nil {
		return handleError(c, err)
	}

	dto := h.buildBookDetailDTO(ctx, updated, principal)
	return c.JSON(http.StatusOK, ItemResponse[bookDetailDTO]{Data: dto})
}

// Delete removes a book by ID.
func (h *BookHandler) Delete(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DeleteForPrincipal(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// SourceCount is a single {source, count} row in the source-counts response.
type SourceCount struct {
	Source string `json:"source"`
	Count  int    `json:"count"`
}

// sourceCountsResponse is the body of GET /api/books/source-counts. It extends
// ListResponse with an aggregate TotalBooks counter (independent of the
// registry buckets so drift is visible) and a Sum of the returned buckets.
type sourceCountsResponse struct {
	Data       []SourceCount `json:"data"`
	Meta       ListMetadata  `json:"meta"`
	Sum        int           `json:"sum"`
	TotalBooks int           `json:"totalBooks"`
}

// SourceCounts returns per-source book counts including zero-count entries
// for every registered source so the dashboard stat strip is stable. Any
// rows whose `source` value is not in the registry (should be impossible
// given the CHECK constraint, but drift is cheap to detect) are surfaced in
// an "other" bucket and logged at warn level.
func (h *BookHandler) SourceCounts(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	ctx := c.Request().Context()
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	counts, err := h.svc.CountBySourceForPrincipal(ctx, principal)
	if err != nil {
		return handleError(c, err)
	}

	total, err := h.svc.CountTotalForPrincipal(ctx, principal)
	if err != nil {
		return handleError(c, err)
	}

	registry := sources.All()
	data := make([]SourceCount, 0, len(registry)+1)
	seenIDs := make(map[string]struct{}, len(registry))
	sum := 0
	for _, s := range registry {
		seenIDs[s.ID] = struct{}{}
		n := counts[s.ID]
		sum += n
		data = append(data, SourceCount{Source: s.ID, Count: n})
	}

	// Drift bucket: any source IDs persisted but not in the registry fall
	// here so the aggregate totals still reconcile and the operator sees a
	// warn log. With the NOT NULL CHECK constraint this should never fire,
	// but the CHECK could theoretically be bypassed by a manual migration.
	otherCount := 0
	driftIDs := make([]string, 0)
	for id, n := range counts {
		if _, ok := seenIDs[id]; ok {
			continue
		}
		otherCount += n
		driftIDs = append(driftIDs, id)
	}
	if otherCount > 0 {
		sort.Strings(driftIDs)
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("books.SourceCounts: drift detected; %d row(s) carry unregistered source ids %v", otherCount, driftIDs))
		data = append(data, SourceCount{Source: "other", Count: otherCount})
		sum += otherCount
	}

	return c.JSON(http.StatusOK, sourceCountsResponse{
		Data:       data,
		Meta:       unpagedListMetadata(len(data)),
		Sum:        sum,
		TotalBooks: total,
	})
}

// mediaTypeCountsResponse is the body of GET /api/books/media-type-counts.
// Every canonical MediaType* value is always represented (with count 0 when
// no books of that type exist) so the Dashboard strip renders a stable
// four-card layout regardless of ingest state.
type mediaTypeCountsResponse struct {
	Digital    int `json:"digital"`
	Physical   int `json:"physical"`
	Both       int `json:"both"`
	Unknown    int `json:"unknown"`
	TotalBooks int `json:"totalBooks"`
}

// MediaTypeCounts returns a zero-baselined breakdown of books by
// media_type. Drives the Dashboard "By media type" stat strip and lets
// operators eyeball the ingest-classification health in one shot.
func (h *BookHandler) MediaTypeCounts(c *echo.Context) error {
	ctx := c.Request().Context()
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	counts, err := h.svc.CountByMediaTypeForPrincipal(ctx, principal)
	if err != nil {
		return handleError(c, err)
	}
	total, err := h.svc.CountTotalForPrincipal(ctx, principal)
	if err != nil {
		return handleError(c, err)
	}
	return c.JSON(http.StatusOK, mediaTypeCountsResponse{
		Digital:    counts[models.MediaTypeDigital],
		Physical:   counts[models.MediaTypePhysical],
		Both:       counts[models.MediaTypeBoth],
		Unknown:    counts[models.MediaTypeUnknown],
		TotalBooks: total,
	})
}

// Search performs full-text search for books.
func (h *BookHandler) Search(c *echo.Context) error {
	q := c.QueryParam("q")
	limit, offset := parsePagination(c)
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	var libraryID *int64
	if v := c.QueryParam("libraryId"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			return handleError(c, &services.ValidationError{Field: "libraryId", Message: "must be a positive integer"})
		}
		libraryID = &id
	}

	books, err := h.svc.SearchForPrincipal(c.Request().Context(), principal, q, limit, offset, libraryID)
	if err != nil {
		return handleError(c, err)
	}
	if books == nil {
		books = []models.Book{}
	}
	data := make([]bookListDTO, 0, len(books))
	for _, b := range books {
		data = append(data, toListDTO(b))
	}

	return c.JSON(http.StatusOK, ListResponse[bookListDTO]{
		Data: data,
		Meta: ListMetadata{
			Total:  len(books),
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetRelationships returns the authors, categories, and tags linked to a book.
func (h *BookHandler) GetRelationships(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	ctx := c.Request().Context()
	if _, err := h.bookVisibleToPrincipal(c, id); err != nil {
		return handleError(c, err)
	}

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
func (h *BookHandler) SetRelationships(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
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

	if _, err := h.svc.GetByIDForPrincipal(ctx, principal, id); err != nil {
		return handleError(c, err)
	}

	if err := h.svc.SetBookRelationshipsForPrincipal(ctx, principal, id, authorIDs, categoryIDs, tagIDs); err != nil {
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
