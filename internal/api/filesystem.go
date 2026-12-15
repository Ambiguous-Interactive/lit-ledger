// Package api provides HTTP handlers for the lit-ledger REST API.
//
// filesystem.go implements the /api/fs/* directory browser endpoints used by
// the web UI's folder picker. See internal/services/filesystem_service.go for
// the security model; the handler is a thin translation layer over the
// service methods.
package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// FilesystemHandler exposes the filesystem browser service as HTTP endpoints.
type FilesystemHandler struct {
	svc *services.FilesystemService
}

// NewFilesystemHandler returns a handler wrapping the given filesystem service.
func NewFilesystemHandler(svc *services.FilesystemService) *FilesystemHandler {
	requireNonNilDependency("NewFilesystemHandler", "FilesystemService", svc)
	return &FilesystemHandler{svc: svc}
}

type mkdirRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// ListRoots returns the server's allowlisted filesystem roots.
func (h *FilesystemHandler) ListRoots(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	roots, err := h.svc.Roots(c.Request().Context())
	if err != nil {
		return h.handleFSError(c, "list_roots", "", err)
	}
	if roots == nil {
		roots = []services.RootEntry{}
	}
	return c.JSON(http.StatusOK, ListResponse[services.RootEntry]{
		Data: roots,
		Meta: unpagedListMetadata(len(roots)),
	})
}

// Browse lists directory entries under the given path.
func (h *FilesystemHandler) Browse(c *echo.Context) error {
	path := c.QueryParam("path")
	showHidden := c.QueryParam("showHidden") == "true"

	resp, err := h.svc.Browse(c.Request().Context(), path, showHidden)
	if err != nil {
		return h.handleFSError(c, "browse", path, err)
	}
	// Defensive nil guard: the service never returns (nil, nil) today, but
	// dereferencing a surprise-nil would panic and surface as a 500 with
	// no log context. Prefer a structured handleError path so the audit
	// log picks it up.
	if resp == nil {
		return handleError(c, errors.New("filesystem service returned nil browse response"))
	}

	return c.JSON(http.StatusOK, ItemResponse[services.BrowseResponse]{Data: *resp})
}

// Stat returns metadata for a single path.
func (h *FilesystemHandler) Stat(c *echo.Context) error {
	path := c.QueryParam("path")

	entry, err := h.svc.Stat(c.Request().Context(), path)
	if err != nil {
		return h.handleFSError(c, "stat", path, err)
	}
	if entry == nil {
		return handleError(c, errors.New("filesystem service returned nil stat entry"))
	}

	return c.JSON(http.StatusOK, ItemResponse[services.FSEntry]{Data: *entry})
}

// Mkdir creates a subdirectory inside an allowlisted parent.
func (h *FilesystemHandler) Mkdir(c *echo.Context) error {
	var req mkdirRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	entry, err := h.svc.Mkdir(c.Request().Context(), req.Path, req.Name)
	if err != nil {
		return h.handleFSError(c, "mkdir", req.Path, err)
	}
	if entry == nil {
		return handleError(c, errors.New("filesystem service returned nil mkdir entry"))
	}

	return c.JSON(http.StatusCreated, ItemResponse[services.FSEntry]{Data: *entry})
}

// handleFSError maps filesystem service errors to HTTP status codes while
// emitting a Warn-level audit log for anything that is not a plain 5xx. We
// intentionally do NOT log successful browses to avoid filling the log with
// routine picker traffic.
func (h *FilesystemHandler) handleFSError(c *echo.Context, op, path string, err error) error {
	var fsErr *services.FSError
	if errors.As(err, &fsErr) {
		// FSError.Error() is authored to be client-safe (the filesystem
		// service constructs sanitized Message text); wrap in
		// clientSafeMessage to declare the review explicitly and
		// satisfy the anti-pattern contract.
		h.logRejection(c, op, path, fsErr.Error())
		code := http.StatusBadRequest
		switch fsErr.Kind {
		case services.FSErrKindPermission:
			code = http.StatusForbidden
		case services.FSErrKindNoSpace:
			code = http.StatusInsufficientStorage
		case services.FSErrKindReadOnly:
			code = http.StatusBadRequest
		}
		return c.JSON(code, ErrorResponse{
			Error: ErrorDetail{Code: code, Message: clientSafeMessage(fsErr.Error())},
		})
	}

	var valErr *services.ValidationError
	if errors.As(err, &valErr) {
		h.logRejection(c, op, path, valErr.Error())
	}
	return handleError(c, err)
}

func (h *FilesystemHandler) logRejection(c *echo.Context, op, path, reason string) {
	c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("fs: rejected %q request path=%q reason=%q remote=%q",
		op, path, reason, c.RealIP()))
}
