package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/recommendations"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// handlerFakeProvider is a minimal Provider used only by the handler
// truncation test below. It lives here (rather than reusing the
// recommendations-package fakeProvider) because that fake is an internal
// test fixture of a sibling package.
type handlerFakeProvider struct {
	id      string
	results []recommendations.Result
}

func (f *handlerFakeProvider) ID() string          { return f.id }
func (f *handlerFakeProvider) DisplayName() string { return f.id }
func (f *handlerFakeProvider) Capabilities() []recommendations.Capability {
	return []recommendations.Capability{recommendations.CapSimilarToBook}
}
func (f *handlerFakeProvider) Available(ctx context.Context) bool { return true }
func (f *handlerFakeProvider) Suggest(ctx context.Context, req recommendations.SuggestRequest) ([]recommendations.Result, error) {
	return f.results, nil
}

// TestListRecommendationProviders smoke-checks GET /api/recommendations/providers.
// The default wiring registers exactly one provider ("llm"), so we assert:
//   - HTTP 200
//   - the response envelope contains a Data array
//   - the built-in "llm" provider is present with an id of "llm", a
//     non-empty DisplayName, and at least one declared Capability.
//
// The Available flag is probed live against Ollama. In CI the host is
// usually unreachable, but not reliably so — a developer running the
// suite with a local Ollama would see Available=true. Do NOT assert on
// Available here; the flag is an environmental observation, not a
// contract this endpoint controls, and a strict assertion would be
// flaky. The three assertions below (id, DisplayName, Capabilities)
// are sufficient to pin the endpoint shape.
func TestListRecommendationProviders(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/recommendations/providers", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []struct {
			ID           string   `json:"id"`
			DisplayName  string   `json:"displayName"`
			Available    bool     `json:"available"`
			Capabilities []string `json:"capabilities"`
		} `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data) == 0 {
		t.Fatalf("no providers returned")
	}

	var llm *struct {
		ID           string   `json:"id"`
		DisplayName  string   `json:"displayName"`
		Available    bool     `json:"available"`
		Capabilities []string `json:"capabilities"`
	}
	for i := range resp.Data {
		if resp.Data[i].ID == "llm" {
			llm = &resp.Data[i]
			break
		}
	}
	if llm == nil {
		t.Fatalf("expected llm provider in response; got %+v", resp.Data)
	}
	if llm != nil && llm.DisplayName == "" {
		t.Fatalf("llm provider DisplayName is empty")
	}
	if llm != nil && len(llm.Capabilities) == 0 {
		t.Fatalf("llm provider Capabilities is empty")
	}
}

// TestRecommendationsEngineParamUnknown confirms that passing an unknown
// engine to GET /api/books/:id/recommendations surfaces an error response
// (the handler's unknown-engine path routes through handleError).
func TestRecommendationsEngineParamUnknown(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/books/1/recommendations?engine=does-not-exist", "")
	if rec.Code == http.StatusOK {
		t.Fatalf("expected error for unknown engine, got 200 body=%s", rec.Body.String())
	}
}

// TestRecommendationsEngineParamLimitValidation pins the 400 rejection
// behavior for ?limit=... when ?engine=<id> is present. Prior to the fix
// this handler silently ignored bad/negative/zero limit values and
// proceeded with DefaultLimit; it now surfaces a structured validation
// error. The 999999 case exercises the MaxLimit clamp: oversized but
// otherwise valid limits must still succeed with at-most MaxLimit rows.
func TestRecommendationsEngineParamLimitValidation(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	ctx := context.Background()

	// Seed a real book so the handler has a valid target id to route through.
	// The "all" engine fan-out is fine with an empty result set — we are
	// only pinning the handler-level validation + clamping contract.
	bookRepo := db.NewBookRepository(database)
	bookID, err := bookRepo.Create(ctx, &models.Book{Title: "Limit Validation Target"})
	if err != nil {
		t.Fatalf("BookRepository.Create() returned unexpected error: %v", err)
	}

	rejectTests := []struct {
		name string
		path string
	}{
		{name: "non-integer limit", path: fmt.Sprintf("/api/books/%d/recommendations?engine=all&limit=abc", bookID)},
		{name: "negative limit", path: fmt.Sprintf("/api/books/%d/recommendations?engine=all&limit=-5", bookID)},
		{name: "zero limit", path: fmt.Sprintf("/api/books/%d/recommendations?engine=all&limit=0", bookID)},
	}

	for _, tc := range rejectTests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodGet, tc.path, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}

			var errResp struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &errResp)
			if errResp.Error.Code != http.StatusBadRequest {
				t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
			}
			if errResp.Error.Message == "" {
				t.Fatal("error.message is empty, want validation message")
			}
		})
	}

	t.Run("handler truncates oversize provider response", func(t *testing.T) {
		// Exercise the handler's defence-in-depth clamp: if the engine's
		// clamp were ever removed, the handler would still cap response
		// length at the advertised meta.limit. We stand up a minimal
		// handler + engine + fake provider here (bypassing the full
		// router) because the shared setupTestServer wires a real engine
		// with no way to inject a bespoke fake. The engine-level clamp
		// also has tests in the recommendations package; this one pins
		// the HTTP-boundary behavior so a refactor that drops either
		// layer cannot land undetected.
		engine := recommendations.NewEngine(nil, nil, nil, nil)
		fake := &handlerFakeProvider{
			id: "oversize-fake",
			results: []recommendations.Result{
				{Title: "A", Score: 0.9},
				{Title: "B", Score: 0.8},
				{Title: "C", Score: 0.7},
				{Title: "D", Score: 0.6},
				{Title: "E", Score: 0.5},
			},
		}
		if err := engine.RegisterProvider(fake); err != nil {
			t.Fatalf("RegisterProvider: %v", err)
		}
		_, database := setupTestServer(t)
		ctx := context.Background()
		bookRepo := db.NewBookRepository(database)
		bookID, err := bookRepo.Create(ctx, &models.Book{Title: "Oversize Provider Target"})
		if err != nil {
			t.Fatalf("create book: %v", err)
		}
		bookSvc := services.NewBookService(bookRepo).WithLibraryMemberships(db.NewLibraryMembershipRepository(database))
		svc := services.NewRecommendationService(engine, nil, nil, bookRepo, nil, nil, nil)
		handler := api.NewRecommendationHandler(svc).WithBookService(bookSvc)

		ee := echo.New()
		ee.HTTPErrorHandler = api.ErrorHandler
		ee.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c *echo.Context) error {
				c.Set("auth-principal", &services.AuthPrincipal{
					User:          services.UserView{ID: 1},
					InstanceAdmin: true,
				})
				return next(c)
			}
		})
		ee.GET("/api/books/:id/recommendations", handler.GetRecommendations)

		rec := doRequest(t, ee, http.MethodGet,
			fmt.Sprintf("/api/books/%d/recommendations?engine=oversize-fake&limit=2", bookID), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}

		var resp struct {
			Data []json.RawMessage `json:"data"`
			Meta struct {
				Total  int `json:"total"`
				Limit  int `json:"limit"`
				Offset int `json:"offset"`
			} `json:"meta"`
		}
		parseJSON(t, rec.Body, &resp)

		if len(resp.Data) != 2 {
			t.Fatalf("len(data) = %d, want 2 (handler must clamp to limit)", len(resp.Data))
		}
		if resp.Meta.Limit != 2 {
			t.Fatalf("meta.limit = %d, want 2", resp.Meta.Limit)
		}
		if resp.Meta.Total != 2 {
			t.Fatalf("meta.total = %d, want 2 (consistent with returned slice)", resp.Meta.Total)
		}
	})

	t.Run("oversized limit is clamped to MaxLimit", func(t *testing.T) {
		rec := doRequest(t, e, http.MethodGet,
			fmt.Sprintf("/api/books/%d/recommendations?engine=all&limit=999999", bookID), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}

		var resp struct {
			Data []json.RawMessage `json:"data"`
			Meta struct {
				Total  int `json:"total"`
				Limit  int `json:"limit"`
				Offset int `json:"offset"`
			} `json:"meta"`
		}
		parseJSON(t, rec.Body, &resp)

		// Data length must never exceed MaxLimit (1000) — with no seeded
		// recommendations it will be 0, but the assertion still guards
		// against a future regression that disables the clamp.
		if len(resp.Data) > 1000 {
			t.Fatalf("len(data) = %d, want at most 1000 (MaxLimit)", len(resp.Data))
		}
		if resp.Meta.Limit > 1000 {
			t.Fatalf("meta.limit = %d, want at most 1000 (MaxLimit)", resp.Meta.Limit)
		}
		if resp.Meta.Total != len(resp.Data) {
			t.Fatalf("meta.total = %d, want %d (actual returned count)", resp.Meta.Total, len(resp.Data))
		}
	})
}
