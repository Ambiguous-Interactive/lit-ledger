package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

type parentScopedRouteCase struct {
	name              string
	method            string
	routePath         string
	requestPath       string
	body              string
	requiresScheduler bool
}

var strictParentScopedRoutes = []parentScopedRouteCase{
	{name: "book relationships", method: http.MethodGet, routePath: "/api/books/:id/relationships", requestPath: "/api/books/999999/relationships"},
	{name: "set book relationships", method: http.MethodPut, routePath: "/api/books/:id/relationships", requestPath: "/api/books/999999/relationships", body: `{"authorIds":[],"categoryIds":[],"tagIds":[]}`},
	{name: "book cover", method: http.MethodGet, routePath: "/api/books/:id/cover", requestPath: "/api/books/999999/cover"},
	{name: "book loans", method: http.MethodGet, routePath: "/api/books/:id/loans", requestPath: "/api/books/999999/loans"},
	{name: "book formats", method: http.MethodGet, routePath: "/api/books/:id/formats", requestPath: "/api/books/999999/formats"},
	{name: "format download", method: http.MethodGet, routePath: "/api/books/:id/formats/:format/download", requestPath: "/api/books/999999/formats/epub/download"},
	{name: "enrich book", method: http.MethodPost, routePath: "/api/books/:id/enrich", requestPath: "/api/books/999999/enrich"},
	{name: "metadata sources", method: http.MethodGet, routePath: "/api/books/:id/metadata-sources", requestPath: "/api/books/999999/metadata-sources"},
	{name: "stored recommendations", method: http.MethodGet, routePath: "/api/books/:id/recommendations", requestPath: "/api/books/999999/recommendations"},
	{name: "live recommendations", method: http.MethodGet, routePath: "/api/books/:id/recommendations", requestPath: "/api/books/999999/recommendations?engine=all"},
	{name: "generate recommendations", method: http.MethodPost, routePath: "/api/books/:id/recommendations", requestPath: "/api/books/999999/recommendations"},
	{name: "similar books", method: http.MethodPost, routePath: "/api/books/:id/similar", requestPath: "/api/books/999999/similar"},
	{name: "embed book", method: http.MethodPost, routePath: "/api/books/:id/embed", requestPath: "/api/books/999999/embed"},
	{name: "enhance book", method: http.MethodPost, routePath: "/api/books/:id/enhance-llm", requestPath: "/api/books/999999/enhance-llm"},
	{name: "discover recommendations", method: http.MethodGet, routePath: "/api/books/:id/discover", requestPath: "/api/books/999999/discover?source=awards"},
	{name: "cached discover recommendations", method: http.MethodGet, routePath: "/api/books/:id/discover/cached", requestPath: "/api/books/999999/discover/cached"},
	{name: "get rating", method: http.MethodGet, routePath: "/api/books/:id/rating", requestPath: "/api/books/999999/rating"},
	{name: "set rating", method: http.MethodPut, routePath: "/api/books/:id/rating", requestPath: "/api/books/999999/rating", body: `{"rating":4}`},
	{name: "delete rating", method: http.MethodDelete, routePath: "/api/books/:id/rating", requestPath: "/api/books/999999/rating"},
	{name: "get review", method: http.MethodGet, routePath: "/api/books/:id/review", requestPath: "/api/books/999999/review"},
	{name: "set review", method: http.MethodPut, routePath: "/api/books/:id/review", requestPath: "/api/books/999999/review", body: `{"reviewText":"missing parent review"}`},
	{name: "delete review", method: http.MethodDelete, routePath: "/api/books/:id/review", requestPath: "/api/books/999999/review"},
	{name: "get reading status", method: http.MethodGet, routePath: "/api/books/:id/reading-status", requestPath: "/api/books/999999/reading-status"},
	{name: "set reading status", method: http.MethodPut, routePath: "/api/books/:id/reading-status", requestPath: "/api/books/999999/reading-status", body: `{"status":"reading"}`},
	{name: "delete reading status", method: http.MethodDelete, routePath: "/api/books/:id/reading-status", requestPath: "/api/books/999999/reading-status"},
	{name: "get reading progress", method: http.MethodGet, routePath: "/api/books/:id/progress", requestPath: "/api/books/999999/progress"},
	{name: "set reading progress", method: http.MethodPut, routePath: "/api/books/:id/progress", requestPath: "/api/books/999999/progress", body: `{"percentage":0.5}`},
	{name: "delete reading progress", method: http.MethodDelete, routePath: "/api/books/:id/progress", requestPath: "/api/books/999999/progress"},
	{name: "recommend to contact", method: http.MethodPost, routePath: "/api/books/:id/recommend", requestPath: "/api/books/999999/recommend", body: `{"contactId":1}`},
	{name: "book report", method: http.MethodPost, routePath: "/api/books/:id/report", requestPath: "/api/books/999999/report", body: `{"reason":"parent scope probe"}`},
	{name: "book personal recommendations", method: http.MethodGet, routePath: "/api/books/:id/personal-recommendations", requestPath: "/api/books/999999/personal-recommendations"},
	{name: "contact loans", method: http.MethodGet, routePath: "/api/contacts/:id/loans", requestPath: "/api/contacts/999999/loans"},
	{name: "contact personal recommendations", method: http.MethodGet, routePath: "/api/contacts/:id/personal-recommendations", requestPath: "/api/contacts/999999/personal-recommendations"},
	{name: "trigger calibre sync", method: http.MethodPost, routePath: "/api/calibre/libraries/:id/sync", requestPath: "/api/calibre/libraries/999999/sync"},
	{name: "calibre sync history", method: http.MethodGet, routePath: "/api/calibre/libraries/:id/sync/history", requestPath: "/api/calibre/libraries/999999/sync/history"},
	{name: "calibre schedules", method: http.MethodGet, routePath: "/api/calibre/libraries/:libraryId/schedules", requestPath: "/api/calibre/libraries/999999/schedules", requiresScheduler: true},
	{name: "create calibre schedule", method: http.MethodPost, routePath: "/api/calibre/libraries/:libraryId/schedules", requestPath: "/api/calibre/libraries/999999/schedules", body: `{"kind":"sync","intervalSeconds":3600,"enabled":true}`, requiresScheduler: true},
	{name: "update calibre schedule", method: http.MethodPut, routePath: "/api/calibre/libraries/:libraryId/schedules/:kind", requestPath: "/api/calibre/libraries/999999/schedules/sync", body: `{"intervalSeconds":3600,"enabled":true}`, requiresScheduler: true},
	{name: "delete calibre schedule", method: http.MethodDelete, routePath: "/api/calibre/libraries/:libraryId/schedules/:id", requestPath: "/api/calibre/libraries/999999/schedules/1", requiresScheduler: true},
	{name: "calibre book presence", method: http.MethodGet, routePath: "/api/calibre/books/:bookId/presence", requestPath: "/api/calibre/books/999999/presence"},
	{name: "calibre book versions", method: http.MethodGet, routePath: "/api/calibre/books/:bookId/versions", requestPath: "/api/calibre/books/999999/versions"},
}

