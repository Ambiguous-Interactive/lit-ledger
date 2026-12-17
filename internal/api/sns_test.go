package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/notifications"
	"github.com/labstack/echo/v5"
)

func TestMaskDeviceToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		token string
		want  string
	}{
		{name: "empty token", token: "", want: "...****"},
		{name: "single character token", token: "a", want: "...****"},
		{name: "four character token", token: "abcd", want: "...****"},
		{name: "five character token", token: "abcde", want: "...bcde"},
		{name: "long token", token: "1234567890abcdef", want: "...cdef"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := maskDeviceToken(tc.token); got != tc.want {
				t.Fatalf("maskDeviceToken(%q) = %q, want %q", tc.token, got, tc.want)
			}
		})
	}
}

func TestNewSNSHandlerPanicsOnNilService(t *testing.T) {
	t.Parallel()

	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Fatal("expected panic for nil SNS service")
		}
		got, ok := recovered.(string)
		if !ok {
			t.Fatalf("panic type = %T, want string", recovered)
		}
		want := dependencyPanicMessage("NewSNSHandler", "SNSService")
		if got != want {
			t.Fatalf("panic message = %q, want %q", got, want)
		}
	}()

	_ = NewSNSHandler(nil)
}

func TestRegisterDeviceRejectsOversizedTokenBeforeServiceCall(t *testing.T) {
	t.Parallel()

	e := echo.New()
	payload := `{"deviceToken":"` + strings.Repeat("x", maxDeviceTokenBytes+1) + `","platform":"android"}`
	req := httptest.NewRequest(http.MethodPost, "/api/push/devices", strings.NewReader(payload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	h := NewSNSHandler(&notifications.SNSService{})
	if err := h.RegisterDevice(c); err != nil {
		t.Fatalf("RegisterDevice() returned unexpected error: %v", err)
	}

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if !strings.Contains(rec.Body.String(), "deviceToken: exceeds maximum length") {
		t.Fatalf("response body = %q, want validation error for deviceToken length", rec.Body.String())
	}
}
