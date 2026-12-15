package api_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/labstack/echo/v5"
)

func TestOPDSRepairsLegacyEPUBCoversOnStartup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := filepath.Join(dir, "media")
	cfg := &config.Config{
		DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: root},
	}
	e, database := setupTestServerWithoutDefaultAuth(t, cfg)
	library := seedBookAuthzLibrary(t, database, "Legacy EPUBs")
	other := seedBookAuthzLibrary(t, database, "Another library")
	reader := seedBookAuthzPrincipal(t, database, "legacy-cover-reader@example.test")
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, other.ID, reader.UserID, models.InvitationRoleReader)
	book := seedBookAuthzBook(t, database, models.Book{Title: "Legacy EPUB", Source: "manual", LibraryID: library.ID})
	issue := func(libraryID int64) map[string]string {
		t.Helper()
		payload := fmt.Sprintf(`{"libraryId":%d,"label":"Legacy cover reader"}`, libraryID)
		rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/opds-credentials", payload, bearer(reader.Token))
		if rec.Code != http.StatusCreated {
			t.Fatalf("issue OPDS credential = %d: %s", rec.Code, rec.Body)
		}
		var issued api.ItemResponse[struct{ Username, Token string }]
		parseJSON(t, rec.Body, &issued)
		return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(issued.Data.Username+":"+issued.Data.Token))}
	}
	read := issue(library.ID)
	unrelated := issue(other.ID)

	contents := opdsCoverFixtureWithComment(t, false, "original")
	extendedContents := opdsWebPCoverFixture(t)
	coverlessContent := privateIntakeEPUB(t)
	const (
		missing   = "00000000-0000-4000-8000-000000000001"
		changed   = "00000000-0000-4000-8000-000000000002"
		covered   = "00000000-0000-4000-8000-000000000003"
		coverless = "00000000-0000-4000-8000-000000000004"
	)
	// The worker reaches both failures before it completes the sentinel rows.
	for _, fixture := range []struct{ id, content string }{
		{missing, contents}, {changed, contents}, {covered, extendedContents}, {coverless, coverlessContent},
	} {
		seedPublishedEPUBFixture(t, database, root, library.ID, book, fixture.id, fixture.content)
	}
	// An older reader finished checking this book without recognizing its WebP.
	if _, err := database.Writer().ExecContext(t.Context(),
		`UPDATE storage_assets SET epub_cover_checked = 1 WHERE id = ?`, covered); err != nil {
		t.Fatal(err)
	}
	object := func(id string) string { return filepath.Join(root, "library-asset-"+id+".epub") }
	if err := os.Rename(object(missing), object(missing)+".unavailable"); err != nil {
		t.Fatal(err)
	}
	// The changed archive retains the same length and valid cover.
	altered := opdsCoverFixtureWithComment(t, false, "modified")
	if altered == contents || len(altered) != len(contents) {
		t.Fatal("expected same-length EPUBs with distinct ZIP comments")
	}
	if err := os.WriteFile(object(changed), []byte(altered), 0o600); err != nil {
		t.Fatal(err)
	}
	editionID := func(id string) int64 {
		t.Helper()
		var edition int64
		if err := database.Reader().QueryRowContext(t.Context(), "SELECT edition_id FROM storage_assets WHERE id = ?", id).Scan(&edition); err != nil {
			t.Fatal(err)
		}
		return edition
	}
	originalEdition := editionID(covered)
	coverURL := func(id string) string { return "/opds/epubs/" + id + "/cover" }
	get := func(path string, auth map[string]string) (int, string) {
		t.Helper()
		rec := doRequestRaw(t, e, http.MethodGet, path, "", "", auth)
		return rec.Code, rec.Body.String()
	}
	if code, _ := get(coverURL(covered), read); code != http.StatusNotFound {
		t.Fatalf("legacy cover before startup repair = %d, want 404", code)
	}
	start := func() func() {
		t.Helper()
		restarted := echo.New()
		restarted.HTTPErrorHandler = api.ErrorHandler
		workers := api.RegisterRoutes(restarted, database, cfg, nil, nil, nil, nil)
		t.Cleanup(workers.StopBackground)
		if err := workers.IdentityCleanup.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		stop := func() {
			t.Helper()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := workers.IdentityCleanup.Stop(ctx); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(stop)
		return stop
	}
	waitFor := func(description string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; {
			if ok() {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("startup repair did not %s", description)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	repo := db.NewUploadSessionRepository(database)
	pending := func() []string {
		t.Helper()
		ids, err := repo.PendingEPUBCoverIDs(t.Context(), "")
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	stop := start()
	waitFor("link the embedded and generated legacy covers in the OPDS feed", func() bool {
		code, feed := get("/opds", read)
		return code == http.StatusOK && strings.Contains(feed, coverURL(covered)) && strings.Contains(feed, coverURL(coverless))
	})
	waitFor("record the coverless result and leave both unavailable copies pending", func() bool {
		ids := pending()
		return len(ids) == 2 && slices.Contains(ids, missing) && slices.Contains(ids, changed)
	})
	stop()
	if code, feed := get("/opds", read); code != http.StatusOK || strings.Contains(feed, coverURL(missing)) || strings.Contains(feed, coverURL(changed)) {
		t.Fatalf("OPDS linked a cover for an unavailable or changed copy: HTTP %d", code)
	}
	if code, feed := get("/opds", unrelated); code != http.StatusOK || strings.Contains(feed, coverURL(covered)) {
		t.Fatalf("other library feed could see the legacy cover: HTTP %d", code)
	}
	if code, _ := get(coverURL(covered), unrelated); code != http.StatusNotFound {
		t.Fatalf("other library could request legacy cover: HTTP %d", code)
	}
	code, cover := get(coverURL(covered), read)
	img, err := jpeg.Decode(strings.NewReader(cover))
	if code != http.StatusOK || err != nil || img.Bounds().Dx() != 16 || img.Bounds().Dy() != 24 {
		t.Fatalf("legacy cover GET = %d, decode error %v", code, err)
	}
	code, cover = get(coverURL(coverless), read)
	if _, err := jpeg.Decode(strings.NewReader(cover)); code != http.StatusOK || err != nil {
		t.Fatalf("generated legacy cover GET = %d, decode error %v", code, err)
	}
	if err := os.Rename(object(missing)+".unavailable", object(missing)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(object(changed), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	stop = start()
	waitFor("repair both restored copies", func() bool {
		code, feed := get("/opds", read)
		return code == http.StatusOK && strings.Contains(feed, coverURL(missing)) && strings.Contains(feed, coverURL(changed))
	})
	stop()
	if ids := pending(); len(ids) != 0 {
		t.Fatalf("completed rows are still eligible on rerun: %v", ids)
	}
	for _, fixture := range []struct{ id, content string }{
		{covered, extendedContents}, {coverless, coverlessContent}, {missing, contents}, {changed, contents},
	} {
		if code, got := get("/opds/epubs/"+fixture.id, read); code != http.StatusOK || got != fixture.content {
			t.Fatalf("legacy EPUB %s download = %d or bytes changed", fixture.id, code)
		}
	}
	if editionID(covered) != originalEdition {
		t.Fatal("cover repair changed the edition attachment")
	}
}
