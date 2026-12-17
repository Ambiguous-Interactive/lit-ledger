package api

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// invitationGoneMessage is the canonical HTTP 410 body for invitation
// redemption requests against expired or revoked invitations. It is a
// string literal so Rule 15 (no leaking internals) and the validation-
// error message contract are trivially satisfied.
const invitationGoneMessage = "invitation expired or revoked"

// invitationAlreadyRedeemedMessage is the canonical HTTP 409 body for
// invitation redemption requests that race with a prior winner or
// re-submit an already-consumed token.
const invitationAlreadyRedeemedMessage = "invitation already redeemed"

// lastInstanceAdminMessage is the canonical HTTP 409 body returned when a
// self-service account deactivation would remove the last active instance
// admin, leaving the instance with no administrator. It is a string literal
// so the no-leaking-internals rule and the validation-error message contract
// are trivially satisfied. This is deliberately a 409 with a descriptive
// literal rather than a 403 "forbidden" — the forbidden-message contract
// requires every 403 body to say "forbidden", which would erase the reason.
const lastInstanceAdminMessage = "cannot remove the last active instance admin"

// databaseBackupUnsupportedMessage is the HTTP 409 body for a database
// backup request on a Postgres deployment.
const databaseBackupUnsupportedMessage = "database backups are unavailable on Postgres; use the database provider's backups"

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
func handleError(c *echo.Context, err error) error {
	var valErr *services.ValidationError
	switch {
	case errors.Is(err, services.ErrUnauthenticated):
		return c.JSON(http.StatusUnauthorized, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusUnauthorized,
				Message: "unauthorized",
			},
		})
	case errors.Is(err, services.ErrBootstrapAlreadyCompleted):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: "identity bootstrap already completed",
			},
		})
	case errors.Is(err, services.ErrInvitationAlreadyRedeemed):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: invitationAlreadyRedeemedMessage,
			},
		})
	case errors.Is(err, services.ErrInvitationGone):
		return c.JSON(http.StatusGone, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusGone,
				Message: invitationGoneMessage,
			},
		})
	case errors.Is(err, services.ErrForbidden):
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	case errors.Is(err, services.ErrSessionNotRefreshable):
		// Generic "forbidden" body: every StatusForbidden response in the API
		// returns the same opaque message so a caller cannot enumerate policy
		// detail from the body (enforced by the forbidden-message contract
		// test). The 403 status itself — vs the 401 returned for
		// missing/expired/absolute-capped sessions — is the documented signal
		// that the session is not refreshable (see docs/openapi.yaml).
		return c.JSON(http.StatusForbidden, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusForbidden,
				Message: "forbidden",
			},
		})
	case errors.Is(err, services.ErrOIDCNotConfigured):
		return c.JSON(http.StatusServiceUnavailable, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusServiceUnavailable,
				Message: "oidc login is not configured",
			},
		})
	case errors.Is(err, services.ErrOIDCStateStoreUnavailable):
		c.Logger().ErrorContext(c.Request().Context(), "OIDC state consumption failed", "error", err)
		return c.JSON(http.StatusServiceUnavailable, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusServiceUnavailable,
				Message: "single sign-on temporarily unavailable",
			},
		})
	case errors.Is(err, db.ErrCalibreCopySplitISBN):
		return c.JSON(http.StatusConflict, ErrorResponse{Error: ErrorDetail{
			Code: http.StatusConflict, Message: "This source matches the original catalog ISBN. Keep this source on the original book or correct its catalog ISBN before splitting.",
		}})
	case errors.Is(err, db.ErrCalibreCopySplitChanged):
		return c.JSON(http.StatusConflict, ErrorResponse{Error: ErrorDetail{
			Code: http.StatusConflict, Message: "Calibre copy evidence changed. Review the preview again.",
		}})
	case errors.Is(err, services.ErrSyncAlreadyRunning):
		// Sentinel error authored in-house; its text is intentionally
		// client-safe.
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: clientSafeMessage(err.Error()),
			},
		})
	case errors.Is(err, services.ErrDatabaseBackupUnsupported):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: databaseBackupUnsupportedMessage,
			},
		})
	case errors.Is(err, services.ErrLastInstanceAdmin):
		// Self-service deactivation that would orphan the instance of its
		// last administrator. 409 (not 403) with a descriptive literal so
		// the client learns why; see lastInstanceAdminMessage.
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: lastInstanceAdminMessage,
			},
		})
	case errors.Is(err, db.ErrAlreadyReturned):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: "loan has already been returned",
			},
		})
	case errors.Is(err, db.ErrDuplicate):
		return c.JSON(http.StatusConflict, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusConflict,
				Message: "resource already exists",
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
		if valErr.Detail != "" {
			// Infof, not Warnf: /api/config is reachable without
			// authentication, so a prober can trigger the validation
			// branch at will. Pager routing off Warn would then amplify
			// caller-caused noise into an on-call signal.
			c.Logger().InfoContext(c.Request().Context(), fmt.Sprintf(
				"validation failed: field=%q message=%q detail=%q",
				valErr.Field, valErr.Message, valErr.Detail,
			))
		}
		// ValidationError.Error() is designed to be client-safe (Detail is
		// intentionally omitted from the Error() string and has json:"-").
		return c.JSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Code:    http.StatusBadRequest,
				Message: clientSafeMessage(valErr.Error()),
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
		c.Logger().ErrorContext(c.Request().Context(), fmt.Sprintf("internal server error: %v", err))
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
