package api

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

// RequestID returns Echo's built-in request ID middleware configured with
// default settings.
func RequestID() echo.MiddlewareFunc {
	return middleware.RequestID()
}

// ErrorHandler is a custom echo.HTTPErrorHandler that returns structured
// JSON error responses for all HTTP errors.
func ErrorHandler(err error, c echo.Context) {
	if c.Response().Committed {
		return
	}

	code := http.StatusInternalServerError
	message := "internal server error"

	if he, ok := err.(*echo.HTTPError); ok {
		code = he.Code
		if code >= http.StatusBadRequest && code < http.StatusInternalServerError {
			message = clientSafeHTTPErrorMessage(code, he.Message)
		}
	}

	if code >= http.StatusInternalServerError {
		message = "internal server error"
		c.Logger().Error(err)
	}

	// Avoid writing a body for HEAD requests.
	if c.Request().Method == http.MethodHead {
		if writeErr := c.NoContent(code); writeErr != nil {
			c.Logger().Errorf("failed to write HEAD error response: status=%d err=%v", code, writeErr)
		}
		return
	}

	if writeErr := c.JSON(code, ErrorResponse{
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
	}); writeErr != nil {
		c.Logger().Errorf("failed to write JSON error response: status=%d err=%v", code, writeErr)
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
		return func(c echo.Context) error {
			headers := c.Response().Header()
			headers.Set("Deprecation", "true")
			headers.Add("Link", linkValue)
			return next(c)
		}
	}
}

func clientSafeHTTPErrorMessage(code int, msg any) string {
	if text, ok := msg.(string); ok {
		trimmed := strings.TrimSpace(text)
		if trimmed != "" {
			return trimmed
		}
	}

	statusText := strings.ToLower(strings.TrimSpace(http.StatusText(code)))
	if statusText != "" {
		return statusText
	}

	return "request failed"
}
