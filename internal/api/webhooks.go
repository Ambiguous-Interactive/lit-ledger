package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/httpheader"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type webhookPayload struct {
	Title    string            `json:"title"`
	Author   string            `json:"author"`
	Format   string            `json:"format"`
	FilePath string            `json:"filePath"`
	Metadata map[string]string `json:"metadata"`
	ConfigID int64             `json:"configId"`
}

const (
	maxWebhookBodyBytes        = 1 << 20
	webhookSignatureHeaderName = "X-Signature-256"

	hmacFailureHeaderTooLarge   = "header_too_large"
	hmacFailureInvalidHexLength = "invalid_hex_length"
	hmacFailureInvalidHex       = "invalid_hex"
	hmacFailureInvalidMACLength = "invalid_mac_length"
	hmacFailureMACMismatch      = "mac_mismatch"
)

var errWebhookBodyTooLarge = errors.New("webhook request body exceeds limit")

// WebhookHandler handles incoming webhook requests for ebook ingestion.
type WebhookHandler struct {
	ingestSvc *services.IngestService
	syncSvc   *services.SyncService
}

// NewWebhookHandler returns a WebhookHandler backed by the given service and repository.
func NewWebhookHandler(ingestSvc *services.IngestService, syncSvc *services.SyncService) *WebhookHandler {
	requireNonNilDependency("NewWebhookHandler", "IngestService", ingestSvc)
	requireNonNilDependency("NewWebhookHandler", "SyncService", syncSvc)
	return &WebhookHandler{
		ingestSvc: ingestSvc,
		syncSvc:   syncSvc,
	}
}

// HandleEbookReady processes an ebook-ready webhook with HMAC-SHA256 signature verification.
func (h *WebhookHandler) HandleEbookReady(c *echo.Context) error {
	signature := c.Request().Header.Get(webhookSignatureHeaderName)
	if signature == "" {
		return c.JSON(http.StatusUnauthorized, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusUnauthorized,
				Message: "missing X-Signature-256 header",
			},
		})
	}

	expectedMAC, reason, ok := parseHMACSignatureHeader(signature)
	if !ok {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"webhook signature rejected before config lookup: reason=%q signature_header_length=%d",
			reason,
			len(signature),
		))
		return c.JSON(http.StatusUnauthorized, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusUnauthorized,
				Message: "invalid HMAC signature",
			},
		})
	}

	if !isJSONContentType(c.Request().Header.Get(echo.HeaderContentType)) {
		return c.JSON(http.StatusUnsupportedMediaType, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusUnsupportedMediaType,
				Message: "unsupported content type; expected application/json",
			},
		})
	}

	body, err := readWebhookBody(c.Request().Body)
	if err != nil {
		if errors.Is(err, errWebhookBodyTooLarge) {
			return c.JSON(http.StatusRequestEntityTooLarge, ErrorResponse{
				Error: ErrorDetail{
					Code:    http.StatusRequestEntityTooLarge,
					Message: "request body exceeds 1 MiB limit",
				},
			})
		}
		return handleError(c, fmt.Errorf("reading request body: %w", err))
	}

	configID, err := extractWebhookConfigID(body)
	if err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	// configId is required
	if configID == 0 {
		return handleError(c, &services.ValidationError{Field: "configId", Message: "must not be empty"})
	}

	cfg, cfgErr := h.syncSvc.GetConfig(c.Request().Context(), configID)
	if cfgErr != nil {
		return handleError(c, cfgErr)
	}

	// Reject if config is not a webhook type
	if cfg.Method != "webhook" {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"webhook request forbidden: config_id=%d reason=non_webhook_method method=%q",
			configID,
			cfg.Method,
		))
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	}

	// Reject if config is not active
	if !cfg.IsActive {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("webhook request forbidden: config_id=%d reason=inactive_config", configID))
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	}

	// Reject if no webhook secret is configured
	if cfg.WebhookSecret == "" {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf("webhook request forbidden: config_id=%d reason=missing_webhook_secret", configID))
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	}

	if ok, reason := verifyHMACDecoded(body, expectedMAC, cfg.WebhookSecret); !ok {
		c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
			"webhook signature verification failed: config_id=%d reason=%q signature_header_length=%d",
			configID,
			reason,
			len(signature),
		))
		return c.JSON(http.StatusUnauthorized, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusUnauthorized,
				Message: "invalid HMAC signature",
			},
		})
	}

	var payload webhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}
	if payload.ConfigID != configID {
		return handleError(c, &services.ValidationError{Field: "configId", Message: "must match signed configId"})
	}

	evt, err := h.ingestSvc.ProcessWebhook(
		c.Request().Context(),
		payload.ConfigID,
		payload.Title,
		payload.Author,
		payload.Format,
		payload.FilePath,
	)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.EbookSyncEvent]{Data: *evt})
}

