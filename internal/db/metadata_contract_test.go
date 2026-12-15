package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	metadataContractSlug                   = "metadata"
	metadataContractBookTitlePrefix        = "Contract Metadata Book "
	metadataContractMissingIdentifierValue = "contract-missing-value"
)

// TestMetadataRepositoryContract exercises MetadataRepository against
// both SQLite (locally) and the CI-provisioned Postgres service via the
// shared repository contract harness. The slice pins the documented
// behaviors of the dual-DB conversion that replaced last_insert_id
// `RETURNING id` and routed every statement through the dialect
// placeholder rewriter.
func TestMetadataRepositoryContract(t *testing.T) {
	runRepositoryContract(t, metadataContractSlug, func(t *testing.T, database *DB) {
		cleanMetadataContractTables(t, database)
		t.Cleanup(func() {
			cleanMetadataContractTables(t, database)
		})
		runMetadataRepositoryContract(t, database)
	})
}

// cleanMetadataContractTables removes every contract-tagged row this
// slice might have written. Both metadata_sources and identifiers
// declare ON DELETE CASCADE on book_id, so deleting books with the
// contract-tagged title prefix takes the dependent rows out with them.
func cleanMetadataContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, metadataContractSlug, "")

	query := database.Dialect().RewritePlaceholders("DELETE FROM books WHERE title LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, metadataContractBookTitlePrefix+"%"); err != nil {
		t.Fatalf("cleaning metadata contract books with %q: %v", query, err)
	}
}

func runMetadataRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewMetadataRepository(database)

	const missingBookID int64 = -1

	// --- MetadataSource lifecycle --------------------------------------

	alpha := createMetadataContractBook(t, database, "Alpha")

	// Missing-book lookup returns empty slice + nil error.
	if got, err := repo.GetSourcesByBookID(ctx, missingBookID); err != nil {
		t.Fatalf("GetSourcesByBookID(missing) returned error: %v", err)
	} else if len(got) != 0 {
		t.Fatalf("GetSourcesByBookID(missing) = %+v, want empty", got)
	}

	// CreateSource happy path: populated ExternalID and RawData.
	first := &models.MetadataSource{
		BookID:     alpha,
		Source:     "openlibrary",
		ExternalID: "OL123W",
		FetchedAt:  models.FromUnixMilli(1_700_000_000_000),
		RawData:    `{"key":"value"}`,
	}
	firstID, err := repo.CreateSource(ctx, first)
	if err != nil {
		t.Fatalf("CreateSource(first) returned error: %v", err)
	}
	if firstID <= 0 {
		t.Fatalf("CreateSource(first) id = %d, want > 0", firstID)
	}
	if first.ID != firstID {
		t.Fatalf("CreateSource(first) src.ID = %d, want %d", first.ID, firstID)
	}
	// Raw probe pins the on-disk NOT-NULL branch of nullString for both
	// columns: a regression that wrote "" instead would still survive a
	// Go-level equality check against an empty string via sql.NullString,
	// so the probe is the only thing that catches it.
	assertMetadataSourceExternalIDNotNULL(t, database, firstID)
	assertMetadataSourceRawDataNotNULL(t, database, firstID)

	// CreateSource with empty ExternalID and empty RawData round-trips
	// through nullString as NULL on disk and as "" in Go.
	nullable := &models.MetadataSource{
		BookID:    alpha,
		Source:    "google",
		FetchedAt: models.FromUnixMilli(1_700_000_000_500),
	}
	nullableID, err := repo.CreateSource(ctx, nullable)
	if err != nil {
		t.Fatalf("CreateSource(nullable) returned error: %v", err)
	}
	if nullableID <= 0 {
		t.Fatalf("CreateSource(nullable) id = %d, want > 0", nullableID)
	}
	if nullable.ID != nullableID {
		t.Fatalf("CreateSource(nullable) src.ID = %d, want %d", nullable.ID, nullableID)
	}
	assertMetadataSourceExternalIDIsNULL(t, database, nullableID)
	assertMetadataSourceRawDataIsNULL(t, database, nullableID)

	// Re-fetch via GetSourcesByBookID and assert NULL columns surface as
	// "" via sql.NullString.String.
	gotSources, err := repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha) returned error: %v", err)
	}
	if len(gotSources) != 2 {
		t.Fatalf("GetSourcesByBookID(alpha) len = %d, want 2 (rows=%+v)", len(gotSources), gotSources)
	}
	// Rows come back ordered by id ASC; first row is the populated row,
	// second row is the nullable row. Pin both ordering and field
	// fidelity.
	if gotSources[0].ID >= gotSources[1].ID {
		t.Fatalf("GetSourcesByBookID(alpha) not ordered by id ASC: got ids [%d, %d]", gotSources[0].ID, gotSources[1].ID)
	}
	assertMetadataSourceFields(t, &gotSources[0], first)
	assertMetadataSourceFields(t, &gotSources[1], nullable)

	// Duplicate Source on the same book is allowed (no UNIQUE constraint).
	duplicate := &models.MetadataSource{
		BookID:     alpha,
		Source:     "openlibrary",
		ExternalID: "OL456W",
		FetchedAt:  models.FromUnixMilli(1_700_000_001_000),
		RawData:    `{"dup":true}`,
	}
	if _, err := repo.CreateSource(ctx, duplicate); err != nil {
		t.Fatalf("CreateSource(duplicate openlibrary on alpha) returned error: %v", err)
	}

	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after dup) returned error: %v", err)
	}
	if len(gotSources) != 3 {
		t.Fatalf("GetSourcesByBookID(alpha after dup) len = %d, want 3 (rows=%+v)", len(gotSources), gotSources)
	}
	// Strictly ascending ids.
	for i := 1; i < len(gotSources); i++ {
		if gotSources[i-1].ID >= gotSources[i].ID {
			t.Fatalf("GetSourcesByBookID(alpha) ids not strictly ascending at index %d: %d >= %d",
				i, gotSources[i-1].ID, gotSources[i].ID)
		}
	}

	// Cross-book isolation: beta source must not leak into alpha results.
	beta := createMetadataContractBook(t, database, "Beta")
	betaSource := &models.MetadataSource{
		BookID:     beta,
		Source:     "manual",
		ExternalID: "beta-ext",
		FetchedAt:  models.FromUnixMilli(1_700_000_002_000),
		RawData:    `{"beta":1}`,
	}
	if _, err := repo.CreateSource(ctx, betaSource); err != nil {
		t.Fatalf("CreateSource(betaSource) returned error: %v", err)
	}

	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after beta) returned error: %v", err)
	}
	if len(gotSources) != 3 {
		t.Fatalf("GetSourcesByBookID(alpha after beta) len = %d, want 3 (cross-book leak?)", len(gotSources))
	}
	for _, s := range gotSources {
		if s.BookID != alpha {
			t.Fatalf("GetSourcesByBookID(alpha) included row with BookID=%d, want all alpha=%d", s.BookID, alpha)
		}
	}

	// ReplaceSourcesByBookID happy path: replace alpha's sources with a
	// fresh slice of three sources. Old rows disappear, new rows are
	// present, beta survives untouched. The third entry has empty
	// ExternalID AND empty RawData so the prepared insert loop's
	// nullString application is pinned with a raw on-disk NULL probe —
	// otherwise dropping nullString from the loop body would be
	// invisible to a Go-level equality check via sql.NullString.
	replacement := []*models.MetadataSource{
		{
			BookID:     alpha,
			Source:     "google",
			ExternalID: "g-ext",
			FetchedAt:  models.FromUnixMilli(1_700_000_003_000),
			RawData:    `{"r":1}`,
		},
		{
			BookID:     alpha,
			Source:     "manual",
			ExternalID: "m-ext",
			FetchedAt:  models.FromUnixMilli(1_700_000_004_000),
			RawData:    `{"r":2}`,
		},
		{
			BookID:    alpha,
			Source:    "isbndb",
			FetchedAt: models.FromUnixMilli(1_700_000_004_500),
		},
	}
	if err := repo.ReplaceSourcesByBookID(ctx, alpha, replacement); err != nil {
		t.Fatalf("ReplaceSourcesByBookID(alpha, replacement) returned error: %v", err)
	}
	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after replace) returned error: %v", err)
	}
	if len(gotSources) != 3 {
		t.Fatalf("GetSourcesByBookID(alpha after replace) len = %d, want 3 (rows=%+v)", len(gotSources), gotSources)
	}
	// Strictly ascending ids — pins the ORDER BY id ASC contract across
	// every prepared-insert row.
	for i := 1; i < len(gotSources); i++ {
		if gotSources[i-1].ID >= gotSources[i].ID {
			t.Fatalf("GetSourcesByBookID(alpha after replace) ids not strictly ascending at index %d: %d >= %d",
				i, gotSources[i-1].ID, gotSources[i].ID)
		}
	}
	// Pin BookID, Source, ExternalID, FetchedAt, and RawData on every
	// replacement row so a regression that dropped nullString from the
	// prepared insert loop, or scrambled column binding, would be caught.
	assertMetadataSourceFields(t, &gotSources[0], replacement[0])
	assertMetadataSourceFields(t, &gotSources[1], replacement[1])
	assertMetadataSourceFields(t, &gotSources[2], replacement[2])
	// Raw on-disk NULL probe for the empty-fields replacement row pins
	// the prepared insert loop's nullString application.
	assertMetadataSourceExternalIDIsNULL(t, database, gotSources[2].ID)
	assertMetadataSourceRawDataIsNULL(t, database, gotSources[2].ID)
	// The old openlibrary rows must be gone.
	for _, s := range gotSources {
		if s.Source == "openlibrary" {
			t.Fatalf("ReplaceSourcesByBookID failed to delete prior openlibrary rows: %+v", s)
		}
	}
	// Beta source must survive the alpha replace.
	betaAfterReplace, err := repo.GetSourcesByBookID(ctx, beta)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(beta after alpha replace) returned error: %v", err)
	}
	if len(betaAfterReplace) != 1 {
		t.Fatalf("GetSourcesByBookID(beta after alpha replace) len = %d, want 1", len(betaAfterReplace))
	}
	if betaAfterReplace[0].Source != "manual" || betaAfterReplace[0].ExternalID != "beta-ext" {
		t.Fatalf("beta source clobbered by alpha replace: %+v", betaAfterReplace[0])
	}

	// ReplaceSourcesByBookID owns the parent book id. A stale or sparse
	// child payload must not attach replacements to another book after the
	// target parent's rows have been deleted.
	mismatchedReplacement := []*models.MetadataSource{
		{
			BookID:     beta,
			Source:     "openlibrary",
			ExternalID: "mismatched-ext",
			FetchedAt:  models.FromUnixMilli(1_700_000_005_000),
			RawData:    `{"r":3}`,
		},
	}
	if err := repo.ReplaceSourcesByBookID(ctx, alpha, mismatchedReplacement); err != nil {
		t.Fatalf("ReplaceSourcesByBookID(alpha, mismatchedReplacement) returned error: %v", err)
	}
	if mismatchedReplacement[0].BookID != alpha {
		t.Fatalf("ReplaceSourcesByBookID did not normalize child BookID: got %d want %d", mismatchedReplacement[0].BookID, alpha)
	}
	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after mismatched replace) returned error: %v", err)
	}
	if len(gotSources) != 1 || gotSources[0].BookID != alpha || gotSources[0].ExternalID != "mismatched-ext" {
		t.Fatalf("alpha mismatched replacement rows = %+v, want one normalized alpha row", gotSources)
	}
	betaAfterMismatch, err := repo.GetSourcesByBookID(ctx, beta)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(beta after mismatched replace) returned error: %v", err)
	}
	if len(betaAfterMismatch) != 1 || betaAfterMismatch[0].ExternalID != "beta-ext" {
		t.Fatalf("mismatched replacement leaked into beta rows: %+v", betaAfterMismatch)
	}

	// ReplaceSourcesByBookID(empty slice) deletes all of alpha's sources.
	if err := repo.ReplaceSourcesByBookID(ctx, alpha, []*models.MetadataSource{}); err != nil {
		t.Fatalf("ReplaceSourcesByBookID(alpha, empty) returned error: %v", err)
	}
	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after empty replace) returned error: %v", err)
	}
	if len(gotSources) != 0 {
		t.Fatalf("GetSourcesByBookID(alpha after empty replace) = %+v, want empty", gotSources)
	}
	// Beta still untouched.
	betaAfterEmpty, err := repo.GetSourcesByBookID(ctx, beta)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(beta after empty alpha replace) returned error: %v", err)
	}
	if len(betaAfterEmpty) != 1 {
		t.Fatalf("GetSourcesByBookID(beta after empty alpha replace) len = %d, want 1", len(betaAfterEmpty))
	}

	// ReplaceSourcesByBookID insert-only path: empty prior, non-empty new.
	// Pins that a regression which gated the inner DELETE on
	// len(sources) > 0 (or otherwise short-circuited the insert path when
	// the prior was empty) would be caught.
	insertOnly := []*models.MetadataSource{
		{
			BookID:     alpha,
			Source:     "google",
			ExternalID: "io-ext-1",
			FetchedAt:  models.FromUnixMilli(1_700_000_004_700),
			RawData:    `{"io":1}`,
		},
		{
			BookID:     alpha,
			Source:     "manual",
			ExternalID: "io-ext-2",
			FetchedAt:  models.FromUnixMilli(1_700_000_004_800),
			RawData:    `{"io":2}`,
		},
	}
	if err := repo.ReplaceSourcesByBookID(ctx, alpha, insertOnly); err != nil {
		t.Fatalf("ReplaceSourcesByBookID(alpha, insertOnly) returned error: %v", err)
	}
	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after insertOnly) returned error: %v", err)
	}
	if len(gotSources) != len(insertOnly) {
		t.Fatalf("GetSourcesByBookID(alpha after insertOnly) len = %d, want %d (rows=%+v)",
			len(gotSources), len(insertOnly), gotSources)
	}
	for i := range insertOnly {
		assertMetadataSourceFields(t, &gotSources[i], insertOnly[i])
	}
	// Collapse back to empty so the rollback test below begins from a
	// known-empty state.
	if err := repo.ReplaceSourcesByBookID(ctx, alpha, []*models.MetadataSource{}); err != nil {
		t.Fatalf("ReplaceSourcesByBookID(alpha, empty after insertOnly) returned error: %v", err)
	}
	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after collapse) returned error: %v", err)
	}
	if len(gotSources) != 0 {
		t.Fatalf("GetSourcesByBookID(alpha after collapse) = %+v, want empty", gotSources)
	}

	// ReplaceSourcesByBookID transaction-rollback contract: a slice with
	// a disallowed Source value must fail and leave the prior state
	// (empty alpha) intact — the inner DELETE must NOT be observable
	// after the rollback. Re-seed alpha with a known marker first so we
	// can assert the seed survives the failed call.
	seed := &models.MetadataSource{
		BookID:     alpha,
		Source:     "isbndb",
		ExternalID: "seed",
		FetchedAt:  models.FromUnixMilli(1_700_000_005_000),
		RawData:    `{"seed":true}`,
	}
	if _, err := repo.CreateSource(ctx, seed); err != nil {
		t.Fatalf("CreateSource(seed before rollback test) returned error: %v", err)
	}
	rollbackSlice := []*models.MetadataSource{
		{
			BookID:    alpha,
			Source:    "google",
			FetchedAt: models.FromUnixMilli(1_700_000_006_000),
		},
		{
			BookID:    alpha,
			Source:    "not_in_check",
			FetchedAt: models.FromUnixMilli(1_700_000_007_000),
		},
	}
	if err := repo.ReplaceSourcesByBookID(ctx, alpha, rollbackSlice); err == nil {
		t.Fatalf("ReplaceSourcesByBookID with disallowed source returned nil error; want CHECK violation")
	}
	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after rollback) returned error: %v", err)
	}
	if len(gotSources) != 1 {
		t.Fatalf("GetSourcesByBookID(alpha after rollback) len = %d, want 1 (seed); rollback failed (rows=%+v)",
			len(gotSources), gotSources)
	}
	if gotSources[0].Source != "isbndb" || gotSources[0].ExternalID != "seed" {
		t.Fatalf("seed clobbered by failed ReplaceSourcesByBookID: %+v", gotSources[0])
	}
	// Beta cross-book contract: a rollback in alpha's transaction must
	// not touch beta. A regression that DELETEd from a wider scope and
	// rolled back would still be caught by re-fetching beta here.
	betaAfterRollback, err := repo.GetSourcesByBookID(ctx, beta)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(beta after alpha rollback) returned error: %v", err)
	}
	if len(betaAfterRollback) != 1 {
		t.Fatalf("GetSourcesByBookID(beta after alpha rollback) len = %d, want 1", len(betaAfterRollback))
	}
	if betaAfterRollback[0].Source != "manual" || betaAfterRollback[0].ExternalID != "beta-ext" {
		t.Fatalf("beta source clobbered by failed alpha ReplaceSourcesByBookID: %+v", betaAfterRollback[0])
	}

	// DeleteSourcesByBookID(alpha) returns nil; alpha is empty afterward.
	// Pre-seed an additional row so alpha has >= 2 rows before the
	// Delete; the pre-count assertion below pins that Delete actually
	// wipes multiple rows, not zero.
	extraSeed := &models.MetadataSource{
		BookID:     alpha,
		Source:     "google",
		ExternalID: "delete-seed",
		FetchedAt:  models.FromUnixMilli(1_700_000_007_500),
		RawData:    `{"delete":true}`,
	}
	if _, err := repo.CreateSource(ctx, extraSeed); err != nil {
		t.Fatalf("CreateSource(extraSeed before delete test) returned error: %v", err)
	}
	preDeleteSources, err := repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha pre-delete) returned error: %v", err)
	}
	if len(preDeleteSources) < 2 {
		t.Fatalf("GetSourcesByBookID(alpha pre-delete) len = %d, want >= 2 (rows=%+v)",
			len(preDeleteSources), preDeleteSources)
	}
	if err := repo.DeleteSourcesByBookID(ctx, alpha); err != nil {
		t.Fatalf("DeleteSourcesByBookID(alpha) returned error: %v", err)
	}
	gotSources, err = repo.GetSourcesByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetSourcesByBookID(alpha after delete) returned error: %v", err)
	}
	if len(gotSources) != 0 {
		t.Fatalf("GetSourcesByBookID(alpha after delete) = %+v, want empty", gotSources)
	}

	// DeleteSourcesByBookID on a missing book id returns nil (no
	// ErrNotFound — the method just runs DELETE without checking
	// affected rows; this pins that documented behavior).
	if err := repo.DeleteSourcesByBookID(ctx, missingBookID); err != nil {
		t.Fatalf("DeleteSourcesByBookID(missing) returned error = %v, want nil (no ErrNotFound contract)", err)
	}

	// --- Identifier lifecycle ------------------------------------------

	// GetIdentifierByTypeAndValue on a missing tuple returns ErrNotFound.
	if got, err := repo.GetIdentifierByTypeAndValue(ctx, "isbn13", metadataContractMissingIdentifierValue); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetIdentifierByTypeAndValue(missing) error = %v, want ErrNotFound (got=%+v)", err, got)
	}

	// GetIdentifiersByBookID on a missing book id returns empty + nil.
	if got, err := repo.GetIdentifiersByBookID(ctx, missingBookID); err != nil {
		t.Fatalf("GetIdentifiersByBookID(missing) returned error: %v", err)
	} else if len(got) != 0 {
		t.Fatalf("GetIdentifiersByBookID(missing) = %+v, want empty", got)
	}

	// CreateIdentifier happy path on alpha.
	identAlpha := &models.Identifier{
		BookID: alpha,
		Type:   "isbn13",
		Value:  "9780000000001",
	}
	identAlphaID, err := repo.CreateIdentifier(ctx, identAlpha)
	if err != nil {
		t.Fatalf("CreateIdentifier(identAlpha) returned error: %v", err)
	}
	if identAlphaID <= 0 {
		t.Fatalf("CreateIdentifier(identAlpha) id = %d, want > 0", identAlphaID)
	}
	if identAlpha.ID != identAlphaID {
		t.Fatalf("CreateIdentifier(identAlpha) ident.ID = %d, want %d", identAlpha.ID, identAlphaID)
	}

	// Duplicate (book_id, type, value) tuple rejected, no ID populated.
	collider := &models.Identifier{
		BookID: alpha,
		Type:   "isbn13",
		Value:  "9780000000001",
	}
	if _, err := repo.CreateIdentifier(ctx, collider); err == nil {
		t.Fatalf("CreateIdentifier(collider) returned nil error, want UNIQUE constraint failure")
	}
	if collider.ID != 0 {
		t.Fatalf("CreateIdentifier(collider) populated ID = %d, want 0 (Create is not an upsert)", collider.ID)
	}

	// Same value on a different book is accepted (UNIQUE is
	// (book_id, type, value), not (type, value)). Use a different value
	// to keep GetIdentifierByTypeAndValue lookups deterministic.
	identBeta := &models.Identifier{
		BookID: beta,
		Type:   "isbn13",
		Value:  "9780000000002",
	}
	identBetaID, err := repo.CreateIdentifier(ctx, identBeta)
	if err != nil {
		t.Fatalf("CreateIdentifier(identBeta different value) returned error: %v", err)
	}
	if identBetaID <= 0 {
		t.Fatalf("CreateIdentifier(identBeta) id = %d, want > 0", identBetaID)
	}
	if identBeta.ID != identBetaID {
		t.Fatalf("CreateIdentifier(identBeta) ident.ID = %d, want %d", identBeta.ID, identBetaID)
	}

	// Also pin that the SAME value on a different book is accepted.
	identBetaSameValue := &models.Identifier{
		BookID: beta,
		Type:   "isbn10",
		Value:  "shared-value",
	}
	identBetaSameValueID, err := repo.CreateIdentifier(ctx, identBetaSameValue)
	if err != nil {
		t.Fatalf("CreateIdentifier(identBetaSameValue) returned error: %v", err)
	}
	if identBetaSameValueID <= 0 {
		t.Fatalf("CreateIdentifier(identBetaSameValue) id = %d, want > 0", identBetaSameValueID)
	}
	if identBetaSameValue.ID != identBetaSameValueID {
		t.Fatalf("CreateIdentifier(identBetaSameValue) ident.ID = %d, want %d", identBetaSameValue.ID, identBetaSameValueID)
	}
	identAlphaSameValue := &models.Identifier{
		BookID: alpha,
		Type:   "isbn10",
		Value:  "shared-value",
	}
	identAlphaSameValueID, err := repo.CreateIdentifier(ctx, identAlphaSameValue)
	if err != nil {
		t.Fatalf("CreateIdentifier(identAlphaSameValue) returned error: %v (UNIQUE is (book_id, type, value), not (type, value))", err)
	}
	if identAlphaSameValueID <= 0 {
		t.Fatalf("CreateIdentifier(identAlphaSameValue) id = %d, want > 0", identAlphaSameValueID)
	}
	if identAlphaSameValue.ID != identAlphaSameValueID {
		t.Fatalf("CreateIdentifier(identAlphaSameValue) ident.ID = %d, want %d", identAlphaSameValue.ID, identAlphaSameValueID)
	}

	// GetIdentifierByTypeAndValue returns the matching row by (type,value).
	gotAlphaIdent, err := repo.GetIdentifierByTypeAndValue(ctx, "isbn13", "9780000000001")
	if err != nil {
		t.Fatalf("GetIdentifierByTypeAndValue(alpha) returned error: %v", err)
	}
	if gotAlphaIdent == nil || gotAlphaIdent.BookID != alpha {
		t.Fatalf("GetIdentifierByTypeAndValue(alpha) = %+v, want BookID=%d", gotAlphaIdent, alpha)
	}
	gotBetaIdent, err := repo.GetIdentifierByTypeAndValue(ctx, "isbn13", "9780000000002")
	if err != nil {
		t.Fatalf("GetIdentifierByTypeAndValue(beta) returned error: %v", err)
	}
	if gotBetaIdent == nil || gotBetaIdent.BookID != beta {
		t.Fatalf("GetIdentifierByTypeAndValue(beta) = %+v, want BookID=%d", gotBetaIdent, beta)
	}

	// GetIdentifiersByBookID(alpha) returns identifiers ordered by id ASC.
	// alpha has identAlpha (id1) and identAlphaSameValue (id2).
	alphaIdents, err := repo.GetIdentifiersByBookID(ctx, alpha)
	if err != nil {
		t.Fatalf("GetIdentifiersByBookID(alpha) returned error: %v", err)
	}
	if len(alphaIdents) != 2 {
		t.Fatalf("GetIdentifiersByBookID(alpha) len = %d, want 2 (rows=%+v)", len(alphaIdents), alphaIdents)
	}
	if alphaIdents[0].ID >= alphaIdents[1].ID {
		t.Fatalf("GetIdentifiersByBookID(alpha) not ordered by id ASC: ids [%d, %d]",
			alphaIdents[0].ID, alphaIdents[1].ID)
	}
	wantAlphaIdent0 := *identAlpha
	wantAlphaIdent1 := *identAlphaSameValue
	assertIdentifierFields(t, &alphaIdents[0], &wantAlphaIdent0)
	assertIdentifierFields(t, &alphaIdents[1], &wantAlphaIdent1)
	if got, err := repo.GetIdentifiersByBookIDs(ctx, nil); err != nil {
		t.Fatalf("GetIdentifiersByBookIDs(nil) returned error: %v", err)
	} else if got == nil || len(got) != 0 {
		t.Fatalf("GetIdentifiersByBookIDs(nil) = %+v, want non-nil empty map", got)
	}
	identsByBook, err := repo.GetIdentifiersByBookIDs(ctx, []int64{beta, alpha, beta, missingBookID})
	if err != nil {
		t.Fatalf("GetIdentifiersByBookIDs(unsorted with duplicate and missing) returned error: %v", err)
	}
	assertIdentifierMap(t, identsByBook, alpha, []*models.Identifier{identAlpha, identAlphaSameValue})
	assertIdentifierMap(t, identsByBook, beta, []*models.Identifier{identBeta, identBetaSameValue})
	assertIdentifierMap(t, identsByBook, missingBookID, nil)

	// --- ON DELETE CASCADE behavior on book delete --------------------
	//
	// Create a fresh contract book and populate it with one
	// metadata_sources row AND one identifiers row. Directly DELETE the
	// book via a dialect-routed DELETE FROM books WHERE id = ? and pin
	// that both child rows disappear via the repository read paths.
	// This pins that ON DELETE CASCADE actually fires for both child
	// tables on both dialects (SQLite and Postgres).
	cascade := createMetadataContractBook(t, database, "Cascade")
	cascadeSource := &models.MetadataSource{
		BookID:     cascade,
		Source:     "openlibrary",
		ExternalID: "cascade-ext",
		FetchedAt:  models.FromUnixMilli(1_700_000_010_000),
		RawData:    `{"cascade":true}`,
	}
	if _, err := repo.CreateSource(ctx, cascadeSource); err != nil {
		t.Fatalf("CreateSource(cascadeSource) returned error: %v", err)
	}
	cascadeIdent := &models.Identifier{
		BookID: cascade,
		Type:   "isbn13",
		Value:  "9780000000099",
	}
	if _, err := repo.CreateIdentifier(ctx, cascadeIdent); err != nil {
		t.Fatalf("CreateIdentifier(cascadeIdent) returned error: %v", err)
	}
	// Sanity-check both child rows exist before the cascade fires.
	if got, err := repo.GetSourcesByBookID(ctx, cascade); err != nil {
		t.Fatalf("GetSourcesByBookID(cascade pre-delete) returned error: %v", err)
	} else if len(got) != 1 {
		t.Fatalf("GetSourcesByBookID(cascade pre-delete) len = %d, want 1", len(got))
	}
	if got, err := repo.GetIdentifiersByBookID(ctx, cascade); err != nil {
		t.Fatalf("GetIdentifiersByBookID(cascade pre-delete) returned error: %v", err)
	} else if len(got) != 1 {
		t.Fatalf("GetIdentifiersByBookID(cascade pre-delete) len = %d, want 1", len(got))
	}
	deleteBookQuery := database.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?")
	//#nosec G701 -- cascade test SQL is test-owned and only dialect placeholder rewriting changes it; book id is still bound as a parameter
	if _, err := database.Writer().ExecContext(ctx, deleteBookQuery, cascade); err != nil {
		t.Fatalf("DELETE FROM books WHERE id = %d returned error: %v", cascade, err)
	}
	if got, err := repo.GetSourcesByBookID(ctx, cascade); err != nil {
		t.Fatalf("GetSourcesByBookID(cascade post-delete) returned error: %v", err)
	} else if len(got) != 0 {
		t.Fatalf("ON DELETE CASCADE did not wipe metadata_sources: got %+v, want empty", got)
	}
	if got, err := repo.GetIdentifiersByBookID(ctx, cascade); err != nil {
		t.Fatalf("GetIdentifiersByBookID(cascade post-delete) returned error: %v", err)
	} else if len(got) != 0 {
		t.Fatalf("ON DELETE CASCADE did not wipe identifiers: got %+v, want empty", got)
	}
}

