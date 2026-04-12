package api

import (
	"errors"
	"net/http"
	"reflect"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/services"
)

// ErrorResponse is the JSON envelope for API errors.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail contains the error code and message.
type ErrorDetail struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// handleError maps an error to the appropriate HTTP status and returns a
// structured JSON error response.
func handleError(c echo.Context, err error) error {
	var valErr *services.ValidationError
	switch {
	case errors.Is(err, services.ErrSyncAlreadyRunning):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: err.Error(),
			},
		})
	case errors.Is(err, db.ErrAlreadyReturned):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: "loan has already been returned",
			},
		})
	case errors.Is(err, db.ErrNotFound):
		return c.JSON(http.StatusNotFound, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusNotFound,
				Message: "resource not found",
			},
		})
	case errors.As(err, &valErr):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusBadRequest,
				Message: valErr.Error(),
			},
		})
	case isForeignKeyError(err):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusBadRequest,
				Message: "referenced entity does not exist",
			},
		})
	case isUniqueConstraintError(err):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: "resource already exists",
			},
		})
	case isConstraintError(err):
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusBadRequest,
				Message: "request violates a database constraint",
			},
		})
	default:
		c.Logger().Errorf("internal server error: %v", err)
		return c.JSON(http.StatusInternalServerError, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusInternalServerError,
				Message: "internal server error",
			},
		})
	}
}

func isForeignKeyError(err error) bool {
	return hasSQLiteConstraintMessage(err, "FOREIGN KEY constraint failed")
}

func isUniqueConstraintError(err error) bool {
	return hasSQLiteConstraintMessage(err, "UNIQUE constraint failed")
}

func isConstraintError(err error) bool {
	return hasSQLiteConstraintMessage(err, "constraint failed")
}

func hasSQLiteConstraintMessage(err error, needle string) bool {
	if err == nil || needle == "" {
		return false
	}

	stack := []error{err}
	seenComparable := map[error]struct{}{}
	seenByContent := map[string]struct{}{}

	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current == nil {
			continue
		}

		if !markErrorSeen(current, seenComparable, seenByContent) {
			continue
		}

		if strings.Contains(current.Error(), needle) {
			return true
		}

		if multi, ok := current.(interface{ Unwrap() []error }); ok {
			stack = append(stack, multi.Unwrap()...)
		}

		if single := errors.Unwrap(current); single != nil {
			stack = append(stack, single)
		}
	}

	return false
}

func markErrorSeen(err error, seenComparable map[error]struct{}, seenByContent map[string]struct{}) bool {
	if err == nil {
		return false
	}

	errType := reflect.TypeOf(err)
	if errType != nil && errType.Comparable() {
		if _, ok := seenComparable[err]; ok {
			return false
		}
		seenComparable[err] = struct{}{}
		return true
	}

	id := errorTypeAndMessageKey(err)
	if _, ok := seenByContent[id]; ok {
		return false
	}
	seenByContent[id] = struct{}{}
	return true
}

func errorTypeAndMessageKey(err error) string {
	errType := reflect.TypeOf(err)
	typeName := "<nil>"
	if errType != nil {
		typeName = errType.String()
	}

	return typeName + ":" + err.Error()
}
