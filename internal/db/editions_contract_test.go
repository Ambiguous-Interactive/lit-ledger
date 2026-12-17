package db

import (
	"context"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	editionsContractSlug          = "editions"
	editionsContractTitlePrefix   = "Contract Editions Book "
	editionsContractTitlePattern  = editionsContractTitlePrefix + "%"
	editionsContractSourcePrefix  = "contract.editions."
	editionsContractSourcePattern = editionsContractSourcePrefix + "%"
	editionsContractDecoyTitle    = "Seed Decoy Editions Book"
	editionsContractDecoySource   = "seed.decoy.editions"
)

// TestEditionsRepositoryContract exercises EditionsRepository against both
// SQLite (locally) and the CI-provisioned Postgres service via the shared
// repository contract harness. The slice pins the documented behaviors of
// the dual-DB conversion that retired the SQLite-only `INSERT OR IGNORE`
// path in favor of portable `INSERT ... ON CONFLICT (...) WHERE source_id
// IS NOT NULL DO NOTHING RETURNING id`.
func TestEditionsRepositoryContract(t *testing.T) {
	runRepositoryContract(t, editionsContractSlug, func(t *testing.T, database *DB) {
		cleanEditionsContractTables(t, database)
		t.Cleanup(func() {
			cleanEditionsContractTables(t, database)
		})
		runEditionsRepositoryContract(t, database)
	})
}

// cleanEditionsContractTables drops every editions / books row this slice
// might have written. The editions → books FK declares ON DELETE CASCADE,
// but the harness convention is to delete editions explicitly so a future
// migration that drops the cascade does not turn cleanup into a silent
// leak.
func cleanEditionsContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, editionsContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM editions
				WHERE source_id LIKE ?
				OR source_id = ?
				OR book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{editionsContractSourcePattern, editionsContractDecoySource, editionsContractTitlePattern, editionsContractDecoyTitle},
		},
		{
			// The decoy book uses a literal title that does not match the
			// contract title prefix; consolidating both cases into a single
			// DELETE keeps cleanup atomic so a half-completed run cannot
			// leave one of the two book rows behind.
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{editionsContractTitlePattern, editionsContractDecoyTitle},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning editions contract table with %q: %v", query, err)
		}
	}
}

func runEditionsRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewEditionsRepository(database)

	bookAlphaID := createEditionsContractBook(t, database, editionsContractTitlePrefix+"Alpha")
	bookBetaID := createEditionsContractBook(t, database, editionsContractTitlePrefix+"Beta")

	// Non-contract decoy book + decoy edition keeps the ListByBookID
	// set-membership isolation exercised even when no migration seeds the
	// editions table. The decoy book uses a title that does NOT match the
	// contract prefix; the edition uses source_id="seed.decoy.editions"
	// so it is excluded from any contract-prefixed source filter or
	// DELETE on the contract book.
	decoyBookID := createEditionsContractBookWithTitle(t, database, editionsContractDecoyTitle)
	decoyCreatedAt := models.FromUnixMilli(1_700_000_000_000)
	decoy := &models.Edition{
		BookID:     decoyBookID,
		SourceID:   editionsContractDecoySource,
		IsPhysical: true,
		Format:     "hardcover",
		ExternalID: "decoy-external",
		CreatedAt:  &decoyCreatedAt,
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	// --- Create validation: empty / whitespace-only source_id rejected. ---
	for _, sourceID := range []string{"", "   "} {
		id, err := repo.Create(ctx, &models.Edition{
			BookID:   bookAlphaID,
			SourceID: sourceID,
			Format:   "epub",
		})
		if err == nil {
			t.Fatalf("Create(sourceID=%q) returned id=%d, nil err; want validation error", sourceID, id)
		}
		if id != 0 {
			t.Errorf("Create(sourceID=%q) returned id=%d on error; want 0", sourceID, id)
		}
		if !strings.Contains(err.Error(), "source_id") {
			t.Fatalf("Create(sourceID=%q) err = %q, want substring %q", sourceID, err.Error(), "source_id")
		}
	}

	// --- Create happy path on a fresh (book, source, format) tuple. ---
	calibreCreatedAt := models.FromUnixMilli(1_700_000_001_000)
	calibre := &models.Edition{
		BookID:     bookAlphaID,
		SourceID:   editionsContractSourcePrefix + "calibre",
		IsPhysical: false,
		Format:     "epub",
		ExternalID: "calibre-123",
		CreatedAt:  &calibreCreatedAt,
	}
	calibreID, err := repo.Create(ctx, calibre)
	if err != nil {
		t.Fatalf("Create(calibre) returned error: %v", err)
	}
	if calibreID <= 0 {
		t.Fatalf("Create(calibre) id = %d, want > 0", calibreID)
	}
	if calibre.ID != calibreID {
		t.Fatalf("Create(calibre) edition.ID = %d, want %d", calibre.ID, calibreID)
	}
	if calibre.Format != "epub" {
		t.Fatalf("Create(calibre) edition.Format = %q, want %q", calibre.Format, "epub")
	}

	// Raw-SQL probe: the ExternalID was non-empty, so the column must be
	// non-NULL. A regression that wrote NULL would still round-trip as ""
	// through sql.NullString on the read path, so only the raw probe
	// catches it.
	assertEditionExternalIDNotNull(t, database, calibreID)
	// Pin the false-branch of the boolean encoding too: the calibre row
	// was created with IsPhysical=false, so the raw column must be 0.
	assertEditionIsPhysicalIs(t, database, calibreID, 0)

	// --- Create with IsPhysical=true on a different source. The round-trip
	// is verified by re-fetching via ListByBookID.
	ltCreatedAt := models.FromUnixMilli(1_700_000_002_000)
	lt := &models.Edition{
		BookID:     bookAlphaID,
		SourceID:   editionsContractSourcePrefix + "librarything",
		IsPhysical: true,
		Format:     "paperback",
		ExternalID: "",
		CreatedAt:  &ltCreatedAt,
	}
	ltID, err := repo.Create(ctx, lt)
	if err != nil {
		t.Fatalf("Create(librarything) returned error: %v", err)
	}
	if ltID <= 0 {
		t.Fatalf("Create(librarything) id = %d, want > 0", ltID)
	}
	// External ID empty → column stores NULL.
	assertEditionExternalIDIsNull(t, database, ltID)
	// Pin the true-branch of the boolean encoding: the lt row was created
	// with IsPhysical=true, so the raw column must be 1.
	assertEditionIsPhysicalIs(t, database, ltID, 1)

	// --- Create with whitespace-only ExternalID → column stores NULL too. ---
	manualCreatedAt := models.FromUnixMilli(1_700_000_003_000)
	manual := &models.Edition{
		BookID:     bookAlphaID,
		SourceID:   editionsContractSourcePrefix + "manual",
		IsPhysical: false,
		Format:     "pdf",
		ExternalID: "   ",
		CreatedAt:  &manualCreatedAt,
	}
	manualID, err := repo.Create(ctx, manual)
	if err != nil {
		t.Fatalf("Create(manual) returned error: %v", err)
	}
	assertEditionExternalIDIsNull(t, database, manualID)
	// Round-trip the whitespace-only ExternalID through ListByBookID: the
	// NULL column must resolve back to the empty string on read.
	manualRow := findEditionByID(t, ctx, repo, bookAlphaID, manualID)
	if manualRow.ExternalID != "" {
		t.Fatalf("re-fetched whitespace ExternalID row ExternalID = %q, want %q (NULL → empty round-trip)", manualRow.ExternalID, "")
	}

	// --- Create with empty Format canonicalizes to "other". ---
	emptyFmtCreatedAt := models.FromUnixMilli(1_700_000_004_000)
	emptyFmt := &models.Edition{
		BookID:    bookBetaID,
		SourceID:  editionsContractSourcePrefix + "empty-fmt",
		Format:    "",
		CreatedAt: &emptyFmtCreatedAt,
	}
	emptyFmtID, err := repo.Create(ctx, emptyFmt)
	if err != nil {
		t.Fatalf("Create(emptyFmt) returned error: %v", err)
	}
	if emptyFmt.Format != "other" {
		t.Fatalf("Create(emptyFmt) edition.Format = %q, want %q (canonicalized)", emptyFmt.Format, "other")
	}
	emptyFmtRow := findEditionByID(t, ctx, repo, bookBetaID, emptyFmtID)
	if emptyFmtRow.Format != "other" {
		t.Fatalf("re-fetched empty-format edition Format = %q, want %q", emptyFmtRow.Format, "other")
	}

	// --- Create with whitespace-only Format canonicalizes to "other". ---
	wsFmtCreatedAt := models.FromUnixMilli(1_700_000_005_000)
	wsFmt := &models.Edition{
		BookID:    bookBetaID,
		SourceID:  editionsContractSourcePrefix + "ws-fmt",
		Format:    "  ",
		CreatedAt: &wsFmtCreatedAt,
	}
	wsFmtID, err := repo.Create(ctx, wsFmt)
	if err != nil {
		t.Fatalf("Create(wsFmt) returned error: %v", err)
	}
	if wsFmt.Format != "other" {
		t.Fatalf("Create(wsFmt) edition.Format = %q, want %q (canonicalized)", wsFmt.Format, "other")
	}
	wsFmtRow := findEditionByID(t, ctx, repo, bookBetaID, wsFmtID)
	if wsFmtRow.Format != "other" {
		t.Fatalf("re-fetched whitespace-format edition Format = %q, want %q", wsFmtRow.Format, "other")
	}

	// --- Create duplicate (same book + source + canonical format) MUST fail. ---
	dup := &models.Edition{
		BookID:    bookAlphaID,
		SourceID:  editionsContractSourcePrefix + "calibre",
		Format:    "epub", // same canonical key as `calibre` above
		CreatedAt: &calibreCreatedAt,
	}
	dupID, err := repo.Create(ctx, dup)
	if err == nil {
		t.Fatalf("Create(duplicate) returned id=%d, nil err; want UNIQUE constraint failure (Create is not an upsert)", dupID)
	}
	if dupID != 0 {
		t.Errorf("duplicate Create returned id=%d, want 0 on error", dupID)
	}

	// --- Create duplicate via canonicalization collision: Format: "   "
	// canonicalizes to "other" — must collide with the existing emptyFmt
	// row whose Format also canonicalized to "other". Without the
	// canonicalization shared between Create and the partial UNIQUE index,
	// this write would slip past the constraint as a "different" format.
	duplicateID, err := repo.Create(ctx, &models.Edition{
		BookID:   bookBetaID,
		SourceID: editionsContractSourcePrefix + "empty-fmt",
		Format:   "   ",
	})
	if err == nil {
		t.Fatalf("Create with whitespace-only Format should collide with existing 'other' row, got nil error")
	}
	if duplicateID != 0 {
		t.Fatalf("Create on canonicalized-format collision returned id=%d, want 0", duplicateID)
	}

	// --- ListByBookID(alpha) returns the three contract editions in
	// (created_at ASC, id ASC) order. Confirm field round-trip too.
	alphaList, err := repo.ListByBookID(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBookID(alpha) returned error: %v", err)
	}
	if len(alphaList) != 3 {
		t.Fatalf("ListByBookID(alpha) len = %d, want 3", len(alphaList))
	}
	// calibre (1_700_000_001_000) → lt (1_700_000_002_000) → manual (1_700_000_003_000)
	assertEditionFieldsByID(t, alphaList, calibreID, bookAlphaID, editionsContractSourcePrefix+"calibre", "epub", false, "calibre-123", &calibreCreatedAt)
	assertEditionFieldsByID(t, alphaList, ltID, bookAlphaID, editionsContractSourcePrefix+"librarything", "paperback", true, "", &ltCreatedAt)
	assertEditionFieldsByID(t, alphaList, manualID, bookAlphaID, editionsContractSourcePrefix+"manual", "pdf", false, "", &manualCreatedAt)
	if alphaList[0].ID != calibreID || alphaList[1].ID != ltID || alphaList[2].ID != manualID {
		t.Fatalf("ListByBookID(alpha) order = [%d, %d, %d], want [%d, %d, %d] (ORDER BY created_at ASC, id ASC)",
			alphaList[0].ID, alphaList[1].ID, alphaList[2].ID, calibreID, ltID, manualID)
	}

	// --- ListByBookID NULL created_at sorts first ---
	// Inject a row with NULL created_at via the raw writer to pin the
	// "Legacy rows with NULL created_at sort first" docstring contract.
	// The repo.Create path always stamps a created_at, so the only way to
	// land a NULL is through raw SQL. We use a contract-prefixed source so
	// cleanup catches it.
	nullCreatedAtSource := editionsContractSourcePrefix + "legacy"
	insertNullCreatedAtEdition(t, database, bookBetaID, nullCreatedAtSource)
	betaList, err := repo.ListByBookID(ctx, bookBetaID)
	if err != nil {
		t.Fatalf("ListByBookID(beta after NULL created_at insert) returned error: %v", err)
	}
	if len(betaList) != 3 {
		t.Fatalf("ListByBookID(beta) len = %d, want 3", len(betaList))
	}
	if betaList[0].SourceID != nullCreatedAtSource {
		t.Fatalf("ListByBookID(beta)[0].SourceID = %q, want %q (NULL created_at sorts first)", betaList[0].SourceID, nullCreatedAtSource)
	}
	if betaList[0].CreatedAt != nil {
		t.Fatalf("ListByBookID(beta)[0].CreatedAt = %+v, want nil (NULL → nil)", betaList[0].CreatedAt)
	}

	// --- ListByBookID(empty book id) returns nil/empty slice + nil error. ---
	emptyList, err := repo.ListByBookID(ctx, -1)
	if err != nil {
		t.Fatalf("ListByBookID(-1) returned error: %v", err)
	}
	if len(emptyList) != 0 {
		t.Fatalf("ListByBookID(-1) len = %d, want 0", len(emptyList))
	}

	// --- UpsertByBookSourceFormat: empty source_id rejected (same as Create). ---
	for _, sourceID := range []string{"", "   "} {
		id, err := repo.UpsertByBookSourceFormat(ctx, &models.Edition{
			BookID:   bookAlphaID,
			SourceID: sourceID,
			Format:   "epub",
		})
		if err == nil {
			t.Fatalf("UpsertByBookSourceFormat(sourceID=%q) returned id=%d, nil err; want validation error", sourceID, id)
		}
		if id != 0 {
			t.Errorf("UpsertByBookSourceFormat(sourceID=%q) returned id=%d on error; want 0", sourceID, id)
		}
		if !strings.Contains(err.Error(), "source_id") {
			t.Fatalf("UpsertByBookSourceFormat(sourceID=%q) err = %q, want substring %q", sourceID, err.Error(), "source_id")
		}
	}

	// --- UpsertByBookSourceFormat first call inserts a fresh row. ---
	upsertSource := editionsContractSourcePrefix + "upsert"
	firstCreatedAt := models.FromUnixMilli(1_700_000_010_000)
	firstUpsert := &models.Edition{
		BookID:     bookAlphaID,
		SourceID:   upsertSource,
		IsPhysical: true,
		Format:     "hardcover",
		ExternalID: "upsert-first",
		CreatedAt:  &firstCreatedAt,
	}
	upsertID, err := repo.UpsertByBookSourceFormat(ctx, firstUpsert)
	if err != nil {
		t.Fatalf("UpsertByBookSourceFormat(first) returned error: %v", err)
	}
	if upsertID <= 0 {
		t.Fatalf("UpsertByBookSourceFormat(first) id = %d, want > 0", upsertID)
	}
	if firstUpsert.ID != upsertID {
		t.Fatalf("UpsertByBookSourceFormat(first) edition.ID = %d, want %d", firstUpsert.ID, upsertID)
	}

	// --- UpsertByBookSourceFormat second call: same key, different
	// IsPhysical / ExternalID / CreatedAt MUST return the same id and
	// leave the stored row unchanged. This is the "edition identity is
	// fixed at first write" contract.
	secondCreatedAt := models.FromUnixMilli(1_700_000_020_000)
	secondUpsert := &models.Edition{
		BookID:     bookAlphaID,
		SourceID:   upsertSource,
		IsPhysical: false, // intentional mismatch
		Format:     "hardcover",
		ExternalID: "upsert-second",  // intentional mismatch
		CreatedAt:  &secondCreatedAt, // intentional mismatch
	}
	secondID, err := repo.UpsertByBookSourceFormat(ctx, secondUpsert)
	if err != nil {
		t.Fatalf("UpsertByBookSourceFormat(second) returned error: %v", err)
	}
	if secondID != upsertID {
		t.Fatalf("UpsertByBookSourceFormat(second) id = %d, want %d (stable id)", secondID, upsertID)
	}

	// Re-fetch and confirm the stored row still reflects the FIRST write.
	stored := findEditionByID(t, ctx, repo, bookAlphaID, upsertID)
	if !stored.IsPhysical {
		t.Fatalf("upserted edition IsPhysical = false, want true (first-write value preserved)")
	}
	if stored.ExternalID != "upsert-first" {
		t.Fatalf("upserted edition ExternalID = %q, want %q (first-write value preserved)", stored.ExternalID, "upsert-first")
	}
	if stored.CreatedAt == nil {
		t.Fatalf("upserted edition CreatedAt = nil, want first-write timestamp preserved")
	}
	if stored.CreatedAt.Time.UnixMilli() != firstCreatedAt.Time.UnixMilli() {
		t.Fatalf("upserted edition CreatedAt = %d, want %d (first-write value preserved)",
			stored.CreatedAt.Time.UnixMilli(), firstCreatedAt.Time.UnixMilli())
	}

	// --- UpsertByBookSourceFormat first-write-wins for the NULL branch.
	// First call with ExternalID="" stores NULL; a second call with a
	// non-empty ExternalID must NOT mutate the column, so a raw probe of
	// `external_id IS NULL` must still report true. The Go-level read path
	// would convert NULL → "" anyway, so only the raw probe catches a
	// regression that updated the column to the second-call value.
	upsertNullSource := editionsContractSourcePrefix + "upsert-null-ext"
	upsertNullFirstAt := models.FromUnixMilli(1_700_000_011_000)
	upsertNullFirst := &models.Edition{
		BookID:    bookAlphaID,
		SourceID:  upsertNullSource,
		Format:    "epub",
		CreatedAt: &upsertNullFirstAt,
	}
	upsertNullID, err := repo.UpsertByBookSourceFormat(ctx, upsertNullFirst)
	if err != nil {
		t.Fatalf("UpsertByBookSourceFormat(upsert-null first) returned error: %v", err)
	}
	assertEditionExternalIDIsNull(t, database, upsertNullID)

	upsertNullSecondAt := models.FromUnixMilli(1_700_000_012_000)
	upsertNullSecond := &models.Edition{
		BookID:     bookAlphaID,
		SourceID:   upsertNullSource,
		Format:     "epub",
		ExternalID: "should-not-overwrite", // intentional mismatch
		CreatedAt:  &upsertNullSecondAt,
	}
	upsertNullSecondID, err := repo.UpsertByBookSourceFormat(ctx, upsertNullSecond)
	if err != nil {
		t.Fatalf("UpsertByBookSourceFormat(upsert-null second) returned error: %v", err)
	}
	if upsertNullSecondID != upsertNullID {
		t.Fatalf("UpsertByBookSourceFormat(upsert-null second) id = %d, want %d (stable id)", upsertNullSecondID, upsertNullID)
	}
	// Raw probe pins that the second upsert did NOT update external_id.
	assertEditionExternalIDIsNull(t, database, upsertNullID)

	// --- UpsertByBookSourceFormat format canonicalization. Empty,
	// whitespace-only, and "other" must all resolve to the same id.
	canonicalSource := editionsContractSourcePrefix + "canonical"
	canonicalCreatedAt := models.FromUnixMilli(1_700_000_030_000)
	canonicalFirst := &models.Edition{
		BookID:    bookBetaID,
		SourceID:  canonicalSource,
		Format:    "",
		CreatedAt: &canonicalCreatedAt,
	}
	canonicalID, err := repo.UpsertByBookSourceFormat(ctx, canonicalFirst)
	if err != nil {
		t.Fatalf("UpsertByBookSourceFormat(canonical empty) returned error: %v", err)
	}
	if canonicalFirst.Format != "other" {
		t.Fatalf("UpsertByBookSourceFormat(canonical empty) Format = %q, want %q", canonicalFirst.Format, "other")
	}

	canonicalWS := &models.Edition{
		BookID:   bookBetaID,
		SourceID: canonicalSource,
		Format:   "   ",
	}
	canonicalWSID, err := repo.UpsertByBookSourceFormat(ctx, canonicalWS)
	if err != nil {
		t.Fatalf("UpsertByBookSourceFormat(canonical whitespace) returned error: %v", err)
	}
	if canonicalWSID != canonicalID {
		t.Fatalf("UpsertByBookSourceFormat(canonical whitespace) id = %d, want %d", canonicalWSID, canonicalID)
	}

	canonicalOther := &models.Edition{
		BookID:   bookBetaID,
		SourceID: canonicalSource,
		Format:   "other",
	}
	canonicalOtherID, err := repo.UpsertByBookSourceFormat(ctx, canonicalOther)
	if err != nil {
		t.Fatalf("UpsertByBookSourceFormat(canonical 'other') returned error: %v", err)
	}
	if canonicalOtherID != canonicalID {
		t.Fatalf("UpsertByBookSourceFormat(canonical 'other') id = %d, want %d", canonicalOtherID, canonicalID)
	}

	// --- DeleteByBookAndSource removes only the (book, source) match. ---
	n, err := repo.DeleteByBookAndSource(ctx, bookAlphaID, editionsContractSourcePrefix+"calibre")
	if err != nil {
		t.Fatalf("DeleteByBookAndSource(alpha, calibre) returned error: %v", err)
	}
	if n != 1 {
		t.Fatalf("DeleteByBookAndSource(alpha, calibre) = %d, want 1", n)
	}

	// Other source editions on the same book survive.
	alphaListAfterDelete, err := repo.ListByBookID(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBookID(alpha after DeleteByBookAndSource) returned error: %v", err)
	}
	for _, ed := range alphaListAfterDelete {
		if ed.ID == calibreID {
			t.Fatalf("calibre edition (id=%d) survived DeleteByBookAndSource(alpha, calibre)", calibreID)
		}
		if ed.SourceID == editionsContractSourcePrefix+"calibre" {
			t.Fatalf("edition with deleted source survived: %+v", ed)
		}
	}

	// After DeleteByBookAndSource removed the (calibre, calibreID) row, a
	// subsequent UpsertByBookSourceFormat with the same key must create a
	// NEW row (not return the deleted id). The re-sync paths rely on this
	// contract — a connector that wipes its prior contribution and
	// re-writes it must land on a fresh edition id rather than resurrecting
	// the tombstone.
	//
	// Load-bearing test ordering: this exercise runs AFTER several later
	// inserts (canonical-format collisions, upsert NULL probes, NULL
	// created_at row, decoy), so calibreID is no longer the highest rowid.
	// SQLite without AUTOINCREMENT could otherwise re-use the just-freed
	// rowid as max(rowid)+1 immediately after a delete. Postgres IDENTITY
	// columns never re-use ids. Reordering this block earlier would break
	// the SQLite path under that algorithm.
	recreatedCalibreCreatedAt := models.FromUnixMilli(1_700_000_001_500)
	recreatedCalibre := &models.Edition{
		BookID:     bookAlphaID,
		SourceID:   editionsContractSourcePrefix + "calibre",
		IsPhysical: false,
		Format:     "epub",
		ExternalID: "calibre-recreated",
		CreatedAt:  &recreatedCalibreCreatedAt,
	}
	recreatedID, err := repo.UpsertByBookSourceFormat(ctx, recreatedCalibre)
	if err != nil {
		t.Fatalf("UpsertByBookSourceFormat(recreated calibre) returned error: %v", err)
	}
	if recreatedID == calibreID {
		t.Fatalf("recreated edition id = %d, want != %d (deleted id should not be re-used)", recreatedID, calibreID)
	}

	// --- DeleteByBookAndSource on missing pair → 0 rows, nil error. ---
	n, err = repo.DeleteByBookAndSource(ctx, bookAlphaID, "missing.source")
	if err != nil {
		t.Fatalf("DeleteByBookAndSource(alpha, missing.source) returned error: %v, want nil (documented zero-rows-affected behavior)", err)
	}
	if n != 0 {
		t.Fatalf("DeleteByBookAndSource(alpha, missing.source) = %d, want 0", n)
	}
	n, err = repo.DeleteByBookAndSource(ctx, -1, "missing.source")
	if err != nil {
		t.Fatalf("DeleteByBookAndSource(-1, missing.source) returned error: %v, want nil", err)
	}
	if n != 0 {
		t.Fatalf("DeleteByBookAndSource(-1, missing.source) = %d, want 0", n)
	}

	// --- Decoy isolation: the decoy edition must survive every Delete on
	// the contract book and never appear in contract ListByBookID. ---
	decoyList, err := repo.ListByBookID(ctx, decoyBookID)
	if err != nil {
		t.Fatalf("ListByBookID(decoy book) returned error: %v", err)
	}
	if len(decoyList) != 1 {
		t.Fatalf("ListByBookID(decoy book) len = %d, want 1 (decoy edition must survive)", len(decoyList))
	}
	if decoyList[0].SourceID != editionsContractDecoySource {
		t.Fatalf("decoy edition SourceID = %q, want %q", decoyList[0].SourceID, editionsContractDecoySource)
	}
	contractList, err := repo.ListByBookID(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBookID(alpha) for decoy isolation check returned error: %v", err)
	}
	for _, ed := range contractList {
		if ed.SourceID == editionsContractDecoySource {
			t.Fatalf("decoy edition (source=%q) leaked into contract book list: %+v", ed.SourceID, ed)
		}
	}
}

