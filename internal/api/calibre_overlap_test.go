package api_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// seedCalibreLibrary inserts a Calibre library row via the repository and
// returns its ID. Tests that exercise overlap/presence endpoints need real
// libraries because calibre_book_presence has a foreign key on library_id.
func seedCalibreLibrary(t *testing.T, ctx context.Context, repo *db.CalibreRepository, name string) int64 {
	t.Helper()
	lib := &models.CalibreLibrary{
		Name:        name,
		LibraryPath: "/tmp/overlap-test-" + name,
		IsActive:    true,
	}
	id, err := repo.CreateLibrary(ctx, lib)
	if err != nil {
		t.Fatalf("seed library %s: %v", name, err)
	}
	return id
}

// seedCalibreBook inserts a minimal books row so presence.book_id FK resolves.
func seedCalibreBook(t *testing.T, ctx context.Context, database *db.DB, id int64, title string) {
	t.Helper()
	now := int64(1_700_000_000_000)
	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		id, title, now, now,
	); err != nil {
		t.Fatalf("seed book %d: %v", id, err)
	}
}

type calibreAuthzPrincipal struct {
	UserID int64
	Token  string
}

func seedCalibreAuthzPrincipal(t *testing.T, database *db.DB, email string) calibreAuthzPrincipal {
	t.Helper()
	ctx := context.Background()
	user := &models.User{
		DisplayName: "Calibre Authz " + email,
		Email:       email,
		Status:      models.UserStatusActive,
	}
	userID, err := db.NewUserRepository(database).Create(ctx, user)
	if err != nil {
		t.Fatalf("creating calibre authz user %q: %v", email, err)
	}
	token := "calibre-authz-session-token-" + email
	tokenHash, err := models.HashSessionToken(token)
	if err != nil {
		t.Fatalf("HashSessionToken(%q): %v", email, err)
	}
	if _, err := db.NewSessionRepository(database).Create(ctx, &models.Session{
		TokenHash: tokenHash,
		UserID:    userID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating calibre authz session %q: %v", email, err)
	}
	return calibreAuthzPrincipal{UserID: userID, Token: token}
}

func calibreAuthHeaders(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func seedCalibreOwnerLibrary(t *testing.T, database *db.DB, name string) int64 {
	t.Helper()
	library := &models.Library{Name: name}
	if _, err := db.NewLibraryRepository(database).Create(context.Background(), library); err != nil {
		t.Fatalf("creating owner library %q: %v", name, err)
	}
	return library.ID
}

func seedCalibreMembership(t *testing.T, database *db.DB, libraryID, userID int64, role string) {
	t.Helper()
	if err := db.NewLibraryMembershipRepository(database).Upsert(context.Background(), &models.LibraryMembership{
		LibraryID: libraryID,
		UserID:    userID,
		Role:      role,
	}); err != nil {
		t.Fatalf("upserting calibre membership library=%d user=%d role=%q: %v", libraryID, userID, role, err)
	}
}

func seedCalibreOwnedBook(t *testing.T, database *db.DB, libraryID int64, title string) int64 {
	t.Helper()
	id, err := db.NewBookRepository(database).Create(context.Background(), &models.Book{
		LibraryID: libraryID,
		Title:     title,
	})
	if err != nil {
		t.Fatalf("creating owned calibre book %q: %v", title, err)
	}
	return id
}

// seedCalibreSyncLog inserts a completed sync_log row with the given
// started_at so tests can write presence rows with deterministic
// observed_at values.
func seedCalibreSyncLog(
	t *testing.T, ctx context.Context, repo *db.CalibreRepository,
	libraryID int64, startedAtMs int64,
) int64 {
	t.Helper()
	started := models.FromUnixMilli(startedAtMs)
	log := &models.CalibreSyncLog{
		LibraryID:   libraryID,
		Status:      "completed",
		StartedAt:   started,
		CompletedAt: &started,
	}
	id, err := repo.CreateSyncLog(ctx, log)
	if err != nil {
		t.Fatalf("seed sync log library=%d: %v", libraryID, err)
	}
	return id
}

// seedCalibrePresence inserts a presence row linking a (library, calibre
// book, book) triple at observedAtMs.
func seedCalibrePresence(
	t *testing.T, ctx context.Context, repo *db.CalibreRepository,
	syncLogID, libraryID, calibreBookID, bookID int64,
	hash *string, observedAtMs int64,
) {
	t.Helper()
	var bID *int64
	if bookID != 0 {
		b := bookID
		bID = &b
	}
	p := &models.CalibreBookPresence{
		SyncLogID:     syncLogID,
		LibraryID:     libraryID,
		CalibreBookID: calibreBookID,
		BookID:        bID,
		FileHash:      hash,
		ObservedAt:    models.FromUnixMilli(observedAtMs),
	}
	if err := repo.CreateBookPresence(ctx, p); err != nil {
		t.Fatalf("seed presence library=%d calibre_book=%d: %v", libraryID, calibreBookID, err)
	}
}

func TestCalibreOverlapEmpty(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/calibre/overlap", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []models.CalibreOverlapRow `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &resp)
	if len(resp.Data) != 0 {
		t.Fatalf("expected empty data, got %d rows", len(resp.Data))
	}
	if resp.Meta.Total != 0 {
		t.Fatalf("meta.total = %d, want 0", resp.Meta.Total)
	}
	if resp.Meta.Offset != 0 {
		t.Fatalf("meta.offset = %d, want 0", resp.Meta.Offset)
	}
}

func TestCalibreOverlapReturnsSharedBooks(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()
	repo := db.NewCalibreRepository(database)

	libA := seedCalibreLibrary(t, ctx, repo, "overlap-api-a")
	libB := seedCalibreLibrary(t, ctx, repo, "overlap-api-b")
	syncA := seedCalibreSyncLog(t, ctx, repo, libA, 1_700_000_000_000)
	syncB := seedCalibreSyncLog(t, ctx, repo, libB, 1_700_000_000_000)

	seedCalibreBook(t, ctx, database, 1, "Shared Book")
	seedCalibrePresence(t, ctx, repo, syncA, libA, 100, 1, nil, 1_700_000_001_000)
	seedCalibrePresence(t, ctx, repo, syncB, libB, 200, 1, nil, 1_700_000_002_000)

	rec := doRequest(t, e, http.MethodGet, "/api/calibre/overlap", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []models.CalibreOverlapRow `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &resp)
	if len(resp.Data) != 1 {
		t.Fatalf("expected 1 overlap row, got %d", len(resp.Data))
	}
	if resp.Data[0].BookID != 1 {
		t.Fatalf("bookId = %d, want 1", resp.Data[0].BookID)
	}
	if len(resp.Data[0].LibraryIDs) != 2 {
		t.Fatalf("libraryIds length = %d, want 2", len(resp.Data[0].LibraryIDs))
	}
	// Repo sorts LibraryIDs ascending; verify the contract flows through the API.
	if resp.Data[0].LibraryIDs[0] >= resp.Data[0].LibraryIDs[1] {
		t.Fatalf("libraryIds not sorted ascending: %v", resp.Data[0].LibraryIDs)
	}
	if resp.Meta.Total != 1 {
		t.Fatalf("meta.total = %d, want 1", resp.Meta.Total)
	}
}

func TestCalibreBookPresenceInvalidBookID(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/calibre/books/not-a-number/presence", "")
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
	if !strings.Contains(errResp.Error.Message, "bookId") {
		t.Fatalf("error.message = %q, want bookId validation error", errResp.Error.Message)
	}
}

func TestCalibreBookPresenceAndVersionsRequireAuthentication(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(t.TempDir(), "calibre-overlap-auth.db"),
		DataDir: t.TempDir(),
	})

	for _, path := range []string{
		"/api/calibre/books/1/presence",
		"/api/calibre/books/1/versions",
	} {
		path := path
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			rec := doRequestRaw(t, e, http.MethodGet, path, "", "", nil)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s status = %d, want 401. body=%s", path, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestCalibreBookPresenceUnknownBookIDReturnsNotFound(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/calibre/books/9999/presence", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCalibreBookPresenceAndVersionsRequireVisibleBook(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()
	repo := db.NewCalibreRepository(database)

	visibleLibraryID := seedCalibreOwnerLibrary(t, database, "Calibre Visible Owner")
	hiddenLibraryID := seedCalibreOwnerLibrary(t, database, "Calibre Hidden Owner")
	reader := seedCalibreAuthzPrincipal(t, database, "calibre-reader@example.test")
	revoked := seedCalibreAuthzPrincipal(t, database, "calibre-revoked@example.test")
	noMember := seedCalibreAuthzPrincipal(t, database, "calibre-nomember@example.test")
	seedCalibreMembership(t, database, visibleLibraryID, reader.UserID, models.InvitationRoleReader)
	seedCalibreMembership(t, database, visibleLibraryID, revoked.UserID, models.InvitationRoleRevoked)

	visibleBookID := seedCalibreOwnedBook(t, database, visibleLibraryID, "Visible Calibre Timeline")
	hiddenBookID := seedCalibreOwnedBook(t, database, hiddenLibraryID, "Hidden Calibre Timeline")

	calibreLibraryID := seedCalibreLibrary(t, ctx, repo, "presence-authz-api")
	syncLogID := seedCalibreSyncLog(t, ctx, repo, calibreLibraryID, 1_700_000_000_000)
	hash := strings.Repeat("c", 64)
	seedCalibrePresence(t, ctx, repo, syncLogID, calibreLibraryID, 11, visibleBookID, &hash, 1_700_000_001_000)
	seedCalibrePresence(t, ctx, repo, syncLogID, calibreLibraryID, 12, hiddenBookID, &hash, 1_700_000_002_000)

	for _, path := range []string{
		fmt.Sprintf("/api/calibre/books/%d/presence", visibleBookID),
		fmt.Sprintf("/api/calibre/books/%d/versions", visibleBookID),
	} {
		rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", calibreAuthHeaders(reader.Token))
		if rec.Code != http.StatusOK {
			t.Fatalf("visible reader %s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
		}
	}

	for _, tc := range []struct {
		name   string
		token  string
		bookID int64
	}{
		{name: "non-member", token: noMember.Token, bookID: visibleBookID},
		{name: "revoked-member", token: revoked.Token, bookID: visibleBookID},
		{name: "other-library-reader", token: reader.Token, bookID: hiddenBookID},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			for _, path := range []string{
				fmt.Sprintf("/api/calibre/books/%d/presence", tc.bookID),
				fmt.Sprintf("/api/calibre/books/%d/versions", tc.bookID),
			} {
				rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", calibreAuthHeaders(tc.token))
				if rec.Code != http.StatusNotFound {
					t.Fatalf("%s %s status = %d, want 404. body=%s", tc.name, path, rec.Code, rec.Body.String())
				}
			}
		})
	}

	for _, path := range []string{
		fmt.Sprintf("/api/calibre/books/%d/presence", hiddenBookID),
		fmt.Sprintf("/api/calibre/books/%d/versions", hiddenBookID),
	} {
		rec := doRequest(t, e, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("instance admin %s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestCalibreBookPresenceReturnsObservations(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()
	repo := db.NewCalibreRepository(database)

	libA := seedCalibreLibrary(t, ctx, repo, "presence-api-a")
	libB := seedCalibreLibrary(t, ctx, repo, "presence-api-b")
	syncA := seedCalibreSyncLog(t, ctx, repo, libA, 1_700_000_000_000)
	syncB := seedCalibreSyncLog(t, ctx, repo, libB, 1_700_000_000_000)

	seedCalibreBook(t, ctx, database, 42, "Shared Book")
	seedCalibrePresence(t, ctx, repo, syncA, libA, 1, 42, nil, 1_700_000_001_000)
	seedCalibrePresence(t, ctx, repo, syncB, libB, 2, 42, nil, 1_700_000_002_000)

	rec := doRequest(t, e, http.MethodGet, "/api/calibre/books/42/presence", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data struct {
			BookID       int64                         `json:"bookId"`
			Observations []models.CalibreBookPresence  `json:"observations"`
			Tombstones   []models.CalibreBookTombstone `json:"tombstones"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.BookID != 42 {
		t.Fatalf("bookId = %d, want 42", resp.Data.BookID)
	}
	if len(resp.Data.Observations) != 2 {
		t.Fatalf("observations length = %d, want 2", len(resp.Data.Observations))
	}
	// Observations are sorted by observed_at ASC by the repo.
	if !resp.Data.Observations[0].ObservedAt.Time.Before(resp.Data.Observations[1].ObservedAt.Time) {
		t.Fatalf("observations not sorted ascending: %v", resp.Data.Observations)
	}
}

func TestCalibreBookVersionsReturnsListResponse(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()
	repo := db.NewCalibreRepository(database)

	libA := seedCalibreLibrary(t, ctx, repo, "versions-api-a")
	libB := seedCalibreLibrary(t, ctx, repo, "versions-api-b")
	syncA := seedCalibreSyncLog(t, ctx, repo, libA, 1_700_000_000_000)
	syncB := seedCalibreSyncLog(t, ctx, repo, libB, 1_700_000_000_000)

	seedCalibreBook(t, ctx, database, 7, "Multi-version")
	hashA := strings.Repeat("a", 64)
	hashB := strings.Repeat("b", 64)
	seedCalibrePresence(t, ctx, repo, syncA, libA, 1, 7, &hashA, 1_700_000_001_000)
	seedCalibrePresence(t, ctx, repo, syncB, libB, 2, 7, &hashB, 1_700_000_002_000)

	rec := doRequest(t, e, http.MethodGet, "/api/calibre/books/7/versions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []models.BookVersion `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &resp)
	if len(resp.Data) != 2 {
		t.Fatalf("versions length = %d, want 2", len(resp.Data))
	}
	if resp.Meta.Total != 2 {
		t.Fatalf("meta.total = %d, want 2", resp.Meta.Total)
	}
	seenHashes := map[string]bool{}
	for _, v := range resp.Data {
		seenHashes[v.Hash] = true
	}
	if !seenHashes[hashA] || !seenHashes[hashB] {
		t.Fatalf("missing seeded hashes: got %v", seenHashes)
	}
}

func TestCalibreBookVersionsUnknownBookIDReturnsNotFound(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/calibre/books/%d/versions", 424242), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestBookPresenceTimelineDTOMatchesService is a compile-time-adjacent guard
// against DTO drift: api.BookPresenceTimelineDTO is a field-for-field
// projection of services.BookPresenceTimeline. If a future commit adds a
// field to the service type without mirroring it on the DTO, the on-the-wire
// JSON would silently drop data. Asserting NumField() equality catches that
// at test time without needing a stale hand-maintained list of field names.
func TestBookPresenceTimelineDTOMatchesService(t *testing.T) {
	t.Parallel()

	dtoType := reflect.TypeOf(api.BookPresenceTimelineDTO{})
	svcType := reflect.TypeOf(services.BookPresenceTimeline{})
	if dtoType.NumField() != svcType.NumField() {
		t.Fatalf("BookPresenceTimelineDTO has %d fields, services.BookPresenceTimeline has %d; add the missing field to the DTO",
			dtoType.NumField(), svcType.NumField())
	}
}
