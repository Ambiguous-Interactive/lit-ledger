package api_test

import (
	"crypto/md5" //#nosec G501 -- KOReader fixtures use the protocol's document and password digests
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/google/uuid"
)

func TestKOReaderResumesOnePublishedEPUBAcrossDevices(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := filepath.Join(dir, "media")
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: root},
	})
	library := seedBookAuthzLibrary(t, database, "Family reading")
	reader := seedBookAuthzPrincipal(t, database, "koreader-reader@example.test")
	other := seedBookAuthzPrincipal(t, database, "koreader-other@example.test")
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, library.ID, other.UserID, models.InvitationRoleReader)
	bookID := seedBookAuthzBook(t, database, models.Book{Title: "An EPUB to resume", Source: "manual", LibraryID: library.ID})
	const credentials = "/api/opds-credentials"
	const kosync = "/opds/kosync"
	const progress = kosync + "/syncs/progress"
	check := func(method, path, body string, headers map[string]string, want int) string {
		t.Helper()
		rec := doRequestRaw(t, e, method, path, body, "", headers)
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec.Body.String()
	}
	type deviceCredential struct{ ID, Username, Token string }
	issue := func(user map[string]string, enabled bool) deviceCredential {
		t.Helper()
		var issued api.ItemResponse[deviceCredential]
		body := fmt.Sprintf(`{"libraryId":%d,"label":"Reader","progressSync":%t}`, library.ID, enabled)
		rec := doRequestWithHeaders(t, e, http.MethodPost, credentials, body, user)
		if rec.Code != http.StatusCreated {
			t.Fatalf("issuing credential returned %d: %s", rec.Code, rec.Body)
		}
		parseJSON(t, rec.Body, &issued)
		return issued.Data
	}
	deviceHeaders := func(credential deviceCredential) map[string]string {
		//#nosec G401 -- KOReader wire protocol requires the MD5 of a random credential
		digest := fmt.Sprintf("%x", md5.Sum([]byte(credential.Token)))
		return map[string]string{"X-Auth-User": credential.Username, "X-Auth-Key": digest, "Content-Type": "application/json"}
	}
	primary := issue(bearer(reader.Token), true)
	secondary := issue(bearer(reader.Token), true)
	peer := issue(bearer(other.Token), true)
	downloadOnly := issue(bearer(reader.Token), false)
	primarySync, secondarySync := deviceHeaders(primary), deviceHeaders(secondary)
	check(http.MethodGet, kosync+"/users/auth", "", primarySync, http.StatusOK)
	check(http.MethodGet, kosync+"/users/auth", "", deviceHeaders(downloadOnly), http.StatusUnauthorized)
	check(http.MethodGet, kosync+"/users/auth", "", nil, http.StatusUnauthorized)

	contents := privateIntakeEPUB(t)
	asset := seedKOReaderEPUB(t, database, root, library.ID, bookID, contents)
	acquire := func(credential deviceCredential, assetID, wantBytes string) {
		t.Helper()
		basic := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.Username+":"+credential.Token))}
		if !strings.Contains(check(http.MethodGet, "/opds", "", basic, http.StatusOK), assetID) {
			t.Fatalf("catalog omitted copy %s", assetID)
		}
		if got := check(http.MethodGet, "/opds/epubs/"+assetID, "", basic, http.StatusOK); got != wantBytes {
			t.Fatalf("acquired bytes differ for %s", assetID)
		}
	}
	acquire(primary, asset, contents)
	acquire(secondary, asset, contents)
	document := koReaderFixtureDigest(contents)
	position := func(document, locator, device string, percentage float64) string {
		return fmt.Sprintf(`{"document":%q,"progress":%q,"percentage":%g,"device":%q,"device_id":%q}`, document, locator, percentage, device, device)
	}
	first := position(document, "/body/DocFragment[1]/body/p[7].3", "first", 0.4)
	backward := position(document, "/body/DocFragment[1]/body/p[2].1", "second", 0.2)
	check(http.MethodPut, progress, first, primarySync, http.StatusOK)
	if response := check(http.MethodGet, progress+"/"+document, "", secondarySync, http.StatusOK); !strings.Contains(response, "p[7].3") {
		t.Fatalf("second device did not receive the first position: %s", response)
	}
	if response := check(http.MethodGet, progress+"/"+document, "", deviceHeaders(peer), http.StatusOK); strings.TrimSpace(response) != "{}" {
		t.Fatalf("another reader received private progress: %s", response)
	}
	check(http.MethodPut, progress, backward, secondarySync, http.StatusOK)
	check(http.MethodPut, progress, first, primarySync, http.StatusOK)
	if response := check(http.MethodGet, progress+"/"+document, "", primarySync, http.StatusOK); !strings.Contains(response, "p[2].1") {
		t.Fatalf("replay replaced an intentional backward movement: %s", response)
	}
	explicit := deviceHeaders(primary)
	explicit["Idempotency-Key"] = uuid.NewString()
	check(http.MethodPut, progress, first, explicit, http.StatusOK)
	check(http.MethodPut, progress, backward, explicit, http.StatusConflict)
	if response := check(http.MethodGet, progress+"/"+document, "", secondarySync, http.StatusOK); !strings.Contains(response, "p[7].3") {
		t.Fatalf("a new explicit update could not return to a previous position: %s", response)
	}
	status := db.NewReadingStatusRepository(database)
	if err := status.Upsert(t.Context(), reader.UserID, &models.ReadingStatus{BookID: bookID, Status: "read"}); err != nil {
		t.Fatal(err)
	}
	newContents := privateIntakeEPUBEdition(t, "c33629ee-8ef2-4434-abab-dd95f4ce6b80", "Alternate chapter")
	newAsset := seedKOReaderEPUB(t, database, root, library.ID, bookID, newContents)
	acquire(secondary, newAsset, newContents)
	if response := check(http.MethodGet, progress+"/"+koReaderFixtureDigest(newContents), "", secondarySync, http.StatusOK); strings.TrimSpace(response) != "{}" {
		t.Fatalf("different edition received an old exact position: %s", response)
	}
	check(http.MethodPut, progress, position(koReaderFixtureDigest(newContents), "/body/DocFragment[1]/body/p[1].0", "second", 0.05), secondarySync, http.StatusOK)
	if retained, err := status.GetByBookID(t.Context(), reader.UserID, bookID); err != nil || retained.Status != "read" {
		t.Fatalf("work-level status changed on a new edition: %+v, %v", retained, err)
	}
	// A known binary alias cannot be reclaimed if an earlier publication was removed.
	if _, err := database.Writer().ExecContext(t.Context(), "DELETE FROM storage_assets WHERE id = ?", asset); err != nil {
		t.Fatal(err)
	}
	duplicate := seedKOReaderEPUB(t, database, root, library.ID, bookID, contents)
	acquire(secondary, duplicate, contents)
	check(http.MethodPut, progress, first, secondarySync, http.StatusNotFound)
	if response := check(http.MethodGet, progress+"/"+document, "", secondarySync, http.StatusOK); strings.TrimSpace(response) != "{}" {
		t.Fatalf("ambiguous binary alias returned a position: %s", response)
	}
	export := check(http.MethodGet, "/api/profile/export", "", bearer(reader.Token), http.StatusOK)
	if !strings.Contains(export, asset) || !strings.Contains(export, "p[7].3") ||
		!strings.Contains(export, newAsset) || !strings.Contains(export, "p[1].0") {
		t.Fatal("the owner could not export both version-specific positions, including the retired copy")
	}
	peerExport := check(http.MethodGet, "/api/profile/export", "", bearer(other.Token), http.StatusOK)
	if !strings.Contains(peerExport, `"koReaderPositions":[]`) {
		t.Fatal("another reader's profile export exposed private positions")
	}

	check(http.MethodDelete, credentials+"?credentialId="+primary.ID, "", bearer(reader.Token), http.StatusNoContent)
	check(http.MethodGet, kosync+"/users/auth", "", primarySync, http.StatusUnauthorized)
	check(http.MethodGet, progress+"/"+document, "", primarySync, http.StatusUnauthorized)
	check(http.MethodPut, progress, first, primarySync, http.StatusUnauthorized)
	revokedBasic := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(primary.Username+":"+primary.Token))}
	check(http.MethodGet, "/opds", "", revokedBasic, http.StatusUnauthorized)
	check(http.MethodGet, "/opds/epubs/"+newAsset, "", revokedBasic, http.StatusUnauthorized)
	erased, err := db.NewUserRepository(database).PurgeAndTombstoneAccountGuardingLastActiveAdmin(t.Context(), reader.UserID, models.Now())
	if err != nil || !erased.Erased {
		t.Fatalf("erasing the reader returned %+v: %v", erased, err)
	}
	if positions, err := status.ExportKOReaderPositions(t.Context(), reader.UserID); err != nil || len(positions) != 0 {
		t.Fatalf("erased account still owns positions: count %d, %v", len(positions), err)
	}
	var receipts int
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM koreader_receipts WHERE user_id = ?", reader.UserID).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("erased account still owns %d receipts: %v", receipts, err)
	}
	check(http.MethodGet, progress+"/"+koReaderFixtureDigest(newContents), "", secondarySync, http.StatusUnauthorized)
}

