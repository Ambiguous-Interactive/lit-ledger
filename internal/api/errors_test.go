package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type valueSQLiteErr string

func (e valueSQLiteErr) Error() string {
	return string(e)
}

type nonComparableSQLiteErr struct {
	msg    string
	tokens []string
}

func (e nonComparableSQLiteErr) Error() string {
	return e.msg
}

type cycleError struct {
	msg   string
	next  error
	noise []string
}

func (e *cycleError) Error() string {
	return e.msg
}

func (e *cycleError) Unwrap() error {
	return e.next
}

func TestSQLiteConstraintDetection(t *testing.T) {
	t.Parallel()

	foreignKeyErr := errors.New("FOREIGN KEY constraint failed")
	uniqueErr := errors.New("UNIQUE constraint failed: books.title")
	wrappedForeignKeyErr := fmt.Errorf("wrapped foreign key error: %w", foreignKeyErr)
	wrappedUniqueErr := fmt.Errorf("wrapped unique error: %w", uniqueErr)
	joinedForeignKeyErr := errors.Join(errors.New("noise"), fmt.Errorf("joined foreign key: %w", foreignKeyErr))
	joinedUniqueErr := errors.Join(errors.New("noise"), fmt.Errorf("joined unique: %w", uniqueErr))

	if !isForeignKeyError(foreignKeyErr) {
		t.Fatal("isForeignKeyError() = false, want true for sqlite foreign key constraint")
	}
	if !isForeignKeyError(wrappedForeignKeyErr) {
		t.Fatal("isForeignKeyError() = false, want true for wrapped sqlite foreign key constraint")
	}
	if isForeignKeyError(uniqueErr) {
		t.Fatal("isForeignKeyError() = true, want false for unique constraint")
	}
	if !isForeignKeyError(joinedForeignKeyErr) {
		t.Fatal("isForeignKeyError() = false, want true for joined sqlite foreign key constraint")
	}

	if !isUniqueConstraintError(uniqueErr) {
		t.Fatal("isUniqueConstraintError() = false, want true for sqlite unique constraint")
	}
	if !isUniqueConstraintError(wrappedUniqueErr) {
		t.Fatal("isUniqueConstraintError() = false, want true for wrapped sqlite unique constraint")
	}
	if isUniqueConstraintError(foreignKeyErr) {
		t.Fatal("isUniqueConstraintError() = true, want false for foreign key constraint")
	}
	if !isUniqueConstraintError(joinedUniqueErr) {
		t.Fatal("isUniqueConstraintError() = false, want true for joined sqlite unique constraint")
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
	if !isForeignKeyError(valueSQLiteErr("FOREIGN KEY constraint failed")) {
		t.Fatal("isForeignKeyError() = false, want true for value-type sqlite fallback message")
	}
	if !isUniqueConstraintError(valueSQLiteErr("UNIQUE constraint failed: books.title")) {
		t.Fatal("isUniqueConstraintError() = false, want true for value-type sqlite fallback message")
	}
	if !isForeignKeyError(nonComparableSQLiteErr{
		msg:    "FOREIGN KEY constraint failed",
		tokens: []string{"foreign", "key"},
	}) {
		t.Fatal("isForeignKeyError() = false, want true for non-comparable sqlite fallback message")
	}
}

func TestSQLiteConstraintDetectionGuardsCyclicErrorGraphs(t *testing.T) {
	t.Parallel()

	a := &cycleError{msg: "outer wrapper"}
	b := &cycleError{msg: "middle wrapper", noise: []string{"x"}}
	c := &cycleError{msg: "inner wrapper"}

	a.next = b
	b.next = c
	c.next = a

	done := make(chan bool, 1)
	go func() {
		done <- isForeignKeyError(a)
	}()

	select {
	case got := <-done:
		if got {
			t.Fatal("isForeignKeyError() = true, want false for cyclic graph without sqlite constraint text")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("isForeignKeyError() did not return for cyclic error graph")
	}
}

func TestMarkErrorSeenUsesStableKeysForNonComparableErrors(t *testing.T) {
	t.Parallel()

	seenComparable := map[error]struct{}{}
	seenByContent := map[string]struct{}{}

	first := nonComparableSQLiteErr{msg: "constraint failed", tokens: []string{"a"}}
	second := nonComparableSQLiteErr{msg: "constraint failed", tokens: []string{"b"}}

	if !markErrorSeen(first, seenComparable, seenByContent) {
		t.Fatal("markErrorSeen(first) = false, want true")
	}
	if markErrorSeen(second, seenComparable, seenByContent) {
		t.Fatal("markErrorSeen(second) = true, want false for same type+message fallback key")
	}

	key := errorTypeAndMessageKey(valueSQLiteErr("constraint failed"))
	if strings.Contains(key, "%!p(") {
		t.Fatalf("errorTypeAndMessageKey() contained pointer-format artifact: %q", key)
	}
}

func TestHasSQLiteConstraintMessageRejectsNilAndEmptyNeedle(t *testing.T) {
	t.Parallel()

	if hasSQLiteConstraintMessage(nil, "constraint failed") {
		t.Fatal("hasSQLiteConstraintMessage(nil, needle) = true, want false")
	}
	if hasSQLiteConstraintMessage(errors.New("constraint failed"), "") {
		t.Fatal("hasSQLiteConstraintMessage(err, empty needle) = true, want false")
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
			err:         errors.New("FOREIGN KEY constraint failed"),
			wantStatus:  http.StatusBadRequest,
			wantMessage: "referenced entity does not exist",
		},
		{
			name:        "unique maps to conflict",
			err:         errors.New("UNIQUE constraint failed: books.title"),
			wantStatus:  http.StatusConflict,
			wantMessage: "resource already exists",
		},
		{
			name:        "check constraint maps to bad request",
			err:         errors.New("CHECK constraint failed: rating"),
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

// TestHandleErrorMapsSessionNotRefreshableToForbidden pins the sentinel
// mapping for ErrSessionNotRefreshable → HTTP 403. The body is the generic
// opaque "forbidden" message (every StatusForbidden response shares it so a
// caller cannot enumerate policy detail from the body); the 403 status —
// distinct from the 401 returned for missing/expired/absolute-capped
// sessions — is the documented signal that the session is not refreshable.
func TestHandleErrorMapsSessionNotRefreshableToForbidden(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	wrapped := fmt.Errorf("refresh attempt: %w", services.ErrSessionNotRefreshable)
	if err := handleError(c, wrapped); err != nil {
		t.Fatalf("handleError returned unexpected error: %v", err)
	}
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}

	var response ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("json.Unmarshal returned unexpected error: %v", err)
	}
	if response.Error.Code != http.StatusForbidden {
		t.Fatalf("error code = %d, want %d", response.Error.Code, http.StatusForbidden)
	}
	if response.Error.Message != "forbidden" {
		t.Fatalf("error message = %q, want %q (generic forbidden body)", response.Error.Message, "forbidden")
	}
}

// TestHandleErrorValidationDetailLoggedButNotReturned pins the security
// contract: when a *services.ValidationError carries a Detail payload,
// handleError must (a) log it at Info level for operators and (b) leave it
// out of the JSON response body. Info (not Warn) because unauthenticated
// endpoints like /api/config let any prober drive the validation branch;
// Warn-level pager routing would amplify caller-caused noise into an
// on-call signal. The canonical use case is validation of unauthenticated
// config mutations where Detail holds the raw attempted filesystem path
// and Message holds a sanitized, client-safe reason.
func TestHandleErrorValidationDetailLoggedButNotReturned(t *testing.T) {
	t.Parallel()

	e := echo.New()
	var buf bytes.Buffer
	e.Logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	verr := &services.ValidationError{
		Field:   "x",
		Message: "m",
		Detail:  "secret-detail-payload-do-not-return",
	}
	if err := handleError(c, verr); err != nil {
		t.Fatalf("handleError returned unexpected error: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	// Response body must contain the sanitized "Field: Message" form and
	// must NOT contain any substring of Detail.
	body := rec.Body.String()
	if !strings.Contains(body, "x: m") {
		t.Fatalf("response body = %q, want to contain %q", body, "x: m")
	}
	if strings.Contains(body, "secret-detail-payload-do-not-return") {
		t.Fatalf("response body leaks Detail: %q", body)
	}

	// Logger buffer must capture the Detail for operator visibility.
	logs := buf.String()
	if !strings.Contains(logs, "secret-detail-payload-do-not-return") {
		t.Fatalf("logger buffer missing Detail substring; got %q", logs)
	}
	if !strings.Contains(strings.ToUpper(logs), "INFO") {
		t.Fatalf("expected INFO-level validation diagnostic, got %q", logs)
	}
}

// TestHandleErrorValidationEmptyDetailDoesNotLog pins the absence-of-Detail
// branch: validators that author client-safe Message text without any
// operator-only Detail should NOT emit a spurious validation log line.
func TestHandleErrorValidationEmptyDetailDoesNotLog(t *testing.T) {
	t.Parallel()

	e := echo.New()
	var buf bytes.Buffer
	e.Logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	verr := &services.ValidationError{Field: "field", Message: "bad value"}
	if err := handleError(c, verr); err != nil {
		t.Fatalf("handleError returned unexpected error: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if strings.Contains(buf.String(), "validation failed") {
		t.Fatalf("logger should be silent when Detail is empty; got %q", buf.String())
	}
}
