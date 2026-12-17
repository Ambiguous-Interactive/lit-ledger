package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

// RequestID returns Echo's built-in request ID middleware configured with
// default settings.
func RequestID() echo.MiddlewareFunc {
	return middleware.RequestID()
}

// ErrorHandler is a custom echo.HTTPErrorHandler that returns structured
// JSON error responses for all HTTP errors.
func ErrorHandler(c *echo.Context, err error) {
	if response, _ := echo.UnwrapResponse(c.Response()); response != nil && response.Committed {
		return
	}

	code := echo.StatusCode(err)
	if code == 0 {
		code = http.StatusInternalServerError
	}
	message := "internal server error"
	if code >= http.StatusBadRequest && code < http.StatusInternalServerError {
		clientMessage := ""
		if httpError, ok := err.(*echo.HTTPError); ok {
			clientMessage = httpError.Message
		}
		message = clientSafeHTTPErrorMessage(code, clientMessage)
	}
	if code >= http.StatusInternalServerError {
		c.Logger().ErrorContext(c.Request().Context(), "HTTP request failed", slog.Any("err", err))
	}

	// Avoid writing a body for HEAD requests.
	if c.Request().Method == http.MethodHead {
		if writeErr := c.NoContent(code); writeErr != nil {
			c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write HEAD error response: status=%d err=%v", code, writeErr))
		}
		return
	}

	if writeErr := c.JSON(code, ErrorResponse{
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
	}); writeErr != nil {
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("failed to write JSON error response: status=%d err=%v", code, writeErr))
	}
}

// deprecatedPrefixHeader returns middleware that advertises an endpoint
// prefix as deprecated on every response. It sets two standard-adjacent
// response headers:
//
//   - `Deprecation: true` (RFC 8594 style) — a machine-readable signal
//     that the endpoint is deprecated. RFC 8594 allows either `true`
//     or an HTTP-date; we emit the literal `true` because we don't
//     commit to a removal date yet.
//   - `Link: <successor>; rel="successor-version"` — points clients at
//     the canonical replacement prefix so human-facing tools can surface
//     the upgrade path without scraping docs.
//
// The middleware is intentionally scoped to legacy routes — we install
// it only on aliases that we plan to remove in a future release. Do NOT
// reach for this middleware for routes that are not being deprecated.
func deprecatedPrefixHeader(successorPrefix string) echo.MiddlewareFunc {
	linkValue := "<" + successorPrefix + ">; rel=\"successor-version\""
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			headers := c.Response().Header()
			headers.Set("Deprecation", "true")
			headers.Add("Link", linkValue)
			return next(c)
		}
	}
}

func clientSafeHTTPErrorMessage(code int, msg string) string {
	if trimmed := strings.TrimSpace(msg); trimmed != "" {
		return trimmed
	}

	statusText := strings.ToLower(strings.TrimSpace(http.StatusText(code)))
	if statusText != "" {
		return statusText
	}

	return "request failed"
}

// streamFlusher checks the underlying writer since Echo's response wrapper
// exposes Flush even when the writer cannot stream.
func streamFlusher(c *echo.Context) (http.Flusher, bool) {
	response, err := echo.UnwrapResponse(c.Response())
	if err != nil {
		return nil, false
	}
	flusher, ok := response.ResponseWriter.(http.Flusher)
	return flusher, ok
}
