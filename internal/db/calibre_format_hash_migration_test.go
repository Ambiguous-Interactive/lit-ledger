package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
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
	// Seeding runs current-binary repository writes against the pre-upgrade
	// schema. Later migrations whose columns those writes name are applied
	// here through the recorded runner, so the state this test simulates
	// stays exactly "the hash lookup has not run yet" while the seeding
	// inserts keep working.
	for _, name := range names {
		if strings.HasSuffix(name, "_calibre_field_refresh.sql") {
			if err := runMigrationWithDialect(ctx, database.Writer(), d, dir, name); err != nil {
				t.Fatal(err)
			}
		}
	}
	repo := NewCalibreRepository(database)
	books := NewBookRepository(database)
	owner := &models.Library{Name: "Calibre upgrade"}
	if _, err := NewLibraryRepository(database).Create(ctx, owner); err != nil {
		t.Fatal(err)
	}
	representative := strings.Repeat("1", 64)
	type sourceOptions struct {
		newerStatus                 string
		withdraw, uuidless, missing bool
	}
	before := func(label, anchor, digest string, options sourceOptions) (int64, int64) {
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
		assetHash := anchor
		if options.newerStatus != "" {
			assetHash = strings.Repeat("f", 64)
		}
		assets := []CalibreFormatAsset{
			{Format: "azw3", EditionFormat: "other", Path: "copy.azw3", Hash: assetHash, Size: 1},
			{Format: "epub", EditionFormat: "epub", Path: "copy.epub", Hash: digest, Size: 1},
		}
		if _, _, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, root, label, label, "", assets, CalibreSourceFields{}); err != nil {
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
		if options.newerStatus != "" {
			if _, err := repo.CreateSyncLog(ctx, &models.CalibreSyncLog{LibraryID: lib.ID, Status: options.newerStatus}); err != nil {
				t.Fatal(err)
			}
			// The newer attempt already overwrote the file row. Its digest
			// can make the old observation look corroborated.
			assets[0].Hash = anchor
			if _, _, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, root, label, label, "", assets, CalibreSourceFields{}); err != nil {
				t.Fatal(err)
			}
		}
		if options.uuidless {
			// Even a surviving scoped asset does not corroborate an
			// observation when its mapping only has a reused numeric ID.
			query := d.RewritePlaceholders("UPDATE calibre_book_mappings SET source_book_uuid = '' WHERE id = ?")
			if _, err := database.Writer().ExecContext(ctx, query, mapping.ID); err != nil {
				t.Fatal(err)
			}
		}
		if options.withdraw {
			if err := repo.WithdrawMappedAssets(ctx, mapping.ID, root); err != nil {
				t.Fatal(err)
			}
		}
		if options.missing {
			// Keep the UUID and root but mark the representative format unavailable.
			if _, _, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, root, label, label, "", assets[1:], CalibreSourceFields{}); err != nil {
				t.Fatal(err)
			}
		}
		return bookID, lib.ID
	}
	validHash := strings.Repeat("2", 64)
	laterFailed := strings.Repeat("3", 64)
	withdrawn := strings.Repeat("4", 64)
	emptyAnchor := strings.Repeat("5", 64)
	ambiguousHash := strings.Repeat("7", 64)
	failedRepresentative := strings.Repeat("8", 64)
	runningRepresentative := strings.Repeat("9", 64)
	legacyRepresentative := strings.Repeat("a", 64)
	withdrawnRepresentative := strings.Repeat("b", 64)
	missingRepresentative := strings.Repeat("c", 64)
	want, safeLibrary := before("safe", representative, validHash, sourceOptions{})
	failedBook, _ := before("failed", failedRepresentative, laterFailed, sourceOptions{newerStatus: "failed"})
	before("running", runningRepresentative, runningRepresentative, sourceOptions{newerStatus: "running"})
	before("withdrawn", withdrawnRepresentative, withdrawn, sourceOptions{withdraw: true})
	_, missingLibrary := before("missing format", missingRepresentative, emptyCalibreFileHash, sourceOptions{missing: true})
	before("empty", strings.Repeat("6", 64), emptyCalibreFileHash, sourceOptions{})
	before("empty anchor", emptyCalibreFileHash, emptyAnchor, sourceOptions{})
	before("reused UUID-less row", legacyRepresentative, legacyRepresentative, sourceOptions{uuidless: true})
	_, firstSharedLibrary := before("shared first", ambiguousHash, ambiguousHash, sourceOptions{})
	_, secondSharedLibrary := before("shared second", ambiguousHash, ambiguousHash, sourceOptions{})
	for range 2 {
		if err := RunMigrationsWithDialect(ctx, database.Writer(), d); err != nil {
			t.Fatal(err)
		}
	}
	// Expire live corroboration so the matcher can only see saved evidence.
	for _, libraryID := range []int64{safeLibrary, missingLibrary, firstSharedLibrary, secondSharedLibrary} {
		if _, err := repo.CreateSyncLog(ctx, &models.CalibreSyncLog{LibraryID: libraryID, Status: "running"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, hash    string
		want          int64
		wantAmbiguous bool
	}{
		{name: "latest completed observation", hash: validHash, want: want},
		{name: "newer failed observation", hash: laterFailed},
		{name: "representative of newer failed attempt", hash: failedRepresentative},
		{name: "representative of newer running attempt", hash: runningRepresentative},
		{name: "withdrawn source", hash: withdrawn},
		{name: "representative of withdrawn source", hash: withdrawnRepresentative},
		{name: "missing representative format", hash: missingRepresentative},
		{name: "UUID-less representative", hash: legacyRepresentative},
		{name: "empty file with positive Calibre size metadata", hash: emptyCalibreFileHash},
		{name: "old observation with only an empty representative", hash: emptyAnchor},
		{name: "two corroborated catalog candidates", hash: ambiguousHash, wantAmbiguous: true},
	} {
		id, ambiguous, err := repo.FindCalibreFileMatch(ctx, owner.ID, tc.hash, nil)
		if id != tc.want || ambiguous != tc.wantAmbiguous || err != nil {
			t.Fatalf("%s match = %d, ambiguous %t, %v, want %d, ambiguous %t", tc.name, id, ambiguous, err, tc.want, tc.wantAmbiguous)
		}
	}
	versions, err := repo.ListVersionsForBook(ctx, failedBook)
	if err != nil || len(versions) != 1 || versions[0].Hash != failedRepresentative {
		t.Fatalf("unmarked representative history = %+v, %v, want %s", versions, err, failedRepresentative)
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
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM calibre_book_presence_formats").Scan(&count); err != nil || count != 5 {
		t.Fatalf("backfilled rows = %d, err %v, want five", count, err)
	}
}