// createEditionsContractBook seeds a contract book. Source is "manual",
// MediaType is unknown — the dedupe / list paths don't filter on them
// here, but the migration-baked CHECK constraint on books.source requires
// a recognized literal.
func createEditionsContractBook(t *testing.T, database *DB, title string) int64 {
	t.Helper()
	return createEditionsContractBookWithTitle(t, database, title)
}

func createEditionsContractBookWithTitle(t *testing.T, database *DB, title string) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		title,
		"manual",
		models.MediaTypeUnknown,
		int64(1_700_000_000_000),
		int64(1_700_000_000_000),
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating editions contract book %q: %v", title, err)
	}
	return id
}

// insertNullCreatedAtEdition writes a row with NULL created_at using raw
// SQL because repo.Create stamps the column. Used to pin the
// "Legacy rows with NULL created_at sort first" docstring contract.
func insertNullCreatedAtEdition(t *testing.T, database *DB, bookID int64, sourceID string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, ?, ?, ?, ?, NULL)`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; edition fields are still bound as parameters
	if _, err := database.Writer().ExecContext(
		context.Background(),
		query,
		bookID, sourceID, int64(0), "audiobook", nil,
	); err != nil {
		t.Fatalf("inserting NULL created_at edition: %v", err)
	}
}

// findEditionByID searches the result of ListByBookID for a row with the
// given id and fails the test if it's missing.
func findEditionByID(t *testing.T, ctx context.Context, repo *EditionsRepository, bookID, id int64) models.Edition {
	t.Helper()

	list, err := repo.ListByBookID(ctx, bookID)
	if err != nil {
		t.Fatalf("findEditionByID(book=%d, id=%d) ListByBookID error: %v", bookID, id, err)
	}
	for _, ed := range list {
		if ed.ID == id {
			return ed
		}
	}
	t.Fatalf("findEditionByID(book=%d, id=%d) not found in list %+v", bookID, id, list)
	return models.Edition{}
}

// assertEditionFieldsByID locates an edition by id in a list and pins
// every field the contract cares about: Format, IsPhysical, ExternalID,
// SourceID, BookID, and CreatedAt. ID equality is intentionally skipped —
// callers pass the id they are looking for, not an expected struct.
// Source-side NULL probes are handled separately by
// assertEditionExternalIDIsNull / assertEditionExternalIDNotNull, which
// pin the raw NULL/non-NULL column state that the model-level read path
// converts to "".
func assertEditionFieldsByID(t *testing.T, list []models.Edition, id int64, wantBookID int64, wantSourceID, wantFormat string, wantIsPhysical bool, wantExternalID string, wantCreatedAt *models.UnixTime) {
	t.Helper()
	for _, ed := range list {
		if ed.ID != id {
			continue
		}
		if ed.BookID != wantBookID {
			t.Fatalf("edition id=%d BookID = %d, want %d", id, ed.BookID, wantBookID)
		}
		if ed.SourceID != wantSourceID {
			t.Fatalf("edition id=%d SourceID = %q, want %q", id, ed.SourceID, wantSourceID)
		}
		if ed.Format != wantFormat {
			t.Fatalf("edition id=%d Format = %q, want %q", id, ed.Format, wantFormat)
		}
		if ed.IsPhysical != wantIsPhysical {
			t.Fatalf("edition id=%d IsPhysical = %v, want %v", id, ed.IsPhysical, wantIsPhysical)
		}
		if ed.ExternalID != wantExternalID {
			t.Fatalf("edition id=%d ExternalID = %q, want %q", id, ed.ExternalID, wantExternalID)
		}
		switch {
		case wantCreatedAt == nil && ed.CreatedAt != nil:
			t.Fatalf("edition id=%d CreatedAt = %+v, want nil", id, ed.CreatedAt)
		case wantCreatedAt != nil && ed.CreatedAt == nil:
			t.Fatalf("edition id=%d CreatedAt = nil, want %+v", id, wantCreatedAt)
		case wantCreatedAt != nil && ed.CreatedAt != nil:
			if ed.CreatedAt.Time.UnixMilli() != wantCreatedAt.Time.UnixMilli() {
				t.Fatalf("edition id=%d CreatedAt = %d, want %d",
					id, ed.CreatedAt.Time.UnixMilli(), wantCreatedAt.Time.UnixMilli())
			}
		}
		return
	}
	t.Fatalf("edition id=%d not found in list %+v", id, list)
}

// assertEditionExternalIDIsNull probes the raw external_id column. The
// repository writes NULL when the caller passes an empty or
// whitespace-only ExternalID; the read path then resolves NULL back to ""
// through sql.NullString, so a regression that wrote the empty string
// verbatim would still pass a Go-level field comparison. Pinning the raw
// column closes that gap.
func assertEditionExternalIDIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT external_id IS NULL FROM editions WHERE id = ?`)
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertEditionExternalIDIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("editions.external_id for id %d is non-NULL, want NULL (empty/whitespace-only writes NULL)", id)
	}
}

// assertEditionExternalIDNotNull is the complement of
// assertEditionExternalIDIsNull: it pins the non-empty branch of the write
// path so both branches are exercised by the contract.
func assertEditionExternalIDNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT external_id IS NULL FROM editions WHERE id = ?`)
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertEditionExternalIDNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("editions.external_id for id %d is NULL, want non-NULL stored value", id)
	}
}

// assertEditionIsPhysicalIs reads the raw is_physical column and asserts it
// matches the expected int64 (0 or 1). The repo decodes the column to a Go
// bool on read, so only a raw probe catches a regression that would write
// the wrong integer literal (or, on Postgres, the wrong boolean encoding).
func assertEditionIsPhysicalIs(t *testing.T, database *DB, id int64, want int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT is_physical FROM editions WHERE id = ?`)
	var got int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&got); err != nil {
		t.Fatalf("assertEditionIsPhysicalIs(%d) returned error: %v", id, err)
	}
	if got != want {
		t.Fatalf("editions.is_physical for id %d = %d, want %d", id, got, want)
	}
}
