package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/db/dialect"
	"github.com/wallstop/lit-ledger/internal/models"
)

func testCalibreFormatHashUpgrade(t *testing.T, dialectName string) {
	t.Helper()
	ctx := t.Context()
	d := dialect.NewSQLite()
	dsn := filepath.Join(t.TempDir(), "upgrade.db")
	if dialectName == dialect.NamePostgres {
		d = dialect.NewPostgres()
		configured := os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN")
		if configured == "" {
			t.Fatal("disposable Postgres DSN missing")
		}
		schema := newRepositoryContractPostgresSchema(t, d, "calibre_format_upgrade", configured)
		dsn = repositoryContractPostgresDSNWithSearchPath(t, configured, schema)
	}
	database, err := NewDBWithDialect(d, dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	dir, err := migrationDirForDialect(d)
	if err != nil {
		t.Fatal(err)
	}
	names, err := migrationNames(migrationFS, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := createMigrationsTableWithDialect(ctx, database.Writer(), d); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_calibre_format_hash_lookup.sql") {
			break
		}
		if err := runMigrationWithDialect(ctx, database.Writer(), d, dir, name); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewCalibreRepository(database)
	books := NewBookRepository(database)
	owner := &models.Library{Name: "Calibre upgrade"}
	if _, err := NewLibraryRepository(database).Create(ctx, owner); err != nil {
		t.Fatal(err)
	}
	representative := strings.Repeat("1", 64)
	before := func(label, anchor, digest string, unfinished, withdraw bool) int64 {
		t.Helper()
		root := filepath.Join(t.TempDir(), label)
		lib := &models.CalibreLibrary{OwnerLibraryID: owner.ID, Name: label, LibraryPath: root, IsActive: true}
		if _, err := repo.CreateLibrary(ctx, lib); err != nil {
			t.Fatal(err)
		}
		bookID, err := books.Create(ctx, &models.Book{LibraryID: owner.ID, Title: label, Source: "calibre", MediaType: models.MediaTypeDigital})
		if err != nil {
			t.Fatal(err)
		}
		mapping := &models.CalibreBookMapping{LibraryID: lib.ID, CalibreBookID: 1, BookID: bookID, SourceBookUUID: label, SourceTitleBaseline: &label}
		if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatal(err)
		}
		if _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, root, label, label, "", []CalibreFormatAsset{
			{Format: "azw3", EditionFormat: "other", Path: "copy.azw3", Hash: anchor, Size: 1},
			{Format: "epub", EditionFormat: "epub", Path: "copy.epub", Hash: digest, Size: 1},
		}); err != nil {
			t.Fatal(err)
		}
		logID, err := repo.CreateSyncLog(ctx, &models.CalibreSyncLog{LibraryID: lib.ID, Status: "completed"})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
			SyncLogID: logID, LibraryID: lib.ID, CalibreBookID: 1, BookID: &bookID, FileHash: &anchor,
		}); err != nil {
			t.Fatal(err)
		}
		if unfinished {
			if _, err := repo.CreateSyncLog(ctx, &models.CalibreSyncLog{LibraryID: lib.ID, Status: "failed"}); err != nil {
				t.Fatal(err)
			}
		}
		if withdraw {
			if err := repo.WithdrawMappedAssets(ctx, mapping.ID, root); err != nil {
				t.Fatal(err)
			}
		}
		return bookID
	}
	validHash := strings.Repeat("2", 64)
	laterFailed := strings.Repeat("3", 64)
	withdrawn := strings.Repeat("4", 64)
	emptyAnchor := strings.Repeat("5", 64)
	want := before("safe", representative, validHash, false, false)
	before("failed", representative, laterFailed, true, false)
	before("withdrawn", representative, withdrawn, false, true)
	before("empty", strings.Repeat("6", 64), emptyCalibreFileHash, false, false)
	before("empty anchor", emptyCalibreFileHash, emptyAnchor, false, false)
	for range 2 {
		if err := RunMigrationsWithDialect(ctx, database.Writer(), d); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, hash string
		want       int64
	}{
		{name: "latest completed observation", hash: validHash, want: want},
		{name: "newer failed observation", hash: laterFailed},
		{name: "withdrawn source", hash: withdrawn},
		{name: "empty file with positive Calibre size metadata", hash: emptyCalibreFileHash},
		{name: "old observation with only an empty representative", hash: emptyAnchor},
	} {
		id, ambiguous, err := repo.FindCalibreFileMatch(ctx, owner.ID, tc.hash, nil)
		if id != tc.want || ambiguous || err != nil {
			t.Fatalf("%s match = %d, ambiguous %t, %v, want %d", tc.name, id, ambiguous, err, tc.want)
		}
	}
	id, ambiguous, err := repo.FindCalibreFileMatch(ctx, owner.ID, representative, nil)
	if id != want || ambiguous || err != nil {
		t.Fatalf("old corroborated representative = %d, ambiguous %t, %v, want %d", id, ambiguous, err, want)
	}
	id, ambiguous, err = repo.FindCalibreFileMatch(ctx, owner.ID, validHash, []string{emptyCalibreFileHash})
	if id != want || ambiguous || err != nil {
		t.Fatalf("match with empty additional hash = %d, ambiguous %t, %v, want %d", id, ambiguous, err, want)
	}
	var count int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM calibre_book_presence_formats").Scan(&count); err != nil || count != 1 {
		t.Fatalf("backfilled rows = %d, err %v, want one", count, err)
	}
}