// createMetadataContractBook inserts a book whose title is tagged with
// the metadata contract prefix so cleanMetadataContractTables can scoop
// up every dependent row via ON DELETE CASCADE.
func createMetadataContractBook(t *testing.T, database *DB, suffix string) int64 {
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
		metadataContractBookTitlePrefix+suffix,
		"manual",
		models.MediaTypeUnknown,
		int64(1_700_000_000_000),
		int64(1_700_000_000_000),
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating metadata contract book %q: %v", suffix, err)
	}
	return id
}

// assertMetadataSourceFields pins every round-tripped field on a
// MetadataSource read back from the database. ID is ignored (caller
// holds it via the create path) but BookID, Source, ExternalID,
// FetchedAt (millis), and RawData must be byte-equal.
func assertMetadataSourceFields(t *testing.T, got, want *models.MetadataSource) {
	t.Helper()

	if got == nil {
		t.Fatal("metadata source = nil, want non-nil")
	}
	if got.BookID != want.BookID {
		t.Fatalf("metadata source.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.Source != want.Source {
		t.Fatalf("metadata source.Source = %q, want %q", got.Source, want.Source)
	}
	if got.ExternalID != want.ExternalID {
		t.Fatalf("metadata source.ExternalID = %q, want %q", got.ExternalID, want.ExternalID)
	}
	if got.FetchedAt.Time.UnixMilli() != want.FetchedAt.Time.UnixMilli() {
		t.Fatalf("metadata source.FetchedAt = %d, want %d",
			got.FetchedAt.Time.UnixMilli(), want.FetchedAt.Time.UnixMilli())
	}
	if got.RawData != want.RawData {
		t.Fatalf("metadata source.RawData = %q, want %q", got.RawData, want.RawData)
	}
}

// assertIdentifierFields pins every round-tripped field on an
// Identifier read back from the database. ID is ignored because the
// caller writes the row through the repo's RETURNING-id path; the
// fields under test are BookID, Type, and Value.
func assertIdentifierFields(t *testing.T, got, want *models.Identifier) {
	t.Helper()

	if got == nil {
		t.Fatal("identifier = nil, want non-nil")
	}
	if got.BookID != want.BookID {
		t.Fatalf("identifier.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.Type != want.Type {
		t.Fatalf("identifier.Type = %q, want %q", got.Type, want.Type)
	}
	if got.Value != want.Value {
		t.Fatalf("identifier.Value = %q, want %q", got.Value, want.Value)
	}
}

func assertIdentifierMap(t *testing.T, got map[int64][]models.Identifier, bookID int64, want []*models.Identifier) {
	t.Helper()

	idents, ok := got[bookID]
	if !ok {
		t.Fatalf("identifier map missing book %d in %+v", bookID, got)
	}
	if len(idents) != len(want) {
		t.Fatalf("identifier map book %d len = %d, want %d (rows=%+v)", bookID, len(idents), len(want), idents)
	}
	for i := range want {
		assertIdentifierFields(t, &idents[i], want[i])
	}
}

// assertMetadataSourceExternalIDIsNULL is a raw-SQL NULL probe for the
// metadata_sources.external_id column. The Go path normalizes NULL into
// the empty string via sql.NullString.String, so only a raw probe can
// distinguish a true on-disk NULL (set by the nullString helper when
// ExternalID is "") from a stored "". The CASE expression strips any
// column affinity so the dialect drivers cannot route the NULL through
// an auto-parser.
func assertMetadataSourceExternalIDIsNULL(t *testing.T, database *DB, sourceID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN external_id IS NULL THEN 1 ELSE 0 END FROM metadata_sources WHERE id = ?")
	var got int
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; source id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, sourceID).Scan(&got); err != nil {
		t.Fatalf("assertMetadataSourceExternalIDIsNULL(%d) returned error: %v", sourceID, err)
	}
	if got != 1 {
		t.Fatalf("metadata_sources.external_id for id %d not NULL on disk (probe = %d); nullString regression", sourceID, got)
	}
}

// assertMetadataSourceExternalIDNotNULL is the inverse of
// assertMetadataSourceExternalIDIsNULL: confirms the column holds a
// non-NULL value on disk so the populated branch of nullString is
// pinned too.
func assertMetadataSourceExternalIDNotNULL(t *testing.T, database *DB, sourceID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN external_id IS NULL THEN 1 ELSE 0 END FROM metadata_sources WHERE id = ?")
	var got int
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; source id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, sourceID).Scan(&got); err != nil {
		t.Fatalf("assertMetadataSourceExternalIDNotNULL(%d) returned error: %v", sourceID, err)
	}
	if got != 0 {
		t.Fatalf("metadata_sources.external_id for id %d is NULL on disk (probe = %d); want non-NULL", sourceID, got)
	}
}

