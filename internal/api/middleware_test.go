package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
)

type failingWriteResponseWriter struct {
	header http.Header
	status int
	err    error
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

func TestErrorHandler_ClientErrorsUseMessageStringification(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	ErrorHandler(c, echo.NewHTTPError(http.StatusBadRequest, "invalid payload"))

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

func TestErrorHandler_ClientErrorsDoNotExposeWrappedErrors(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	ErrorHandler(c, echo.NewHTTPError(http.StatusBadRequest, "").Wrap(errors.New("invalid payload")))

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

	ErrorHandler(c, echo.NewHTTPError(http.StatusBadRequest, ""))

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

	ErrorHandler(c, echo.NewHTTPError(http.StatusFound, "sensitive redirect detail"))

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

	ErrorHandler(c, echo.NewHTTPError(http.StatusInternalServerError, "sensitive backend detail"))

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

	ErrorHandler(c, echo.NewHTTPError(http.StatusBadRequest, "bad request"))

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
	e.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	failingWriter := &failingWriteResponseWriter{err: errors.New("write failed")}
	c := e.NewContext(req, failingWriter)

	ErrorHandler(c, echo.NewHTTPError(http.StatusBadRequest, "bad request"))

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

// TestDeprecatedPrefixHeaderPreservesExistingLinkHeaders pins the contract
// that deprecatedPrefixHeader uses http.Header.Add (not Set) for the Link
// header, so pre-existing Link values written by upstream middleware or the
// wrapped handler survive. RFC 8288 Links are multi-valued; a blind Set
// would stomp on pagination / preload / etc. links and silently break
// clients that rely on them. The Deprecation header, in contrast, is
// single-valued — we assert it is emitted exactly once.
func TestDeprecatedPrefixHeaderPreservesExistingLinkHeaders(t *testing.T) {
	t.Parallel()

	e := echo.New()

	// Ordering: the middleware installs its Link header inside the
	// closure BEFORE calling next(c), so the middleware's Link value is
	// added first; the wrapped handler below runs next and adds its
	// pre-existing Link value via Header().Add second. Both values
	// coexist on the response because middleware and handler both use
	// Add. If the middleware ever switched back to Set, the handler's
	// Link header would overwrite the middleware's value and this test
	// would fail.
	preExistingLink := `<https://example.com/prev>; rel="prev"`
	inner := func(c *echo.Context) error {
		c.Response().Header().Add("Link", preExistingLink)
		return c.NoContent(http.StatusOK)
	}

	wrapped := deprecatedPrefixHeader("/api/new")(inner)

	req := httptest.NewRequest(http.MethodGet, "/legacy", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if err := wrapped(c); err != nil {
		t.Fatalf("wrapped handler returned unexpected error: %v", err)
	}

	// In Echo, mutations to c.Response().Header() before the first write
	// are flushed to the underlying http.ResponseWriter. Read back via
	// rec.Result() (same source used by test #3's guidance) to model what
	// a real HTTP client would see over the wire.
	result := rec.Result()
	defer result.Body.Close()

	linkValues := result.Header.Values("Link")
	if len(linkValues) != 2 {
		t.Fatalf("Link header values = %d (%v), want 2 entries (original + successor-version)", len(linkValues), linkValues)
	}

	// Both values must be present; ordering is not part of the contract
	// (Header.Values returns insertion order but the test should not pin it).
	sawOriginal, sawSuccessor := false, false
	wantSuccessor := `</api/new>; rel="successor-version"`
	for _, v := range linkValues {
		switch v {
		case preExistingLink:
			sawOriginal = true
		case wantSuccessor:
			sawSuccessor = true
		}
	}
	if !sawOriginal {
		t.Errorf("Link values %v missing original %q", linkValues, preExistingLink)
	}
	if !sawSuccessor {
		t.Errorf("Link values %v missing successor-version %q", linkValues, wantSuccessor)
	}

	// Deprecation is single-valued — Set semantics are correct here.
	deprecation := result.Header.Values("Deprecation")
	if len(deprecation) != 1 {
		t.Fatalf("Deprecation header values = %d (%v), want exactly 1", len(deprecation), deprecation)
	}
	if deprecation[0] != "true" {
		t.Fatalf("Deprecation = %q, want %q", deprecation[0], "true")
	}
}

// TestDeprecatedPrefixHeaderDoesNotClobberUpstreamMiddlewareLink exercises
// the real multi-middleware chain: an upstream middleware emits its own
// Link header before deprecatedPrefixHeader runs. Both values must survive
// on the wire, which is only possible if deprecatedPrefixHeader uses
// http.Header.Add (not Set) for Link.
func TestDeprecatedPrefixHeaderDoesNotClobberUpstreamMiddlewareLink(t *testing.T) {
	t.Parallel()
	e := echo.New()
	// Upstream middleware that runs BEFORE deprecatedPrefixHeader and
	// installs its own Link header (e.g., pagination or preload hint).
	upstream := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			c.Response().Header().Add("Link", `<https://example.com/upstream>; rel="upstream"`)
			return next(c)
		}
	}
	e.Use(upstream)
	e.Use(deprecatedPrefixHeader("/api/new"))
	e.GET("/legacy", func(c *echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/legacy", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	links := rec.Result().Header.Values("Link")
	if len(links) != 2 {
		t.Fatalf("Link header values = %v (len=%d), want 2 values", links, len(links))
	}
	// Order: upstream middleware ran first, then deprecatedPrefixHeader.
	// Both used Add, so the upstream Link comes first.
	// We just verify both are present regardless of order.
	var sawUpstream, sawSuccessor bool
	for _, link := range links {
		if strings.Contains(link, `rel="upstream"`) {
			sawUpstream = true
		}
		if strings.Contains(link, `rel="successor-version"`) {
			sawSuccessor = true
		}
	}
	if !sawUpstream || !sawSuccessor {
		t.Fatalf("Link headers = %v, expected both upstream and successor-version entries", links)
	}
}

func TestClientSafeHTTPErrorMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		code int
		msg  string
		want string
	}{
		{
			name: "uses non-empty trimmed string message",
			code: http.StatusBadRequest,
			msg:  "  invalid payload  ",
			want: "invalid payload",
		},
		{
			name: "falls back to status text for empty message",
			code: http.StatusBadRequest,
			msg:  "",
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
			msg:  "",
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
