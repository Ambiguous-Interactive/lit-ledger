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
