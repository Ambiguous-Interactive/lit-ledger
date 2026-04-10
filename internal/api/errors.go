package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/mattn/go-sqlite3"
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
	if hasSQLiteConstraint(err, sqlite3.ErrConstraintForeignKey) {
		return true
	}
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

func isUniqueConstraintError(err error) bool {
	if hasSQLiteConstraint(err, sqlite3.ErrConstraintUnique) {
		return true
	}
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func isConstraintError(err error) bool {
	if hasSQLiteCode(err, sqlite3.ErrConstraint) {
		return true
	}
	if err == nil {
		return false
	}

	msg := err.Error()
	return strings.Contains(msg, "CHECK constraint failed") ||
		strings.Contains(msg, "NOT NULL constraint failed")
}

func hasSQLiteConstraint(err error, extendedCode sqlite3.ErrNoExtended) bool {
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	return sqliteErr.ExtendedCode == extendedCode
}

func hasSQLiteCode(err error, code sqlite3.ErrNo) bool {
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	return sqliteErr.Code == code
}