func seedKOReaderEPUB(t *testing.T, database *db.DB, root string, libraryID, bookID int64, contents string) string {
	t.Helper()
	asset := uuid.NewString()
	seedPublishedEPUBFixture(t, database, root, libraryID, bookID, asset, contents)
	return asset
}

func seedPublishedEPUBFixture(t *testing.T, database *db.DB, root string, libraryID, bookID int64, asset, contents string) {
	t.Helper()
	edition, err := db.NewEditionsRepository(database).Create(t.Context(), &models.Edition{BookID: bookID, Format: "epub", SourceID: "fixture-" + asset})
	if err != nil {
		t.Fatal(err)
	}
	key := "library-asset-" + asset + ".epub"
	if _, err := database.Writer().ExecContext(t.Context(), `INSERT INTO storage_assets
		(id, library_id, edition_id, storage_key, provider, format, content_type, size_bytes, sha256, original_filename, scan_status, created_at, published_at)
		VALUES (?, ?, ?, ?, 'local', 'epub', 'application/epub+zip', ?, ?, '', 'clean', ?, ?)`,
		asset, libraryID, edition, key, len(contents), fmt.Sprintf("%x", sha256.Sum256([]byte(contents))), models.Now(), models.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, key), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func koReaderFixtureDigest(contents string) string {
	sample := contents[:min(len(contents), 2048)]
	if len(contents) > 4096 {
		panic("fixture requires sampling beyond the first two ranges")
	}
	//#nosec G401 -- the digest matches KOReader's wire document identifier
	return fmt.Sprintf("%x", md5.Sum([]byte(sample)))
}