// assertMetadataSourceRawDataIsNULL is the raw-SQL NULL probe for the
// metadata_sources.raw_data column. Same justification as the
// external_id probe: nullString's NULL branch is invisible to Go-level
// equality checks against "" because sql.NullString hides it.
func assertMetadataSourceRawDataIsNULL(t *testing.T, database *DB, sourceID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN raw_data IS NULL THEN 1 ELSE 0 END FROM metadata_sources WHERE id = ?")
	var got int
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; source id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, sourceID).Scan(&got); err != nil {
		t.Fatalf("assertMetadataSourceRawDataIsNULL(%d) returned error: %v", sourceID, err)
	}
	if got != 1 {
		t.Fatalf("metadata_sources.raw_data for id %d not NULL on disk (probe = %d); nullString regression", sourceID, got)
	}
}

// assertMetadataSourceRawDataNotNULL pins the populated branch of
// nullString for raw_data.
func assertMetadataSourceRawDataNotNULL(t *testing.T, database *DB, sourceID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN raw_data IS NULL THEN 1 ELSE 0 END FROM metadata_sources WHERE id = ?")
	var got int
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; source id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, sourceID).Scan(&got); err != nil {
		t.Fatalf("assertMetadataSourceRawDataNotNULL(%d) returned error: %v", sourceID, err)
	}
	if got != 0 {
		t.Fatalf("metadata_sources.raw_data for id %d is NULL on disk (probe = %d); want non-NULL", sourceID, got)
	}
}
