package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

type failingWriteResponseWriter struct {
	header http.Header
	status int
	err    error
}

type failingNoContentContext struct {
	echo.Context
	status int
	err    error
	called bool
}

func (w *failingWriteResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *failingWriteResponseWriter) WriteHeader(code int) {
	w.status = code
}

func (w *failingWriteResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return 0, w.err
}

func (c *failingNoContentContext) NoContent(code int) error {
	c.called = true
	c.status = code
	return c.err
}

func TestErrorHandler_ClientErrorsUseMessageStringification(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	ErrorHandler(echo.NewHTTPError(http.StatusBadRequest, "invalid payload"), c)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	var response ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("json.Unmarshal() returned unexpected error: %v", err)
	}

	if response.Error.Message != "invalid payload" {
		t.Fatalf("error message = %q, want %q", response.Error.Message, "invalid payload")
	}
}

func TestErrorHandler_ClientErrorsSanitizeNonStringMessage(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	ErrorHandler(echo.NewHTTPError(http.StatusBadRequest, errors.New("invalid payload")), c)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	var response ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("json.Unmarshal() returned unexpected error: %v", err)
	}

	if response.Error.Message != "bad request" {
		t.Fatalf("error message = %q, want %q", response.Error.Message, "bad request")
	}
}

func TestErrorHandler_ClientErrorsReplaceEmptyStringMessageWithStatusText(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	ErrorHandler(echo.NewHTTPError(http.StatusBadRequest, ""), c)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	var response ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("json.Unmarshal() returned unexpected error: %v", err)
	}

	if response.Error.Message != "bad request" {
		t.Fatalf("error message = %q, want %q", response.Error.Message, "bad request")
	}
}

func TestErrorHandler_NonClientHTTPErrorCodesDoNotExposeMessages(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	ErrorHandler(echo.NewHTTPError(http.StatusFound, "sensitive redirect detail"), c)

	if rec.Code != http.StatusFound {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusFound)
	}

	var response ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("json.Unmarshal() returned unexpected error: %v", err)
	}

	if response.Error.Message != "internal server error" {
		t.Fatalf("error message = %q, want %q", response.Error.Message, "internal server error")
	}
}

func TestErrorHandler_ServerErrorsAlwaysReturnGenericMessage(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	ErrorHandler(echo.NewHTTPError(http.StatusInternalServerError, "sensitive backend detail"), c)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusInternalServerError)
	}

	var response ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("json.Unmarshal() returned unexpected error: %v", err)
	}

	if response.Error.Message != "internal server error" {
		t.Fatalf("error message = %q, want %q", response.Error.Message, "internal server error")
	}
}

func TestErrorHandler_HeadRequestWritesNoBody(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodHead, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	ErrorHandler(echo.NewHTTPError(http.StatusBadRequest, "bad request"), c)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("HEAD response body length = %d, want 0", rec.Body.Len())
	}
}

func TestErrorHandler_LogsJSONWriteFailures(t *testing.T) {
	t.Parallel()

	e := echo.New()
	var logs bytes.Buffer
	e.Logger.SetOutput(&logs)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	failingWriter := &failingWriteResponseWriter{err: errors.New("write failed")}
	c := e.NewContext(req, failingWriter)

	ErrorHandler(echo.NewHTTPError(http.StatusBadRequest, "bad request"), c)

	if failingWriter.status != http.StatusBadRequest {
		t.Fatalf("status code = %d, want %d", failingWriter.status, http.StatusBadRequest)
	}

	logOutput := logs.String()
	if !strings.Contains(logOutput, "failed to write JSON error response") {
		t.Fatalf("logger output %q does not include JSON write failure message", logOutput)
	}
	if !strings.Contains(logOutput, "write failed") {
		t.Fatalf("logger output %q does not include underlying write error", logOutput)
	}
}

func TestErrorHandler_LogsHeadWriteFailures(t *testing.T) {
	t.Parallel()

	e := echo.New()
	var logs bytes.Buffer
	e.Logger.SetOutput(&logs)

	req := httptest.NewRequest(http.MethodHead, "/", nil)
	rec := httptest.NewRecorder()
	baseCtx := e.NewContext(req, rec)

	failingCtx := &failingNoContentContext{
		Context: baseCtx,
		err:     errors.New("head write failed"),
	}

	ErrorHandler(echo.NewHTTPError(http.StatusBadRequest, "bad request"), failingCtx)

	if !failingCtx.called {
		t.Fatalf("NoContent() was not called for HEAD request")
	}
	if failingCtx.status != http.StatusBadRequest {
		t.Fatalf("status code = %d, want %d", failingCtx.status, http.StatusBadRequest)
	}

	logOutput := logs.String()
	if !strings.Contains(logOutput, "failed to write HEAD error response") {
		t.Fatalf("logger output %q does not include HEAD write failure message", logOutput)
	}
	if !strings.Contains(logOutput, "head write failed") {
		t.Fatalf("logger output %q does not include underlying write error", logOutput)
	}
}

func TestClientSafeHTTPErrorMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		code int
		msg  any
		want string
	}{
		{
			name: "uses non-empty trimmed string message",
			code: http.StatusBadRequest,
			msg:  "  invalid payload  ",
			want: "invalid payload",
		},
		{
			name: "falls back to status text for non-string message",
			code: http.StatusBadRequest,
			msg:  errors.New("internal details"),
			want: "bad request",
		},
		{
			name: "falls back to status text for whitespace-only string message",
			code: http.StatusBadRequest,
			msg:  "   ",
			want: "bad request",
		},
		{
			name: "falls back to request failed when status text unavailable",
			code: 499,
			msg:  errors.New("non-standard status"),
			want: "request failed",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := clientSafeHTTPErrorMessage(tc.code, tc.msg)
			if got != tc.want {
				t.Fatalf("clientSafeHTTPErrorMessage(%d, %#v) = %q, want %q", tc.code, tc.msg, got, tc.want)
			}
		})
	}
}
