package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// TestRecommendationsEngineBranchRejectsOffset pins the Copilot-flagged
// fix: `GET /api/books/:id/recommendations?engine=<id>` now returns
// 400 when the client supplies a non-zero offset, because the engine
// branch does not paginate by offset and silently dropping the param
// while emitting Meta.Offset=0 lies about what the server did.
//
//   - offset=0 and absent offset are still accepted (offset=0 is the
//     documented default and what every response in this branch
//     reports).
//   - offset=5 returns 400 with field=offset.
//
// limit handling is unchanged — the engine branch still validates
// `limit` strictly via its existing path.
func TestRecommendationsEngineBranchRejectsOffset(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	ctx := context.Background()

	bookRepo := db.NewBookRepository(database)
	bookID, err := bookRepo.Create(ctx, &models.Book{Title: "Offset Rejection Target"})
	if err != nil {
		t.Fatalf("BookRepository.Create() returned unexpected error: %v", err)
	}

	t.Run("non-zero offset returns 400", func(t *testing.T) {
		t.Parallel()
		rec := doRequest(t, e, http.MethodGet,
			fmt.Sprintf("/api/books/%d/recommendations?engine=all&offset=5", bookID), "")
		assertPaginationRejectResponse(t, rec, "offset")
	})

	t.Run("offset=0 is accepted", func(t *testing.T) {
		t.Parallel()
		rec := doRequest(t, e, http.MethodGet,
			fmt.Sprintf("/api/books/%d/recommendations?engine=all&offset=0", bookID), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("engine branch without offset still works", func(t *testing.T) {
		t.Parallel()
		rec := doRequest(t, e, http.MethodGet,
			fmt.Sprintf("/api/books/%d/recommendations?engine=all", bookID), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("malformed offset returns 400", func(t *testing.T) {
		t.Parallel()
		rec := doRequest(t, e, http.MethodGet,
			fmt.Sprintf("/api/books/%d/recommendations?engine=all&offset=abc", bookID), "")
		assertPaginationRejectResponse(t, rec, "offset")
	})
}

// TestUnpaginatedListEndpointsRejectOffsetAndLimit covers a
// representative slice of the fully-unpaginated handlers fixed in this
// change. Each endpoint must:
//
//   - return 200 on the default call (no offset/limit)
//   - return 400 when the client supplies ?offset=5
//   - return 400 when the client supplies ?limit=5
//
// These three endpoints exercise the common patterns: a
// path-parameter-free list (/api/categories, /api/tags) and a
// registry-style list (/api/recommendations/providers).
func TestUnpaginatedListEndpointsRejectOffsetAndLimit(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	endpoints := []struct {
		name string
		path string
	}{
		{name: "categories.List", path: "/api/categories"},
		{name: "tags.List", path: "/api/tags"},
		{name: "recommendations.ListProviders", path: "/api/recommendations/providers"},
	}

	for _, ep := range endpoints {
		ep := ep
		t.Run(ep.name, func(t *testing.T) {
			t.Parallel()

			t.Run("no params returns 200", func(t *testing.T) {
				t.Parallel()
				rec := doRequest(t, e, http.MethodGet, ep.path, "")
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
				if resp.Meta.Offset != 0 {
					t.Fatalf("meta.offset = %d, want 0 for unpaginated endpoint", resp.Meta.Offset)
				}
				if resp.Meta.Limit != len(resp.Data) {
					t.Fatalf("meta.limit = %d, want len(data)=%d", resp.Meta.Limit, len(resp.Data))
				}
				if resp.Meta.Total != len(resp.Data) {
					t.Fatalf("meta.total = %d, want len(data)=%d", resp.Meta.Total, len(resp.Data))
				}
			})

			t.Run("offset=5 returns 400", func(t *testing.T) {
				t.Parallel()
				rec := doRequest(t, e, http.MethodGet, ep.path+"?offset=5", "")
				assertPaginationRejectResponse(t, rec, "offset")
			})

			t.Run("limit=5 returns 400", func(t *testing.T) {
				t.Parallel()
				rec := doRequest(t, e, http.MethodGet, ep.path+"?limit=5", "")
				assertPaginationRejectResponse(t, rec, "limit")
			})

			t.Run("offset=0 is accepted", func(t *testing.T) {
				t.Parallel()
				rec := doRequest(t, e, http.MethodGet, ep.path+"?offset=0", "")
				if rec.Code != http.StatusOK {
					t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
				}
			})
		})
	}
}

// TestPathParamUnpaginatedListEndpointsParseIDBeforeReject pins the
// relative order of `parseID` (path-id validation) and the
// pagination-reject guard in handlers that carry a path parameter.
// parseID runs first, so an invalid path id wins over an invalid
// pagination param: the handler returns 400 on the id field, NOT on
// offset/limit.
//
// The tests cover two representative shapes:
//
//   - GET /api/books/:id/formats — BookHandler.ListFormats, which
//     short-circuits to an empty list when no Calibre library is
//     configured (the case in this test harness) so a valid id with no
//     pagination returns 200 with an empty data array rather than 404.
//   - GET /api/calibre/libraries/:libraryId/schedules —
//     CalibreScheduleHandler.ListSchedules, which requires a scheduler
//     to be threaded in at RegisterRoutes time. The default
//     setupTestServer passes scheduler=nil, so this endpoint is only
//     reachable through setupTestServerWithScheduler (a superset of
//     the default harness).
func TestPathParamUnpaginatedListEndpointsParseIDBeforeReject(t *testing.T) {
	t.Parallel()

	t.Run("books.ListFormats", func(t *testing.T) {
		t.Parallel()
		e, database := setupTestServer(t)
		ctx := context.Background()

		bookRepo := db.NewBookRepository(database)
		bookID, err := bookRepo.Create(ctx, &models.Book{Title: "ListFormats Target"})
		if err != nil {
			t.Fatalf("BookRepository.Create: %v", err)
		}

		t.Run("invalid path id without pagination returns 400 on id", func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet, "/api/books/not-an-int/formats", "")
			assertPaginationRejectResponse(t, rec, "id")
		})

		t.Run("invalid path id plus offset param still returns 400 on id", func(t *testing.T) {
			t.Parallel()
			// Pin parseID-before-reject ordering: the handler must
			// surface the id violation, not the offset violation, so
			// the client sees the actionable error (fix the path)
			// rather than chasing a pagination message that only
			// appears after the path is fixable.
			rec := doRequest(t, e, http.MethodGet, "/api/books/not-an-int/formats?offset=5", "")
			assertPaginationRejectResponse(t, rec, "id")
		})

		t.Run("valid path id plus offset=5 returns 400 on offset", func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet,
				fmt.Sprintf("/api/books/%d/formats?offset=5", bookID), "")
			assertPaginationRejectResponse(t, rec, "offset")
		})

		t.Run("valid path id plus limit=5 returns 400 on limit", func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet,
				fmt.Sprintf("/api/books/%d/formats?limit=5", bookID), "")
			assertPaginationRejectResponse(t, rec, "limit")
		})

		t.Run("valid path id without pagination returns 200", func(t *testing.T) {
			t.Parallel()
			// No Calibre library is configured in the test harness, so
			// the handler short-circuits to an empty list. 200 with an
			// empty data array is the documented behavior.
			rec := doRequest(t, e, http.MethodGet,
				fmt.Sprintf("/api/books/%d/formats", bookID), "")
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	})

	t.Run("calibre_schedule.ListSchedules", func(t *testing.T) {
		t.Parallel()
		e, database := setupTestServerWithScheduler(t)
		libID := seedScheduleLibrary(t, database, "pagination-reject")

		t.Run("invalid libraryId without pagination returns 400 on libraryId", func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet, "/api/calibre/libraries/not-an-int/schedules", "")
			assertPaginationRejectResponse(t, rec, "libraryId")
		})

		t.Run("invalid libraryId plus offset param still returns 400 on libraryId", func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet, "/api/calibre/libraries/not-an-int/schedules?offset=5", "")
			assertPaginationRejectResponse(t, rec, "libraryId")
		})

		t.Run("valid libraryId plus offset=5 returns 400 on offset", func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet,
				fmt.Sprintf("/api/calibre/libraries/%d/schedules?offset=5", libID), "")
			assertPaginationRejectResponse(t, rec, "offset")
		})

		t.Run("valid libraryId plus limit=5 returns 400 on limit", func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet,
				fmt.Sprintf("/api/calibre/libraries/%d/schedules?limit=5", libID), "")
			assertPaginationRejectResponse(t, rec, "limit")
		})

		t.Run("valid libraryId without pagination returns 200", func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet,
				fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), "")
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	})
}

// assertPaginationRejectResponse asserts the response was a 400 with a
// structured ValidationError whose serialized Message (the wire shape
// is "field: message") contains the expected field name.
//
// The wire response is ErrorResponse { error: { code, message } } where
// Message is the ValidationError.Error() string — "<field>: <msg>".
// See internal/services/validation.go for the serialization contract
// and internal/api/errors_test.go for the "x: m" substring the test
// harness already depends on. The wire payload does not carry a
// separate `field` JSON key; the field is embedded in `message` as a
// `"<field>: …"` prefix, so every subtest pins the prefix here.
func assertPaginationRejectResponse(t *testing.T, rec *httptest.ResponseRecorder, wantField string) {
	t.Helper()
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
	// ValidationError.Error() is "<field>: <message>". Pin the prefix
	// so a reordering of the message format breaks this test loudly
	// rather than silently dropping the field hint.
	wantPrefix := wantField + ":"
	if !strings.HasPrefix(errResp.Error.Message, wantPrefix) {
		t.Fatalf("error.message = %q, want prefix %q", errResp.Error.Message, wantPrefix)
	}
}
