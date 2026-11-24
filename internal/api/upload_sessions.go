package api

import (
	"errors"
	"mime"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// MaxStagedUploadBodyBytes is the global body limit for raw EPUB staging.
const MaxStagedUploadBodyBytes = db.MaxStagedUploadBytes + 1

const stagedUploadReadTimeout = 10 * time.Minute

type uploadSessionResponse struct {
	ID              string                       `json:"id"`
	LibraryID       int64                        `json:"libraryId"`
	FileName        string                       `json:"fileName"`
	SizeBytes       int64                        `json:"sizeBytes"`
	SHA256          string                       `json:"sha256"`
	Status          models.UploadStatus          `json:"status"`
	CreatedAt       models.UnixTime              `json:"createdAt"`
	UpdatedAt       models.UnixTime              `json:"updatedAt"`
	EPUBMetadata    *models.UploadEPUBMetadata   `json:"epubMetadata,omitempty"`
	ValidationError models.UploadValidationError `json:"validationError,omitempty"`
	ScanStatus      models.UploadScanStatus      `json:"scanStatus,omitempty"`
	EditionReview   *models.UploadEditionReview  `json:"editionReview,omitempty"`
	PublishedAt     *models.UnixTime             `json:"publishedAt,omitempty"`
}

type uploadReservationRequest struct {
	FileName  string `json:"fileName"`
	SizeBytes int64  `json:"sizeBytes"`
	SHA256    string `json:"sha256"`
}

type uploadSessionHandler struct {
	service *services.UploadService
}

func (h uploadSessionHandler) Reserve(c *echo.Context) error {
	principal, libraryID, id, err := uploadRequestScope(c)
	if err != nil {
		return handleError(c, err)
	}
	var req uploadReservationRequest
	if err := c.Bind(&req); err != nil {
		return uploadHTTPError(c, http.StatusBadRequest, "a valid JSON reservation is required")
	}
	session, err := h.service.Reserve(c.Request().Context(), principal, libraryID, id, services.UploadReservation(req))
	return uploadSessionResult(c, session, err)
}

func (h uploadSessionHandler) Get(c *echo.Context) error {
	principal, libraryID, id, err := uploadRequestScope(c)
	if err != nil {
		return handleError(c, err)
	}
	session, err := h.service.Get(c.Request().Context(), principal, libraryID, id)
	return uploadSessionResult(c, session, err)
}

func (h uploadSessionHandler) ReviewEdition(c *echo.Context) error {
	principal, libraryID, id, err := uploadRequestScope(c)
	if err != nil {
		return handleError(c, err)
	}
	var choice models.UploadEditionReview
	if err := c.Bind(&choice); err != nil {
		return uploadHTTPError(c, http.StatusBadRequest, "a valid JSON edition choice is required")
	}
	session, err := h.service.ReviewEdition(c.Request().Context(), principal, libraryID, id, choice)
	return uploadSessionResult(c, session, err)
}

func (h uploadSessionHandler) PublishEPUB(c *echo.Context) error {
	principal, libraryID, id, err := uploadRequestScope(c)
	if err != nil {
		return handleError(c, err)
	}
	asset, err := h.service.PublishEPUB(c.Request().Context(), principal, libraryID, id)
	if err != nil {
		return handleUploadError(c, err)
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.JSON(http.StatusOK, ItemResponse[models.LibraryEPUBAsset]{Data: *asset})
}

func (h uploadSessionHandler) ListPublishedEPUBs(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	bookID, err := strconv.ParseInt(c.QueryParam("bookId"), 10, 64)
	if err != nil || bookID < 1 {
		return handleError(c, &services.ValidationError{Field: "bookId", Message: "must be a positive integer"})
	}
	assets, err := h.service.ListPublishedEPUBs(c.Request().Context(), principal, bookID)
	if err != nil {
		return handleError(c, err)
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.JSON(http.StatusOK, ListResponse[models.LibraryEPUBAsset]{
		Data: assets,
		Meta: unpagedListMetadata(len(assets)),
	})
}

func (h uploadSessionHandler) Stage(c *echo.Context) error {
	principal, libraryID, id, err := uploadRequestScope(c)
	if err != nil {
		return handleError(c, err)
	}
	req := c.Request()
	mediaType, _, _ := mime.ParseMediaType(req.Header.Get(echo.HeaderContentType))
	if mediaType != "application/octet-stream" {
		return uploadHTTPError(c, http.StatusUnsupportedMediaType, "send the EPUB as application/octet-stream")
	}
	controller := http.NewResponseController(c.Response())
	switch err := controller.SetReadDeadline(time.Now().Add(stagedUploadReadTimeout)); {
	case err == nil:
		defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	case !errors.Is(err, http.ErrNotSupported):
		return handleError(c, err)
	}
	session, err := h.service.Stage(req.Context(), principal, libraryID, id, req.ContentLength, req.Body)
	return uploadSessionResult(c, session, err)
}

func (h uploadSessionHandler) Discard(c *echo.Context) error {
	principal, libraryID, id, err := uploadRequestScope(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.service.Discard(c.Request().Context(), principal, libraryID, id); err != nil {
		return handleUploadError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func uploadRequestScope(c *echo.Context) (*services.AuthPrincipal, int64, uuid.UUID, error) {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return nil, 0, uuid.Nil, err
	}
	libraryID, err := strconv.ParseInt(c.QueryParam("libraryId"), 10, 64)
	if err != nil || libraryID < 1 {
		return nil, 0, uuid.Nil, &services.ValidationError{Field: "libraryId", Message: "must be a positive integer"}
	}
	rawID := c.QueryParam("uploadId")
	id, err := uuid.Parse(rawID)
	if err != nil || id == uuid.Nil || len(rawID) != 36 {
		return nil, 0, uuid.Nil, &services.ValidationError{Field: "uploadId", Message: "must be a UUID"}
	}
	return principal, libraryID, id, nil
}

func uploadSessionResult(c *echo.Context, session *models.UploadSession, err error) error {
	if err != nil {
		return handleUploadError(c, err)
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	return c.JSON(http.StatusOK, ItemResponse[uploadSessionResponse]{Data: uploadSessionPayload(*session)})
}

func uploadSessionPayload(session models.UploadSession) uploadSessionResponse {
	return uploadSessionResponse{
		ID: session.ID, LibraryID: session.LibraryID, FileName: session.FileName,
		SizeBytes: session.SizeBytes, SHA256: session.SHA256, Status: session.Status,
		CreatedAt: session.CreatedAt, UpdatedAt: session.UpdatedAt,
		EPUBMetadata: session.EPUBMetadata, ValidationError: session.ValidationError,
		ScanStatus: session.ScanStatus, EditionReview: session.EditionReview, PublishedAt: session.PublishedAt,
	}
}

func handleUploadError(c *echo.Context, err error) error {
	var networkError net.Error
	switch {
	case errors.Is(err, services.ErrUploadUnavailable):
		return uploadHTTPError(c, http.StatusServiceUnavailable, "local upload staging is unavailable")
	case errors.Is(err, services.ErrUploadInProgress):
		return uploadHTTPError(c, http.StatusConflict, "upload staging is busy. Retry this request.")
	case errors.Is(err, db.ErrUploadCapacity):
		return uploadHTTPError(c, http.StatusConflict, "the library's upload staging capacity is full")
	case errors.Is(err, db.ErrUploadReviewNotReady):
		return uploadHTTPError(c, http.StatusConflict, db.ErrUploadReviewNotReady.Error())
	case errors.Is(err, db.ErrUploadNotPublishable):
		return uploadHTTPError(c, http.StatusConflict, db.ErrUploadNotPublishable.Error())
	case errors.Is(err, services.ErrPublicationBytesChanged):
		return uploadHTTPError(c, http.StatusConflict, services.ErrPublicationBytesChanged.Error())
	case errors.Is(err, db.ErrInvalidUploadReview):
		return uploadHTTPError(c, http.StatusBadRequest, db.ErrInvalidUploadReview.Error())
	case errors.As(err, &networkError) && networkError.Timeout():
		return uploadHTTPError(c, http.StatusRequestTimeout, "the upload timed out")
	default:
		return handleError(c, err)
	}
}

func uploadHTTPError(c *echo.Context, status int, message string) error {
	return c.JSON(status, ErrorResponse{Error: ErrorDetail{Code: status, Message: message}})
}