// verifyHMAC checks the HMAC-SHA256 signature against the expected value.
func verifyHMAC(message []byte, signature, secret string) (bool, string) {
	expectedMAC, reason, ok := parseHMACSignatureHeader(signature)
	if !ok {
		return false, reason
	}

	return verifyHMACDecoded(message, expectedMAC, secret)
}

func verifyHMACDecoded(message, expectedMAC []byte, secret string) (bool, string) {
	if len(expectedMAC) != sha256.Size {
		return false, hmacFailureInvalidMACLength
	}

	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(message)
	actualMAC := mac.Sum(nil)

	if !hmac.Equal(actualMAC, expectedMAC) {
		return false, hmacFailureMACMismatch
	}

	return true, ""
}

func validateHMACSignatureHeader(signature string) (bool, string) {
	_, reason, ok := parseHMACSignatureHeader(signature)
	if !ok {
		return false, reason
	}

	return true, ""
}

func parseHMACSignatureHeader(signature string) ([]byte, string, bool) {
	if len(signature) > maxWebhookSignatureHeaderBytes {
		return nil, hmacFailureHeaderTooLarge, false
	}

	sig := strings.TrimSpace(signature)
	sig = strings.TrimPrefix(sig, "sha256=")

	if len(sig) != sha256.Size*2 {
		return nil, hmacFailureInvalidHexLength, false
	}

	decoded, err := hex.DecodeString(sig)
	if err != nil {
		return nil, hmacFailureInvalidHex, false
	}

	if len(decoded) != sha256.Size {
		return nil, hmacFailureInvalidMACLength, false
	}

	return decoded, "", true
}

func readWebhookBody(body io.Reader) ([]byte, error) {
	limitedBody := io.LimitReader(body, maxWebhookBodyBytes+1)
	rawBody, err := io.ReadAll(limitedBody)
	if err != nil {
		return nil, err
	}

	if int64(len(rawBody)) > maxWebhookBodyBytes {
		return nil, errWebhookBodyTooLarge
	}

	return rawBody, nil
}

func extractWebhookConfigID(body []byte) (int64, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))

	rootToken, err := decoder.Token()
	if err != nil {
		return 0, err
	}

	rootObject, ok := rootToken.(json.Delim)
	if !ok || rootObject != '{' {
		return 0, errors.New("request body must be a JSON object")
	}

	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return 0, err
		}

		key, ok := keyToken.(string)
		if !ok {
			return 0, errors.New("invalid JSON object key")
		}

		if key == "configId" {
			var configID int64
			if err := decoder.Decode(&configID); err != nil {
				return 0, err
			}
			return configID, nil
		}

		var skip any
		if err := decoder.Decode(&skip); err != nil {
			return 0, err
		}
	}

	if _, err := decoder.Token(); err != nil {
		return 0, err
	}

	return 0, nil
}

func isJSONContentType(contentType string) bool {
	return httpheader.MediaTypeEqual(contentType, echo.MIMEApplicationJSON)
}
