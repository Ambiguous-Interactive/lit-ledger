package api_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

func TestSQLiteRecoveryOfPublishedLocalEPUB(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	source := t.TempDir()
	media := filepath.Join(source, "media")
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath: filepath.Join(source, "lit-ledger.db"), DataDir: source,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: media},
	})
	library := seedBookAuthzLibrary(t, database, "Recovery library")
	other := seedBookAuthzLibrary(t, database, "Unrelated library")
	uploader := seedBookAuthzPrincipal(t, database, "recovery-uploader@example.test")
	reader := seedBookAuthzPrincipal(t, database, "recovery-reader@example.test")
	outsider := seedBookAuthzPrincipal(t, database, "recovery-outsider@example.test")
	operator := seedBookAuthzPrincipal(t, database, "recovery-operator@example.test")
	if _, err := database.Writer().ExecContext(ctx,
		"INSERT INTO instance_admins (user_id, granted_at) VALUES (?, ?)", operator.UserID, models.Now()); err != nil {
		t.Fatal(err)
	}
	seedBookAuthzMembership(t, database, library.ID, uploader.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, other.ID, outsider.UserID, models.InvitationRoleReader)
	book := seedBookAuthzBook(t, database, models.Book{Title: "Recovered EPUB", Source: "manual", LibraryID: library.ID})
	const upload = "ef07cd66-d323-4fdb-bdde-e0f47927da43"
	scope := fmt.Sprintf("?libraryId=%d&uploadId=%s", library.ID, upload)
	content := privateIntakeEPUB(t)

	request := func(method, path, body, actor string, status int) *bytes.Buffer {
		t.Helper()
		headers := bearer(actor)
		if path == "/api/upload-session-content"+scope {
			headers["Content-Type"] = "application/octet-stream"
		}
		rec := doRequestRaw(t, e, method, path, body, "", headers)
		if rec.Code != status {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		return rec.Body
	}
	request(http.MethodPut, "/api/upload-sessions"+scope, fmt.Sprintf(`{"fileName":"Recovered.epub","sizeBytes":%d,"sha256":"%x"}`, len(content), sha256.Sum256([]byte(content))), uploader.Token, http.StatusOK)
	request(http.MethodPut, "/api/upload-session-content"+scope, content, uploader.Token, http.StatusOK)
	repo := db.NewUploadSessionRepository(database)
	staged, err := repo.Get(ctx, db.UploadOwner{LibraryID: library.ID, UserID: uploader.UserID}, upload)
	if err != nil {
		t.Fatal(err)
	}
	// Supply the scanner's clean verdict in the fixture. Publication and
	// recovery still use the public handlers and the configured local store.
	if err := repo.FinishValidation(ctx, staged.StorageKey, models.UploadEPUBMetadata{Title: "Recovered EPUB"}, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.StartScan(ctx, staged.StorageKey, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishScan(ctx, staged.StorageKey, models.UploadScanClean, false); err != nil {
		t.Fatal(err)
	}
	choice := fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, book)
	request(http.MethodPut, "/api/upload-session-review"+scope, choice, uploader.Token, http.StatusOK)
	var published api.ItemResponse[models.LibraryEPUBAsset]
	parseJSON(t, request(http.MethodPost, "/api/upload-session-publication"+scope, choice, uploader.Token, http.StatusOK), &published)

	path := "/api/book-epub-asset-download?assetId=" + published.Data.ID
	original := doRequestRaw(t, e, http.MethodGet, path, "", "", bearer(reader.Token))
	if original.Code != http.StatusOK || original.Body.String() != content || original.Header().Get("ETag") == "" {
		t.Fatalf("source EPUB status = %d, downloaded %d bytes", original.Code, original.Body.Len())
	}
	var record api.ItemResponse[models.BackupRecord]
	parseJSON(t, request(http.MethodPost, "/api/backups", "", operator.Token, http.StatusCreated), &record)
	if record.Data.Status != models.BackupStatusCompleted {
		t.Fatalf("database backup status = %+v", record.Data)
	}
	archive := doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/backups/%d/download", record.Data.ID), "", "", bearer(operator.Token))
	if archive.Code != http.StatusOK {
		t.Fatalf("download database archive = %d: %s", archive.Code, archive.Body)
	}

	archiveDirectory, savedMedia := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(archiveDirectory, record.Data.Filename), archive.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(savedMedia, os.DirFS(media)); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name      string
		copyMedia bool
	}{
		{name: "database archive alone"},
		{name: "paired database and media", copyMedia: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := t.TempDir()
			databasePath := filepath.Join(data, "lit-ledger.db")
			localRoot := t.TempDir()
			if err := backup.NewEngine(databasePath, archiveDirectory).RestoreBackup(t.Context(), record.Data.Filename); err != nil {
				t.Fatal(err)
			}
			if tc.copyMedia {
				if err := os.CopyFS(localRoot, os.DirFS(savedMedia)); err != nil {
					t.Fatal(err)
				}
			}
			restored, _ := setupTestServerWithoutDefaultAuth(t, &config.Config{
				DBPath: databasePath, DataDir: data,
				Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: localRoot},
			})
			list := doRequestWithHeaders(t, restored, http.MethodGet, fmt.Sprintf("/api/book-epub-assets?bookId=%d", book), "", bearer(reader.Token))
			if list.Code != http.StatusOK {
				t.Fatalf("restored catalog did not list the published EPUB: %d: %s", list.Code, list.Body)
			}
			var assets api.ListResponse[models.LibraryEPUBAsset]
			parseJSON(t, list.Body, &assets)
			if len(assets.Data) != 1 || assets.Data[0].ID != published.Data.ID {
				t.Fatalf("restored catalog assets = %+v, want the published EPUB %s", assets.Data, published.Data.ID)
			}
			attempt := doRequestRaw(t, restored, http.MethodGet, path, "", "", bearer(reader.Token))
			if !tc.copyMedia {
				if attempt.Code != http.StatusNotFound {
					t.Fatalf("database-only download = %d, want 404", attempt.Code)
				}
				return
			}
			if attempt.Code != http.StatusOK || attempt.Body.String() != content || attempt.Header().Get("ETag") != original.Header().Get("ETag") {
				t.Fatalf("restored EPUB differs from the original download: status %d, bytes %d", attempt.Code, attempt.Body.Len())
			}
			headers := bearer(reader.Token)
			headers["Range"], headers["If-Range"] = "bytes=3-10", original.Header().Get("ETag")
			partial := doRequestRaw(t, restored, http.MethodGet, path, "", "", headers)
			if partial.Code != http.StatusPartialContent || partial.Body.String() != content[3:11] || partial.Header().Get("Content-Range") != fmt.Sprintf("bytes 3-10/%d", len(content)) {
				t.Fatalf("resuming the restored EPUB = %d, range %q, bytes %d", partial.Code, partial.Header().Get("Content-Range"), partial.Body.Len())
			}
			unauthorized := doRequestRaw(t, restored, http.MethodGet, path, "", "", bearer(outsider.Token))
			if unauthorized.Code != http.StatusNotFound {
				t.Fatalf("other library downloaded restored EPUB: %d", unauthorized.Code)
			}
		})
	}
}
