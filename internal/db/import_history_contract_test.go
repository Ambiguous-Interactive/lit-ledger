package db

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	importHistoryContractSlug          = "import_history"
	importHistoryContractSourcePrefix  = "contract.import."
	importHistoryContractSourcePattern = importHistoryContractSourcePrefix + "%"
)

func TestImportHistoryRepositoryContract(t *testing.T) {
	runRepositoryContract(t, importHistoryContractSlug, func(t *testing.T, database *DB) {
		cleanImportHistoryContractTables(t, database)
		t.Cleanup(func() {
			cleanImportHistoryContractTables(t, database)
		})
		runImportHistoryRepositoryContract(t, database)
	})
}

func cleanImportHistoryContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, importHistoryContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{query: "DELETE FROM import_history WHERE source LIKE ?", args: []any{importHistoryContractSourcePattern}},
		{query: "DELETE FROM libraries WHERE name LIKE ?", args: []any{"Import History Contract %"}},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract values are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning import history contract table with %q: %v", query, err)
		}
	}
}

func runImportHistoryRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewImportHistoryRepository(database)
	libraryRepo := NewLibraryRepository(database)
	membershipRepo := NewLibraryMembershipRepository(database)

	assertImportHistoryNotFound(t, repo, -1)

	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	decoy := &models.ImportHistory{
		Source:     "seed.decoy.import",
		Status:     "completed",
		ImportedAt: models.FromUnixMilli(1_700_000_000_000),
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	if decoy.LibraryID != models.DefaultLibraryID {
		t.Fatalf("Create(decoy) LibraryID = %d, want default library %d", decoy.LibraryID, models.DefaultLibraryID)
	}
	// contract records sort after every pre-existing row so baseline-relative
	// offsets keep the pagination contract seed-resilient under ORDER BY
	// imported_at DESC.
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	if err != nil {
		t.Fatalf("List(baseline) returned error: %v", err)
	}
	firstImportedAt := minImportHistoryImportedAtMillis(t, database) - 1
	secondImportedAt := firstImportedAt - 1
	thirdImportedAt := secondImportedAt - 1
	contractLibrary := &models.Library{Name: "Import History Contract Library"}
	if _, err := libraryRepo.Create(ctx, contractLibrary); err != nil {
		t.Fatalf("Create(contract library) returned error: %v", err)
	}

	first := &models.ImportHistory{
		LibraryID:   contractLibrary.ID,
		Source:      importHistoryContractSourcePrefix + "alpha",
		Filename:    "alpha.csv",
		RecordCount: 0,
		ImportedAt:  models.FromUnixMilli(firstImportedAt),
		Status:      "completed",
		Errors:      `{"warn":"none"}`,
	}
	firstID, err := repo.Create(ctx, first)
	if err != nil {
		t.Fatalf("Create(first) returned error: %v", err)
	}
	if firstID <= 0 {
		t.Fatalf("Create(first) id = %d, want > 0", firstID)
	}
	if first.ID != firstID {
		t.Fatalf("Create(first) record.ID = %d, want %d", first.ID, firstID)
	}

	got, err := repo.GetByID(ctx, firstID)
	if err != nil {
		t.Fatalf("GetByID(first) returned error: %v", err)
	}
	assertImportHistoryFields(t, got, first)

	second := &models.ImportHistory{
		LibraryID:   contractLibrary.ID,
		Source:      importHistoryContractSourcePrefix + "beta",
		RecordCount: 42,
		ImportedAt:  models.FromUnixMilli(secondImportedAt),
		Status:      "running",
	}
	third := &models.ImportHistory{
		LibraryID:   contractLibrary.ID,
		Source:      importHistoryContractSourcePrefix + "gamma",
		Filename:    "gamma.json",
		RecordCount: 7,
		ImportedAt:  models.FromUnixMilli(thirdImportedAt),
		Status:      "failed",
		Errors:      `{"err":"timeout"}`,
	}
	for _, record := range []*models.ImportHistory{second, third} {
		if _, err := repo.Create(ctx, record); err != nil {
			t.Fatalf("Create(%q) returned error: %v", record.Source, err)
		}
	}

	gotThird, err := repo.GetByID(ctx, third.ID)
	if err != nil {
		t.Fatalf("GetByID(third) returned error: %v", err)
	}
	assertImportHistoryFields(t, gotThird, third)

	adminUserID := createUserContentContractUser(t, database, "Import History Contract Admin")
	otherAdminUserID := createUserContentContractUser(t, database, "Import History Contract Other Admin")
	readerUserID := createUserContentContractUser(t, database, "Import History Contract Reader")
	revokedUserID := createUserContentContractUser(t, database, "Import History Contract Revoked")
	noMemberUserID := createUserContentContractUser(t, database, "Import History Contract No Member")
	otherLibrary := &models.Library{Name: "Import History Contract Other Library"}
	if _, err := libraryRepo.Create(ctx, otherLibrary); err != nil {
		t.Fatalf("Create(other library) returned error: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: contractLibrary.ID,
		UserID:    adminUserID,
		Role:      models.InvitationRoleLibraryAdmin,
	}); err != nil {
		t.Fatalf("Upsert(admin import history membership) returned error: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: otherLibrary.ID,
		UserID:    otherAdminUserID,
		Role:      models.InvitationRoleLibraryAdmin,
	}); err != nil {
		t.Fatalf("Upsert(other admin import history membership) returned error: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: contractLibrary.ID,
		UserID:    readerUserID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("Upsert(reader import history membership) returned error: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: contractLibrary.ID,
		UserID:    revokedUserID,
		Role:      models.InvitationRoleRevoked,
	}); err != nil {
		t.Fatalf("Upsert(revoked import history membership) returned error: %v", err)
	}
	gotVisible, err := repo.GetByIDAdminVisibleToUser(ctx, firstID, adminUserID)
	if err != nil {
		t.Fatalf("GetByIDAdminVisibleToUser(admin) returned error: %v", err)
	}
	assertImportHistoryFields(t, gotVisible, first)
	for _, tc := range []struct {
		name   string
		userID int64
	}{
		{name: "reader", userID: readerUserID},
		{name: "revoked", userID: revokedUserID},
		{name: "no member", userID: noMemberUserID},
	} {
		if got, err := repo.GetByIDAdminVisibleToUser(ctx, firstID, tc.userID); !errors.Is(err, ErrNotFound) || got != nil {
			t.Fatalf("GetByIDAdminVisibleToUser(%s) = (%+v, %v), want nil ErrNotFound", tc.name, got, err)
		}
	}
	visiblePage, visibleTotal, err := repo.ListAdminVisibleToUser(ctx, adminUserID, 2, 0)
	if err != nil {
		t.Fatalf("ListAdminVisibleToUser(admin first page) returned error: %v", err)
	}
	if visibleTotal != 3 {
		t.Fatalf("ListAdminVisibleToUser(admin) total = %d, want 3", visibleTotal)
	}
	if len(visiblePage) != 2 || visiblePage[0].ID != first.ID || visiblePage[1].ID != second.ID {
		t.Fatalf("ListAdminVisibleToUser(admin) ids = %+v, want first two contract records", visiblePage)
	}
	hiddenPage, hiddenTotal, err := repo.ListAdminVisibleToUser(ctx, readerUserID, 10, 0)
	if err != nil {
		t.Fatalf("ListAdminVisibleToUser(reader) returned error: %v", err)
	}
	if hiddenTotal != 0 || len(hiddenPage) != 0 {
		t.Fatalf("ListAdminVisibleToUser(reader) = total %d records %+v, want empty", hiddenTotal, hiddenPage)
	}

	deleteHidden := &models.ImportHistory{
		LibraryID:  contractLibrary.ID,
		Source:     importHistoryContractSourcePrefix + "delete-hidden",
		ImportedAt: models.FromUnixMilli(thirdImportedAt - 1),
		Status:     "completed",
	}
	if _, err := repo.Create(ctx, deleteHidden); err != nil {
		t.Fatalf("Create(deleteHidden) returned error: %v", err)
	}
	for _, tc := range []struct {
		name   string
		userID int64
	}{
		{name: "zero", userID: 0},
		{name: "other admin", userID: otherAdminUserID},
		{name: "reader", userID: readerUserID},
		{name: "revoked", userID: revokedUserID},
		{name: "no member", userID: noMemberUserID},
	} {
		if err := repo.DeleteAdminVisibleToUser(ctx, deleteHidden.ID, tc.userID); !errors.Is(err, ErrNotFound) && tc.userID > 0 {
			t.Fatalf("DeleteAdminVisibleToUser(%s) error = %v, want ErrNotFound", tc.name, err)
		} else if tc.userID <= 0 && err == nil {
			t.Fatalf("DeleteAdminVisibleToUser(%s) error = nil, want positive-userID guard", tc.name)
		}
	}
	if _, err := repo.GetByID(ctx, deleteHidden.ID); err != nil {
		t.Fatalf("DeleteAdminVisibleToUser unauthorized attempt deleted record: %v", err)
	}
	if err := repo.DeleteAdminVisibleToUser(ctx, deleteHidden.ID, adminUserID); err != nil {
		t.Fatalf("DeleteAdminVisibleToUser(admin) returned error: %v", err)
	}
	assertImportHistoryNotFound(t, repo, deleteHidden.ID)

	second.Status = "completed"
	second.RecordCount = 99
	second.Errors = `{"warn":"recovered"}`
	if err := repo.Update(ctx, second); err != nil {
		t.Fatalf("Update(second) returned error: %v", err)
	}
	gotSecond, err := repo.GetByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("GetByID(updated second) returned error: %v", err)
	}
	assertImportHistoryFields(t, gotSecond, second)

	second.LibraryID = 0
	if err := repo.Update(ctx, second); err != nil {
		t.Fatalf("Update(second with unset LibraryID) returned error: %v", err)
	}
	if second.LibraryID != contractLibrary.ID {
		t.Fatalf("Update(second with unset LibraryID) model LibraryID = %d, want preserved %d", second.LibraryID, contractLibrary.ID)
	}
	gotSecond, err = repo.GetByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("GetByID(second after unset-LibraryID update) returned error: %v", err)
	}
	if gotSecond.LibraryID != contractLibrary.ID {
		t.Fatalf("Update(second with unset LibraryID) persisted LibraryID = %d, want preserved %d", gotSecond.LibraryID, contractLibrary.ID)
	}

	second.Source = "   "
	if err := repo.Update(ctx, second); err != nil {
		t.Fatalf("Update(second with blank Source) returned error: %v", err)
	}
	if second.Source != importHistoryContractSourcePrefix+"beta" {
		t.Fatalf("Update(second with blank Source) model Source = %q, want preserved %q", second.Source, importHistoryContractSourcePrefix+"beta")
	}
	gotSecond, err = repo.GetByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("GetByID(second after blank-Source update) returned error: %v", err)
	}
	if gotSecond.Source != importHistoryContractSourcePrefix+"beta" {
		t.Fatalf("Update(second with blank Source) persisted Source = %q, want preserved %q", gotSecond.Source, importHistoryContractSourcePrefix+"beta")
	}

	updatedSource := importHistoryContractSourcePrefix + "beta-renamed"
	second.Source = "  " + updatedSource + "  "
	if err := repo.Update(ctx, second); err != nil {
		t.Fatalf("Update(second with padded Source) returned error: %v", err)
	}
	if second.Source != updatedSource {
		t.Fatalf("Update(second with padded Source) model Source = %q, want %q", second.Source, updatedSource)
	}
	gotSecond, err = repo.GetByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("GetByID(second after padded-Source update) returned error: %v", err)
	}
	if gotSecond.Source != updatedSource {
		t.Fatalf("Update(second with padded Source) persisted Source = %q, want %q", gotSecond.Source, updatedSource)
	}

	missing := *second
	missing.ID = -1
	if err := repo.Update(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	third.Filename = ""
	third.Errors = ""
	third.Status = "superseded"
	if err := repo.Update(ctx, third); err != nil {
		t.Fatalf("Update(third clearing nullables) returned error: %v", err)
	}
	gotThird, err = repo.GetByID(ctx, third.ID)
	if err != nil {
		t.Fatalf("GetByID(updated third) returned error: %v", err)
	}
	assertImportHistoryFields(t, gotThird, third)

	page, total, err := repo.List(ctx, 2, baselineTotal)
	if err != nil {
		t.Fatalf("List(first page) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("List(first page) total = %d, want %d", total, baselineTotal+3)
	}
	if len(page) != 2 {
		t.Fatalf("List(first page) len = %d, want 2", len(page))
	}
	if page[0].ID != first.ID || page[1].ID != second.ID {
		t.Fatalf("List(first page) ids = [%d, %d], want [%d, %d]", page[0].ID, page[1].ID, first.ID, second.ID)
	}

	page, total, err = repo.List(ctx, 2, baselineTotal+2)
	if err != nil {
		t.Fatalf("List(second page) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("List(second page) total = %d, want %d", total, baselineTotal+3)
	}
	if len(page) != 1 || page[0].ID != third.ID {
		t.Fatalf("List(second page) = %+v, want only record id %d", page, third.ID)
	}

	if err := repo.Delete(ctx, firstID); err != nil {
		t.Fatalf("Delete(first) returned error: %v", err)
	}
	assertImportHistoryNotFound(t, repo, firstID)
	if err := repo.Delete(ctx, firstID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(first again) error = %v, want ErrNotFound", err)
	}
}

func minImportHistoryImportedAtMillis(t *testing.T, database *DB) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT MIN(imported_at) FROM import_history")
	var minImportedAt int64
	//#nosec G701 -- query is test-owned and contains no caller-controlled text; dialect placeholder rewriting is a no-op for this query shape
	if err := database.Reader().QueryRowContext(context.Background(), query).Scan(&minImportedAt); err != nil {
		t.Fatalf("reading minimum import history timestamp with %q: %v", query, err)
	}
	if minImportedAt == math.MinInt64 {
		t.Fatalf("minimum import history timestamp is %d; cannot create older deterministic contract timestamps", minImportedAt)
	}
	return minImportedAt
}

func assertImportHistoryFields(t *testing.T, got, want *models.ImportHistory) {
	t.Helper()

	if got == nil {
		t.Fatal("import history = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("import history.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Source != want.Source {
		t.Fatalf("import history.Source = %q, want %q", got.Source, want.Source)
	}
	if got.LibraryID != want.LibraryID {
		t.Fatalf("import history.LibraryID = %d, want %d", got.LibraryID, want.LibraryID)
	}
	if got.Filename != want.Filename {
		t.Fatalf("import history.Filename = %q, want %q", got.Filename, want.Filename)
	}
	if got.RecordCount != want.RecordCount {
		t.Fatalf("import history.RecordCount = %d, want %d", got.RecordCount, want.RecordCount)
	}
	if got.ImportedAt.Time.UnixMilli() != want.ImportedAt.Time.UnixMilli() {
		t.Fatalf("import history.ImportedAt = %d, want %d", got.ImportedAt.Time.UnixMilli(), want.ImportedAt.Time.UnixMilli())
	}
	if got.Status != want.Status {
		t.Fatalf("import history.Status = %q, want %q", got.Status, want.Status)
	}
	if got.Errors != want.Errors {
		t.Fatalf("import history.Errors = %q, want %q", got.Errors, want.Errors)
	}
}

func assertImportHistoryNotFound(t *testing.T, repo *ImportHistoryRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) record = %+v, want nil", id, got)
	}
}
