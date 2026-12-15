package api

import (
	"errors"
	"fmt"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
)

// MaxStagedUploadBodyBytes is the global body limit for raw EPUB staging.
const MaxStagedUploadBodyBytes = db.MaxStagedUploadBytes + 1

const stagedUploadReadTimeout = 10 * time.Minute
const epubDownloadCachePolicy = "private, no-store"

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
	service           *services.UploadService
	audit             *db.AuditEventRepository
	trustProxyHeaders bool
	trustedProxyCIDRs []netip.Prefix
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
	return h.publishEPUB(c, false)
}

func (h uploadSessionHandler) PublishConfirmedEPUB(c *echo.Context) error {
	return h.publishEPUB(c, true)
}

func (h uploadSessionHandler) publishEPUB(c *echo.Context, requireConfirmation bool) error {
	principal, libraryID, id, err := uploadRequestScope(c)
	if err != nil {
		return handleError(c, err)
	}
	var expected *models.UploadEditionReview
	if requireConfirmation {
		var choice models.UploadEditionReview
		if err := c.Bind(&choice); err != nil || !choice.Valid() {
			return uploadHTTPError(c, http.StatusBadRequest, "a valid edition confirmation is required")
		}
		expected = &choice
	}
	asset, err := h.service.PublishEPUB(c.Request().Context(), principal, libraryID, id, expected)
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

func publishedEPUBRequest(c *echo.Context) (*services.AuthPrincipal, uuid.UUID, error) {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return nil, uuid.Nil, err
	}
	rawID := c.QueryParam("assetId")
	id, err := uuid.Parse(rawID)
	if err != nil || id == uuid.Nil || len(rawID) != 36 {
		return nil, uuid.Nil, &services.ValidationError{Field: "assetId", Message: "must be a UUID"}
	}
	return principal, id, nil
}

func (h uploadSessionHandler) RemovePublishedEPUB(c *echo.Context) error {
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	principal, id, err := publishedEPUBRequest(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.service.RemovePublishedEPUB(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h uploadSessionHandler) DownloadEPUB(c *echo.Context) error {
	c.Response().Header().Set(echo.HeaderCacheControl, epubDownloadCachePolicy)
	principal, id, err := publishedEPUBRequest(c)
	if err != nil {
		return handleError(c, err)
	}
	file, media, err := h.service.OpenPublishedEPUB(c.Request().Context(), principal, id)
	if err != nil {
		return handleUploadError(c, err)
	}
	return h.servePublishedEPUB(c, file, media, id, db.OPDSAccess{})
}

func (h uploadSessionHandler) servePublishedEPUB(c *echo.Context, file *os.File, media db.PublishedEPUBMedia, id uuid.UUID, access db.OPDSAccess) error {
	defer func() { _ = file.Close() }()
	req := c.Request()
	resp := c.Response()

	event := models.AuditEvent{
		EventType:  models.AuditEventBookFormatDownloaded,
		Outcome:    models.AuditOutcomeSuccess,
		LibraryID:  &media.LibraryID,
		TargetType: models.AuditTargetBookFormat,
		TargetID:   fmt.Sprintf("%d:epub", media.BookID),
		Metadata: map[string]string{
			"assetId": id.String(), "format": "epub", "sizeBytes": strconv.FormatInt(media.SizeBytes, 10),
		},
	}
	if access.CredentialID != "" {
		event.ActorUserID = &access.UserID
		event.Metadata["opdsCredentialId"] = access.CredentialID
	}
	download := &epubDownloadResponse{
		writer: resp,
		header: resp.Header().Clone(),
		audit: func() error {
			if req.Method == http.MethodHead {
				return nil
			}
			return recordAuditEventWithClientIP(c, h.audit, event, h.trustProxyHeaders, h.trustedProxyCIDRs)
		},
	}
	var filename, disposition string
	if access.CredentialID != "" {
		filename, disposition = opdsEPUBFilename(media.Title, id)
	} else {
		filename = sanitizeDownloadFilename(media.Title, "epub")
		disposition = mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	}
	download.Header().Set(echo.HeaderContentType, "application/epub+zip")
	download.Header().Set("X-Content-Type-Options", "nosniff")
	download.Header().Set(echo.HeaderContentDisposition, disposition)
	download.Header().Set("ETag", strconv.Quote(id.String()))
	http.ServeContent(download, req, filename, time.Time{}, file)
	if download.auditErr != nil {
		c.Logger().ErrorContext(req.Context(), "recording EPUB download audit failed", "error", download.auditErr)
		return uploadHTTPError(c, http.StatusInternalServerError, "internal server error")
	}
	return nil
}

// epubDownloadResponse holds file headers until ServeContent chooses a status
// and the audit for a file response has been recorded.
type epubDownloadResponse struct {
	writer   http.ResponseWriter
	header   http.Header
	audit    func() error
	auditErr error
}

func (w *epubDownloadResponse) Header() http.Header { return w.header }

func (w *epubDownloadResponse) WriteHeader(status int) {
	if status == http.StatusOK || status == http.StatusPartialContent {
		w.auditErr = w.audit()
		if w.auditErr != nil {
			return
		}
	} else {
		w.header.Del(echo.HeaderContentDisposition)
		if status >= http.StatusBadRequest {
			w.header.Del("ETag")
		}
		if status == http.StatusPreconditionFailed {
			w.header.Del(echo.HeaderContentType)
		}
	}
	// ServeContent may clear Cache-Control on an invalid range.
	w.header.Set(echo.HeaderCacheControl, epubDownloadCachePolicy)
	header := w.writer.Header()
	clear(header)
	maps.Copy(header, w.header)
	w.writer.WriteHeader(status)
}

func (w *epubDownloadResponse) Write(p []byte) (int, error) {
	if w.auditErr != nil {
		return 0, w.auditErr
	}
	return w.writer.Write(p)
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
	case errors.Is(err, db.ErrEPUBReviewChanged):
		return uploadHTTPError(c, http.StatusConflict, db.ErrEPUBReviewChanged.Error())
	case errors.Is(err, db.ErrEPUBAlreadyPublished):
		return uploadHTTPError(c, http.StatusConflict, db.ErrEPUBAlreadyPublished.Error())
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