var projectionParentScopedRoutes = []parentScopedRouteCase{}

func TestRegisteredParentScopedRoutesAreClassified(t *testing.T) {
	t.Parallel()

	defaultServer, _ := setupTestServer(t)
	schedulerServer, _ := setupTestServerWithScheduler(t)
	classified := map[string]struct{}{}
	for _, tc := range strictParentScopedRoutes {
		classified[parentScopedRouteKey(tc.method, tc.routePath)] = struct{}{}
	}
	for _, tc := range projectionParentScopedRoutes {
		classified[parentScopedRouteKey(tc.method, tc.routePath)] = struct{}{}
	}

	missingSet := map[string]struct{}{}
	for _, e := range []*echo.Echo{defaultServer, schedulerServer} {
		for _, route := range e.Router().Routes() {
			if !isParentScopedChildRoute(route.Path) {
				continue
			}
			key := parentScopedRouteKey(route.Method, route.Path)
			if _, ok := classified[key]; !ok {
				missingSet[key] = struct{}{}
			}
		}
	}
	missing := make([]string, 0, len(missingSet))
	for key := range missingSet {
		missing = append(missing, key)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("parent-scoped child routes missing explicit strict/projection classification: %s", strings.Join(missing, ", "))
	}
}

func TestParentScopedRoutesRejectMissingParents(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	schedulerE, _ := setupTestServerWithScheduler(t)

	for _, tt := range strictParentScopedRoutes {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			target := e
			if tt.requiresScheduler {
				target = schedulerE
			}
			rec := doRequest(t, target, tt.method, tt.requestPath, tt.body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s status = %d, want 404. body=%s", tt.requestPath, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestProjectionParentScopedRoutesAllowMissingParents(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	for _, tt := range projectionParentScopedRoutes {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := doRequest(t, e, tt.method, tt.requestPath, tt.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status = %d, want 200 projection response. body=%s", tt.requestPath, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestParentScopedRoutesAllowExistingParentsWithNoChildren(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	bookID, err := db.NewBookRepository(database).Create(ctx, &models.Book{Title: "Parent Scope Empty Child Book"})
	if err != nil {
		t.Fatalf("create book: %v", err)
	}
	contactID, err := db.NewContactRepository(database).Create(ctx, &models.Contact{Name: "Parent Scope Empty Child Contact"})
	if err != nil {
		t.Fatalf("create contact: %v", err)
	}
	calibreLibraryID := seedScheduleLibrary(t, database, "parent-scope-sync-history")

	listPaths := []string{
		fmt.Sprintf("/api/books/%d/loans", bookID),
		fmt.Sprintf("/api/contacts/%d/loans", contactID),
		fmt.Sprintf("/api/books/%d/formats", bookID),
		fmt.Sprintf("/api/books/%d/metadata-sources", bookID),
		fmt.Sprintf("/api/books/%d/discover/cached", bookID),
		fmt.Sprintf("/api/books/%d/personal-recommendations", bookID),
		fmt.Sprintf("/api/contacts/%d/personal-recommendations", contactID),
		fmt.Sprintf("/api/calibre/libraries/%d/sync/history", calibreLibraryID),
	}
	for _, path := range listPaths {
		path := path
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			rec := doRequest(t, e, http.MethodGet, path, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
			}
			assertEmptyJSONDataArray(t, rec.Body.String())
		})
	}

	t.Run("stored recommendations", func(t *testing.T) {
		t.Parallel()

		path := fmt.Sprintf("/api/books/%d/recommendations", bookID)
		rec := doRequest(t, e, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
		}
		assertEmptyJSONDataArray(t, rec.Body.String())
	})

	t.Run("book relationships", func(t *testing.T) {
		t.Parallel()

		path := fmt.Sprintf("/api/books/%d/relationships", bookID)
		rec := doRequest(t, e, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
		}

		var resp struct {
			Authors     []json.RawMessage `json:"authors"`
			CategoryIDs []int64           `json:"categoryIds"`
			TagIDs      []int64           `json:"tagIds"`
		}
		parseJSON(t, rec.Body, &resp)
		if resp.Authors == nil || resp.CategoryIDs == nil || resp.TagIDs == nil {
			t.Fatalf("relationship arrays must be non-null. body=%s", rec.Body.String())
		}
		if len(resp.Authors) != 0 || len(resp.CategoryIDs) != 0 || len(resp.TagIDs) != 0 {
			t.Fatalf("relationship arrays = authors:%d categories:%d tags:%d, want all empty. body=%s",
				len(resp.Authors), len(resp.CategoryIDs), len(resp.TagIDs), rec.Body.String())
		}
	})

	t.Run("calibre schedules", func(t *testing.T) {
		t.Parallel()

		schedulerE, schedulerDB := setupTestServerWithScheduler(t)
		libID := seedScheduleLibrary(t, schedulerDB, "parent-scope-schedules-empty")
		path := fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID)
		rec := doRequest(t, schedulerE, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
		}
		assertEmptyJSONDataArray(t, rec.Body.String())
	})
}

func assertEmptyJSONDataArray(t *testing.T, body string) {
	t.Helper()

	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatalf("decode body: %v body=%s", err, body)
	}
	data, ok := raw["data"]
	if !ok {
		t.Fatalf("body missing data key: %s", body)
	}
	if got := strings.TrimSpace(string(data)); got != "[]" {
		t.Fatalf("data = %s, want []", got)
	}
}

func isParentScopedChildRoute(path string) bool {
	return strings.HasPrefix(path, "/api/books/:id/") ||
		strings.HasPrefix(path, "/api/contacts/:id/") ||
		strings.HasPrefix(path, "/api/calibre/books/:bookId/") ||
		strings.HasPrefix(path, "/api/calibre/libraries/:id/") ||
		strings.HasPrefix(path, "/api/calibre/libraries/:libraryId/")
}

func parentScopedRouteKey(method, path string) string {
	return method + " " + path
}
