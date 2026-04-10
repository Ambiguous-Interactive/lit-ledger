package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/mattn/go-sqlite3"
)

func TestSQLiteConstraintDetection(t *testing.T) {
	t.Parallel()

	foreignKeyErr := sqlite3.Error{Code: sqlite3.ErrConstraint, ExtendedCode: sqlite3.ErrConstraintForeignKey}
	uniqueErr := sqlite3.Error{Code: sqlite3.ErrConstraint, ExtendedCode: sqlite3.ErrConstraintUnique}

	if !isForeignKeyError(foreignKeyErr) {
		t.Fatal("isForeignKeyError() = false, want true for sqlite foreign key constraint")
	}
	if !isForeignKeyError(fmt.Errorf("wrapped: %w", foreignKeyErr)) {
		t.Fatal("isForeignKeyError() = false, want true for wrapped sqlite foreign key constraint")
	}
	if isForeignKeyError(uniqueErr) {
		t.Fatal("isForeignKeyError() = true, want false for unique constraint")
	}

	if !isUniqueConstraintError(uniqueErr) {
		t.Fatal("isUniqueConstraintError() = false, want true for sqlite unique constraint")
	}
	if !isUniqueConstraintError(fmt.Errorf("wrapped: %w", uniqueErr)) {
		t.Fatal("isUniqueConstraintError() = false, want true for wrapped sqlite unique constraint")
	}
	if isUniqueConstraintError(foreignKeyErr) {
		t.Fatal("isUniqueConstraintError() = true, want false for foreign key constraint")
	}
}

func TestSQLiteConstraintDetectionFallbackByMessage(t *testing.T) {
	t.Parallel()

	if !isForeignKeyError(errors.New("FOREIGN KEY constraint failed")) {
		t.Fatal("isForeignKeyError() = false, want true for sqlite fallback message")
	}
	if !isUniqueConstraintError(errors.New("UNIQUE constraint failed: books.title")) {
		t.Fatal("isUniqueConstraintError() = false, want true for sqlite fallback message")
	}
	if !isConstraintError(errors.New("CHECK constraint failed: rating")) {
		t.Fatal("isConstraintError() = false, want true for sqlite check constraint fallback message")
	}
	if !isConstraintError(errors.New("NOT NULL constraint failed: books.title")) {
		t.Fatal("isConstraintError() = false, want true for sqlite NOT NULL constraint fallback message")
	}
}

func TestHandleErrorMapsSQLiteConstraintCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantMessage string
	}{
		{
			name:        "foreign key maps to bad request",
			err:         sqlite3.Error{Code: sqlite3.ErrConstraint, ExtendedCode: sqlite3.ErrConstraintForeignKey},
			wantStatus:  http.StatusBadRequest,
			wantMessage: "referenced entity does not exist",
		},
		{
			name:        "unique maps to conflict",
			err:         sqlite3.Error{Code: sqlite3.ErrConstraint, ExtendedCode: sqlite3.ErrConstraintUnique},
			wantStatus:  http.StatusConflict,
			wantMessage: "resource already exists",
		},
		{
			name:        "check constraint maps to bad request",
			err:         sqlite3.Error{Code: sqlite3.ErrConstraint, ExtendedCode: sqlite3.ErrConstraintCheck},
			wantStatus:  http.StatusBadRequest,
			wantMessage: "request violates a database constraint",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := echo.New()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			rec := httptest.NewRecorder()
			c := e.NewContext(req, rec)

			if err := handleError(c, tc.err); err != nil {
				t.Fatalf("handleError() returned unexpected error: %v", err)
			}
			if rec.Code != tc.wantStatus {
				t.Fatalf("status code = %d, want %d", rec.Code, tc.wantStatus)
			}

			var response ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatalf("json.Unmarshal() returned unexpected error: %v", err)
			}
			if response.Error.Message != tc.wantMessage {
				t.Fatalf("error message = %q, want %q", response.Error.Message, tc.wantMessage)
			}
		})
	}
}
