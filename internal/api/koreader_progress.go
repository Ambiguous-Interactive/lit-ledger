package api

import (
	"crypto/md5" //#nosec G501 -- MD5 is required for KOReader wire compatibility
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
)

func koReaderPasswordHash(password string) (string, error) {
	//#nosec G401 -- KOReader sends this digest as its authentication secret
	key := fmt.Sprintf("%x", md5.Sum([]byte(password)))
	return models.HashOPDSCredential(key)
}

func koReaderDigest(raw string) (string, bool) {
	if len(raw) != md5.Size*2 {
		return "", false
	}
	_, err := hex.DecodeString(raw)
	return strings.ToLower(raw), err == nil
}

func (h opdsHandler) authenticateKOReader(c *echo.Context) (db.OPDSAccess, error) {
	c.Response().Header().Set(echo.HeaderCacheControl, "private, no-store")
	request := c.Request()
	key, ok := koReaderDigest(request.Header.Get("X-Auth-Key"))
	if !ok || request.Header.Get("X-Auth-User") != opdsUsername {
		return db.OPDSAccess{}, db.ErrNotFound
	}
	hash, err := models.HashOPDSCredential(key)
	if err != nil {
		return db.OPDSAccess{}, err
	}
	return h.repo.AuthenticateKOReader(request.Context(), hash)
}

func koReaderError(c *echo.Context, status int, message string) error {
	return c.JSON(status, struct {
		Message string `json:"message"`
	}{Message: message})
}

func handleKOReaderError(c *echo.Context, err error) error {
	switch {
	case errors.Is(err, db.ErrNotFound):
		return koReaderError(c, http.StatusUnauthorized, "A current reading-device credential with progress sync enabled is required.")
	case errors.Is(err, db.ErrKOReaderIndexPending):
		return koReaderError(c, http.StatusServiceUnavailable, "The library is still indexing EPUB copies. Try reading progress again later.")
	case errors.Is(err, db.ErrKOReaderDocumentNotFound):
		return koReaderError(c, http.StatusNotFound, "Download an unambiguous EPUB using this library's OPDS catalog.")
	case errors.Is(err, db.ErrKOReaderUpdateConflict):
		return koReaderError(c, http.StatusConflict, "That update key already belongs to a different position.")
	case errors.Is(err, db.ErrKOReaderUpdateLimit):
		return koReaderError(c, http.StatusTooManyRequests, "The daily reading update limit was reached. Try again later.")
	default:
		c.Logger().ErrorContext(c.Request().Context(), "KOReader progress request failed", "error", err)
		return koReaderError(c, http.StatusInternalServerError, "Reading progress is temporarily unavailable.")
	}
}

func (h opdsHandler) AuthorizeKOReader(c *echo.Context) error {
	if _, err := h.authenticateKOReader(c); err != nil {
		return handleKOReaderError(c, err)
	}
	return c.JSON(http.StatusOK, struct {
		Authorized string `json:"authorized"`
	}{Authorized: "OK"})
}

type koReaderPosition struct {
	Document   string  `json:"document"`
	Progress   string  `json:"progress"`
	Percentage float64 `json:"percentage"`
	Device     string  `json:"device"`
	DeviceID   string  `json:"device_id"`
}

func (h opdsHandler) GetKOReaderProgress(c *echo.Context) error {
	access, err := h.authenticateKOReader(c)
	if err != nil {
		return handleKOReaderError(c, err)
	}
	document, ok := koReaderDigest(c.Param("document"))
	if !ok {
		return koReaderError(c, http.StatusBadRequest, "A binary document checksum is required.")
	}
	pos, err := h.repo.GetKOReaderPosition(c.Request().Context(), access, document)
	if errors.Is(err, db.ErrKOReaderDocumentNotFound) || (err == nil && pos.Locator == "") {
		return c.JSON(http.StatusOK, struct{}{})
	}
	if err != nil {
		return handleKOReaderError(c, err)
	}
	return c.JSON(http.StatusOK, struct {
		koReaderPosition
		Timestamp int64 `json:"timestamp"`
	}{koReaderPosition{document, pos.Locator, pos.Percentage, pos.Device, pos.DeviceID}, pos.UpdatedAt.Time.Unix()})
}

func (h opdsHandler) PutKOReaderProgress(c *echo.Context) error {
	access, err := h.authenticateKOReader(c)
	if err != nil {
		return handleKOReaderError(c, err)
	}
	request := c.Request()
	input, err := readKOReaderProgress(c.Response(), request)
	if err != nil {
		return koReaderError(c, http.StatusBadRequest, err.Error())
	}
	if input.Percentage == 0 {
		input.Percentage = 0 // Normalize IEEE negative zero for replay identity.
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return handleKOReaderError(c, err)
	}
	payloadHash := fmt.Sprintf("%x", sha256.Sum256(raw))
	updateKey := "stock:" + payloadHash
	if header := request.Header.Get("Idempotency-Key"); header != "" {
		id, err := uuid.Parse(header)
		if err != nil || id == uuid.Nil || len(header) != 36 {
			return koReaderError(c, http.StatusBadRequest, "Idempotency-Key must be a UUID.")
		}
		updateKey = "client:" + id.String()
	}
	updated, err := h.repo.SaveKOReaderPosition(request.Context(), access, input.Document, updateKey, payloadHash, models.KOReaderPosition{
		Locator: input.Progress, Percentage: input.Percentage, Device: input.Device, DeviceID: input.DeviceID,
	})
	if err != nil {
		return handleKOReaderError(c, err)
	}
	return c.JSON(http.StatusOK, struct {
		Document  string `json:"document"`
		Timestamp int64  `json:"timestamp"`
	}{input.Document, updated.Time.Unix()})
}

func readKOReaderProgress(w http.ResponseWriter, req *http.Request) (koReaderPosition, error) {
	var input struct {
		koReaderPosition
		Percentage *float64 `json:"percentage"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 16<<10))
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		return koReaderPosition{}, errors.New("a valid KOReader progress object is required")
	}
	result := input.koReaderPosition
	document, ok := koReaderDigest(result.Document)
	if !ok || input.Percentage == nil || *input.Percentage < 0 || *input.Percentage > 1 ||
		!validKOReaderText(result.Progress, 4096) || !validKOReaderText(result.Device, 255) || !validKOReaderText(result.DeviceID, 255) {
		return koReaderPosition{}, errors.New("a binary document checksum, locator, percentage, and device are required")
	}
	result.Document, result.Percentage = document, *input.Percentage
	return result, nil
}

func validKOReaderText(value string, limit int) bool {
	return len(value) <= limit && strings.TrimSpace(value) != "" && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}
