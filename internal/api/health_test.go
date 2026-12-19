package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
)

func TestHealthHandlerAnswersOKWhenPingSucceeds(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	handler := NewHealthHandler(func(context.Context) error { return nil })
	if err := handler.Health(c); err != nil {
		t.Fatalf("Health() returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("Health() status = %d, want %d", rec.Code, http.StatusOK)
	}
	wantBody := "{\"data\":{\"status\":\"ok\"}}\n"
	if got := rec.Body.String(); got != wantBody {
		t.Errorf("Health() body = %q, want %q", got, wantBody)
	}
}

func TestHealthHandlerAnswers503WhenPingFails(t *testing.T) {
	t.Parallel()

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	handler := NewHealthHandler(func(context.Context) error { return errors.New("db down") })
	if err := handler.Health(c); err != nil {
		t.Fatalf("Health() returned error: %v", err)
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("Health() status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	wantBody := "{\"data\":{\"status\":\"unavailable\"}}\n"
	if got := rec.Body.String(); got != wantBody {
		t.Errorf("Health() body = %q, want %q", got, wantBody)
	}
}
