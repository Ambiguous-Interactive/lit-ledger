package db

import (
	"context"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	recommendationCacheContractSlug             = "recommendation_cache"
	recommendationCacheContractBookTitlePrefix  = "Contract Recommendation Cache Book "
	recommendationCacheContractBookTitlePattern = recommendationCacheContractBookTitlePrefix + "%"
	recommendationCacheContractSourcePrefix     = "contract.recommendation_cache."
	recommendationCacheContractSourcePattern    = recommendationCacheContractSourcePrefix + "%"
	recommendationCacheContractDecoyBookTitle   = "Seed Decoy Recommendation Cache Book"
	recommendationCacheContractDecoySource      = "seed.decoy.recommendation_cache"

	// Deterministic-past millis used by the forced-fetched_at injector to
	// pin ORDER BY fetched_at DESC and DeleteOlderThan cutoff assertions.
	// Distinct strictly-ascending values across the contract rows guarantee
	// an unambiguous sort key regardless of wall-clock resolution.
	recommendationCacheForcedAlphaOLMillis1 = int64(1_700_000_000_001)
	recommendationCacheForcedAlphaOLMillis2 = int64(1_700_000_000_002)
	recommendationCacheForcedAlphaGBMillis  = int64(1_700_000_000_003)
	recommendationCacheForcedBetaMillis     = int64(1_700_000_000_004)
)

// TestRecommendationCacheRepositoryContract exercises
// RecommendationCacheRepository against both SQLite (locally) and the
// CI-provisioned Postgres service via the shared repository contract
// harness. The slice pins the documented behaviors of the dual-DB
// conversion that routed every CRUD placeholder through the fixed dialect
// placeholder rewriter, plus the `ON CONFLICT(book_id, recommended_title,
// source) DO UPDATE SET ...` upsert path that's identical on SQLite and
// Postgres.
func TestRecommendationCacheRepositoryContract(t *testing.T) {
	runRepositoryContract(t, recommendationCacheContractSlug, func(t *testing.T, database *DB) {
		cleanRecommendationCacheContractTables(t, database)
		t.Cleanup(func() {
			cleanRecommendationCacheContractTables(t, database)
		})
		runRecommendationCacheRepositoryContract(t, database)
	})
}

// cleanRecommendationCacheContractTables wipes recommendation_cache rows
// for contract-prefixed books and contract-prefixed sources (covers the
// decoy entry rooted at a contract-titled-only side), then wipes books
// matching the contract pattern. The recommendation_cache FK declares ON
// DELETE CASCADE on book_id, but the harness convention is to wipe the
// dependent table first so a future migration that drops the cascade does
// not silently leak.
func cleanRecommendationCacheContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, recommendationCacheContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM recommendation_cache
				WHERE source LIKE ?
				OR source = ?
				OR book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{
				recommendationCacheContractSourcePattern,
				recommendationCacheContractDecoySource,
				recommendationCacheContractBookTitlePattern,
				recommendationCacheContractDecoyBookTitle,
			},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{recommendationCacheContractBookTitlePattern, recommendationCacheContractDecoyBookTitle},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning recommendation cache contract table with %q: %v", query, err)
		}
	}
}

func runRecommendationCacheRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewRecommendationCacheRepository(database)

	// --- Non-contract decoy keeps List set-membership isolation honest. ---
	decoyBookID := createUserContentContractBook(t, database, recommendationCacheContractDecoyBookTitle)
	decoy := &models.RecommendationCacheEntry{
		BookID:            decoyBookID,
		RecommendedTitle:  "Seed Decoy Recommended Title",
		RecommendedAuthor: "Seed Decoy Author",
		Source:            recommendationCacheContractDecoySource,
		Score:             0.42,
		Reason:            "seed decoy reason",
	}
	if err := repo.Upsert(ctx, decoy); err != nil {
		t.Fatalf("Upsert(decoy) returned error: %v", err)
	}
	// Decoy fetched_at is forced above every contract-used cutoff so the decoy is guaranteed to survive DeleteOlderThan(cutoffBetween) regardless of wall-clock skew.
	decoySeedList, _, err := repo.ListByBookID(ctx, decoyBookID, 100, 0)
	if err != nil {
		t.Fatalf("ListByBookID(decoy seed) returned error: %v", err)
	}
	if len(decoySeedList) != 1 {
		t.Fatalf("ListByBookID(decoy seed) len = %d, want 1 in %+v", len(decoySeedList), decoySeedList)
	}
	forceRecommendationCacheFetchedAt(t, database, decoySeedList[0].ID, int64(1_800_000_000_000))

	// --- Contract books. ---
	bookAlphaID := createUserContentContractBook(t, database, recommendationCacheContractBookTitlePrefix+"Alpha")
	bookBetaID := createUserContentContractBook(t, database, recommendationCacheContractBookTitlePrefix+"Beta")

	sourceOpenLibrary := recommendationCacheContractSourcePrefix + "openlibrary"
	sourceGoogleBooks := recommendationCacheContractSourcePrefix + "googlebooks"

	// --- Upsert first-call insertion: alphaOL1 with non-empty
	// RecommendedAuthor + Reason. Verify wall-clock FetchedAt within 1s
	// (repo unconditionally overwrites FetchedAt = models.Now()).
	beforeUpsert := time.Now().UTC()
	callerFetchedAt := models.FromUnixMilli(int64(1_500_000_000_000)) // deliberately stale to verify the repo overrides
	alphaOL1 := &models.RecommendationCacheEntry{
		BookID:            bookAlphaID,
		RecommendedTitle:  "Contract Recommendation Cache Alpha OL Title 1",
		RecommendedAuthor: "Author Alpha OL 1",
		Source:            sourceOpenLibrary,
		Score:             0.9,
		Reason:            "Highly relevant per OpenLibrary similarity.",
		FetchedAt:         callerFetchedAt,
	}
	if err := repo.Upsert(ctx, alphaOL1); err != nil {
		t.Fatalf("Upsert(alphaOL1 insert) returned error: %v", err)
	}
	afterUpsert := time.Now().UTC()
	// Repository writes FetchedAt = models.Now() to the caller's struct, so
	// the in-memory FetchedAt should reflect a fresh wall-clock millis (NOT
	// the stale caller value).
	if alphaOL1.FetchedAt.Time.UnixMilli() == callerFetchedAt.Time.UnixMilli() {
		t.Fatalf("Upsert(alphaOL1) did not overwrite caller-provided FetchedAt; got stale %v", alphaOL1.FetchedAt.Time)
	}
	if delta := alphaOL1.FetchedAt.Time.Sub(beforeUpsert); delta < -time.Second {
		t.Fatalf("Upsert(alphaOL1) FetchedAt %v is more than 1s before wall clock %v", alphaOL1.FetchedAt.Time, beforeUpsert)
	}
	if delta := afterUpsert.Sub(alphaOL1.FetchedAt.Time); delta < -time.Second {
		t.Fatalf("Upsert(alphaOL1) FetchedAt %v is more than 1s after wall clock %v", alphaOL1.FetchedAt.Time, afterUpsert)
	}

	// --- alphaOL2: RecommendedAuthor="" → nullString → NULL on disk; Reason
	// non-empty.
	alphaOL2 := &models.RecommendationCacheEntry{
		BookID:            bookAlphaID,
		RecommendedTitle:  "Contract Recommendation Cache Alpha OL Title 2",
		RecommendedAuthor: "",
		Source:            sourceOpenLibrary,
		Score:             0.7,
		Reason:            "Mid-relevance per OpenLibrary similarity.",
	}
	if err := repo.Upsert(ctx, alphaOL2); err != nil {
		t.Fatalf("Upsert(alphaOL2 insert) returned error: %v", err)
	}

	// --- alphaGB: RecommendedAuthor non-empty; Reason="" → nullString →
	// NULL on disk. Different source on the same book.
	alphaGB := &models.RecommendationCacheEntry{
		BookID:            bookAlphaID,
		RecommendedTitle:  "Contract Recommendation Cache Alpha GB Title",
		RecommendedAuthor: "Author Alpha GB",
		Source:            sourceGoogleBooks,
		Score:             0.8,
		Reason:            "",
	}
	if err := repo.Upsert(ctx, alphaGB); err != nil {
		t.Fatalf("Upsert(alphaGB insert) returned error: %v", err)
	}

	// --- beta: one entry on the Beta book to verify scope of DeleteByBookID.
	beta := &models.RecommendationCacheEntry{
		BookID:            bookBetaID,
		RecommendedTitle:  "Contract Recommendation Cache Beta Title",
		RecommendedAuthor: "Author Beta",
		Source:            sourceOpenLibrary,
		Score:             0.6,
		Reason:            "Beta book relevance.",
	}
	if err := repo.Upsert(ctx, beta); err != nil {
		t.Fatalf("Upsert(beta insert) returned error: %v", err)
	}

	// --- Find the on-disk IDs of each contract row via ListByBookID
	// (RecommendationCacheRepository has no GetByID).
	alphaOL1Found, alphaOL2Found, alphaGBFound := findAlphaCacheEntries(t, repo, bookAlphaID, alphaOL1.RecommendedTitle, alphaOL2.RecommendedTitle, alphaGB.RecommendedTitle)
	alphaOL1.ID = alphaOL1Found.ID
	alphaOL2.ID = alphaOL2Found.ID
	alphaGB.ID = alphaGBFound.ID

	betaFound := findCacheEntryByTitle(t, repo, bookBetaID, beta.RecommendedTitle)
	beta.ID = betaFound.ID

	// --- Raw-SQL NULL probes pin the nullString write behavior. Pin both
	// branches with non-empty rows.
	assertRecommendationCacheRecommendedAuthorIsNull(t, database, alphaOL2.ID)
	assertRecommendationCacheRecommendedAuthorNotNull(t, database, alphaOL1.ID)
	assertRecommendationCacheRecommendedAuthorNotNull(t, database, alphaGB.ID)
	assertRecommendationCacheReasonIsNull(t, database, alphaGB.ID)
	assertRecommendationCacheReasonNotNull(t, database, alphaOL1.ID)
	assertRecommendationCacheReasonNotNull(t, database, alphaOL2.ID)

	// --- Upsert second-call update on alphaOL1: new RecommendedAuthor +
	// Score + Reason. The `(book_id, recommended_title, source)` key
	// collides, so the row is updated in place. The in-memory FetchedAt
	// the repo writes is models.Now() (wall clock at call time), not the
	// caller-provided value.
	beforeUpdate := time.Now().UTC()
	alphaOL1Updated := &models.RecommendationCacheEntry{
		BookID:            bookAlphaID,
		RecommendedTitle:  alphaOL1.RecommendedTitle,
		RecommendedAuthor: "Author Alpha OL 1 UPDATED",
		Source:            sourceOpenLibrary,
		Score:             0.95,
		Reason:            "Updated reason post-upsert.",
		FetchedAt:         models.FromUnixMilli(int64(1_400_000_000_000)), // even staler — must be overwritten
	}
	if err := repo.Upsert(ctx, alphaOL1Updated); err != nil {
		t.Fatalf("Upsert(alphaOL1 update) returned error: %v", err)
	}
	afterUpdate := time.Now().UTC()
	if delta := alphaOL1Updated.FetchedAt.Time.Sub(beforeUpdate); delta < -time.Second {
		t.Fatalf("Upsert(alphaOL1Updated) FetchedAt %v is more than 1s before wall clock %v", alphaOL1Updated.FetchedAt.Time, beforeUpdate)
	}
	if delta := afterUpdate.Sub(alphaOL1Updated.FetchedAt.Time); delta < -time.Second {
		t.Fatalf("Upsert(alphaOL1Updated) FetchedAt %v is more than 1s after wall clock %v", alphaOL1Updated.FetchedAt.Time, afterUpdate)
	}

	// Re-fetch via ListByBookID and confirm the on-disk row picked up the
	// new fields and the wall-clock FetchedAt.
	alphaOL1Refetched := findCacheEntryByTitle(t, repo, bookAlphaID, alphaOL1.RecommendedTitle)
	if alphaOL1Refetched.ID != alphaOL1.ID {
		t.Fatalf("Upsert update mutated id: got %d, want %d (id invariant under ON CONFLICT DO UPDATE)", alphaOL1Refetched.ID, alphaOL1.ID)
	}
	if alphaOL1Refetched.RecommendedAuthor != "Author Alpha OL 1 UPDATED" {
		t.Fatalf("Upsert update RecommendedAuthor = %q, want %q", alphaOL1Refetched.RecommendedAuthor, "Author Alpha OL 1 UPDATED")
	}
	if alphaOL1Refetched.Score != 0.95 {
		t.Fatalf("Upsert update Score = %v, want 0.95", alphaOL1Refetched.Score)
	}
	if alphaOL1Refetched.Reason != "Updated reason post-upsert." {
		t.Fatalf("Upsert update Reason = %q, want %q", alphaOL1Refetched.Reason, "Updated reason post-upsert.")
	}
	if delta := alphaOL1Refetched.FetchedAt.Time.Sub(beforeUpdate); delta < -time.Second {
		t.Fatalf("On-disk FetchedAt after update %v is more than 1s before wall clock %v", alphaOL1Refetched.FetchedAt.Time, beforeUpdate)
	}
	if delta := afterUpdate.Sub(alphaOL1Refetched.FetchedAt.Time); delta < -time.Second {
		t.Fatalf("On-disk FetchedAt after update %v is more than 1s after wall clock %v", alphaOL1Refetched.FetchedAt.Time, afterUpdate)
	}
	// Sync the in-memory model for downstream assertions.
	alphaOL1.RecommendedAuthor = "Author Alpha OL 1 UPDATED"
	alphaOL1.Score = 0.95
	alphaOL1.Reason = "Updated reason post-upsert."

	// --- Force deterministic past fetched_at on each row so ORDER BY
	// fetched_at DESC and DeleteOlderThan cutoff assertions are exact.
	// alphaOL1 < alphaOL2 < alphaGB < beta (strictly ascending).
	forceRecommendationCacheFetchedAt(t, database, alphaOL1.ID, recommendationCacheForcedAlphaOLMillis1)
	forceRecommendationCacheFetchedAt(t, database, alphaOL2.ID, recommendationCacheForcedAlphaOLMillis2)
	forceRecommendationCacheFetchedAt(t, database, alphaGB.ID, recommendationCacheForcedAlphaGBMillis)
	forceRecommendationCacheFetchedAt(t, database, beta.ID, recommendationCacheForcedBetaMillis)

	alphaOL1.FetchedAt = models.FromUnixMilli(recommendationCacheForcedAlphaOLMillis1)
	alphaOL2.FetchedAt = models.FromUnixMilli(recommendationCacheForcedAlphaOLMillis2)
	alphaGB.FetchedAt = models.FromUnixMilli(recommendationCacheForcedAlphaGBMillis)
	beta.FetchedAt = models.FromUnixMilli(recommendationCacheForcedBetaMillis)

	// --- ListByBookID(book=Alpha): ORDER BY score DESC. alphaOL1 (0.95) >
	// alphaGB (0.8) > alphaOL2 (0.7). Total = 3.
	alphaList, alphaTotal, err := repo.ListByBookID(ctx, bookAlphaID, 100, 0)
	if err != nil {
		t.Fatalf("ListByBookID(alpha) returned error: %v", err)
	}
	if alphaTotal != 3 {
		t.Fatalf("ListByBookID(alpha) total = %d, want 3", alphaTotal)
	}
	if len(alphaList) != 3 {
		t.Fatalf("ListByBookID(alpha) len = %d, want 3 in %+v", len(alphaList), alphaList)
	}
	// ORDER BY score DESC: alphaOL1 (0.95) > alphaGB (0.8) > alphaOL2 (0.7).
	assertRecommendationCacheFields(t, &alphaList[0], alphaOL1)
	assertRecommendationCacheFields(t, &alphaList[1], alphaGB)
	assertRecommendationCacheFields(t, &alphaList[2], alphaOL2)

	// --- ListByBookID(missing book) returns empty page + total=0. ---
	missingList, missingTotal, err := repo.ListByBookID(ctx, 9_999_999, 100, 0)
	if err != nil {
		t.Fatalf("ListByBookID(missing) returned error: %v", err)
	}
	if missingTotal != 0 {
		t.Fatalf("ListByBookID(missing) total = %d, want 0", missingTotal)
	}
	if len(missingList) != 0 {
		t.Fatalf("ListByBookID(missing) len = %d, want 0 in %+v", len(missingList), missingList)
	}

	// --- ListByBookID clamp coverage: limit<=0 → 20, limit>1000 → 1000,
	// offset<0 → 0. Total stays at 3 for bookAlphaID in every branch.
	if _, totalNegLimit, err := repo.ListByBookID(ctx, bookAlphaID, -1, 0); err != nil {
		t.Fatalf("ListByBookID(alpha, -1, 0) returned error: %v", err)
	} else if totalNegLimit != 3 {
		t.Fatalf("ListByBookID(alpha, -1, 0) total = %d, want 3", totalNegLimit)
	}
	if got, _, err := repo.ListByBookID(ctx, bookAlphaID, 2000, 0); err != nil {
		t.Fatalf("ListByBookID(alpha, 2000, 0) returned error: %v", err)
	} else if len(got) > 1000 {
		t.Fatalf("ListByBookID(alpha, 2000, 0) len = %d, want <= 1000 (limit clamp)", len(got))
	}
	if got, _, err := repo.ListByBookID(ctx, bookAlphaID, 100, -5); err != nil {
		t.Fatalf("ListByBookID(alpha, 100, -5) returned error: %v", err)
	} else if len(got) != 3 {
		t.Fatalf("ListByBookID(alpha, 100, -5) len = %d, want 3 (negative offset must clamp to 0)", len(got))
	}

	// --- ListBySource(sourceOpenLibrary): ORDER BY fetched_at DESC.
	// Forced ascending: alphaOL1 < alphaOL2 < beta. DESC: beta > alphaOL2 > alphaOL1.
	olList, olTotal, err := repo.ListBySource(ctx, sourceOpenLibrary, 100, 0)
	if err != nil {
		t.Fatalf("ListBySource(openlibrary) returned error: %v", err)
	}
	if olTotal != 3 {
		t.Fatalf("ListBySource(openlibrary) total = %d, want 3", olTotal)
	}
	if len(olList) != 3 {
		t.Fatalf("ListBySource(openlibrary) len = %d, want 3 in %+v", len(olList), olList)
	}
	assertRecommendationCacheFields(t, &olList[0], beta)
	assertRecommendationCacheFields(t, &olList[1], alphaOL2)
	assertRecommendationCacheFields(t, &olList[2], alphaOL1)

	// --- ListBySource(missing source) returns empty page + total=0. ---
	missingSrcList, missingSrcTotal, err := repo.ListBySource(ctx, recommendationCacheContractSourcePrefix+"missing", 100, 0)
	if err != nil {
		t.Fatalf("ListBySource(missing) returned error: %v", err)
	}
	if missingSrcTotal != 0 {
		t.Fatalf("ListBySource(missing) total = %d, want 0", missingSrcTotal)
	}
	if len(missingSrcList) != 0 {
		t.Fatalf("ListBySource(missing) len = %d, want 0 in %+v", len(missingSrcList), missingSrcList)
	}

	// --- ListBySource clamp coverage. ---
	if _, totalNegLimit, err := repo.ListBySource(ctx, sourceOpenLibrary, -1, 0); err != nil {
		t.Fatalf("ListBySource(openlibrary, -1, 0) returned error: %v", err)
	} else if totalNegLimit != 3 {
		t.Fatalf("ListBySource(openlibrary, -1, 0) total = %d, want 3", totalNegLimit)
	}
	if got, _, err := repo.ListBySource(ctx, sourceOpenLibrary, 2000, 0); err != nil {
		t.Fatalf("ListBySource(openlibrary, 2000, 0) returned error: %v", err)
	} else if len(got) > 1000 {
		t.Fatalf("ListBySource(openlibrary, 2000, 0) len = %d, want <= 1000 (limit clamp)", len(got))
	}
	if got, _, err := repo.ListBySource(ctx, sourceOpenLibrary, 100, -5); err != nil {
		t.Fatalf("ListBySource(openlibrary, 100, -5) returned error: %v", err)
	} else if len(got) != 3 {
		t.Fatalf("ListBySource(openlibrary, 100, -5) len = %d, want 3 (negative offset must clamp to 0)", len(got))
	}

	// --- DeleteBySource(sourceGoogleBooks) removes only that source's
	// entries on Alpha (alphaGB). alphaOL1, alphaOL2 (openlibrary on Alpha)
	// and beta (openlibrary on Beta) and decoy (separate source) all
	// survive.
	if err := repo.DeleteBySource(ctx, sourceGoogleBooks); err != nil {
		t.Fatalf("DeleteBySource(googlebooks) returned error: %v", err)
	}
	gbAfter, gbTotal, err := repo.ListBySource(ctx, sourceGoogleBooks, 100, 0)
	if err != nil {
		t.Fatalf("ListBySource(googlebooks after delete) returned error: %v", err)
	}
	if gbTotal != 0 || len(gbAfter) != 0 {
		t.Fatalf("ListBySource(googlebooks after delete) total=%d len=%d, want 0/0", gbTotal, len(gbAfter))
	}
	// alphaOL1, alphaOL2 survive.
	alphaAfterGB, alphaAfterGBTotal, err := repo.ListByBookID(ctx, bookAlphaID, 100, 0)
	if err != nil {
		t.Fatalf("ListByBookID(alpha after delete googlebooks) returned error: %v", err)
	}
	if alphaAfterGBTotal != 2 {
		t.Fatalf("ListByBookID(alpha after delete googlebooks) total = %d, want 2", alphaAfterGBTotal)
	}
	if len(alphaAfterGB) != 2 {
		t.Fatalf("ListByBookID(alpha after delete googlebooks) len = %d, want 2", len(alphaAfterGB))
	}
	// Decoy must still exist via its source.
	decoyList, decoyTotal, err := repo.ListBySource(ctx, recommendationCacheContractDecoySource, 100, 0)
	if err != nil {
		t.Fatalf("ListBySource(decoy) returned error: %v", err)
	}
	if decoyTotal != 1 || len(decoyList) != 1 {
		t.Fatalf("ListBySource(decoy) total=%d len=%d, want 1/1", decoyTotal, len(decoyList))
	}

	// --- DeleteOlderThan: cutoff between alphaOL1 (forced 001) and
	// alphaOL2 (forced 002). Expected removed: alphaOL1 only. Survivors
	// (alphaOL2, beta) must have fetched_at >= cutoff.
	cutoffBetween := models.FromUnixMilli(recommendationCacheForcedAlphaOLMillis2)
	affected, err := repo.DeleteOlderThan(ctx, cutoffBetween)
	if err != nil {
		t.Fatalf("DeleteOlderThan(between) returned error: %v", err)
	}
	if affected != 1 {
		t.Fatalf("DeleteOlderThan(between) affected = %d, want 1", affected)
	}
	// Verify survivors have fetched_at >= cutoff.
	allAlpha, _, err := repo.ListByBookID(ctx, bookAlphaID, 100, 0)
	if err != nil {
		t.Fatalf("ListByBookID(alpha after DeleteOlderThan) returned error: %v", err)
	}
	for _, e := range allAlpha {
		if e.FetchedAt.Time.UnixMilli() < cutoffBetween.Time.UnixMilli() {
			t.Fatalf("survivor entry %d has fetched_at %d < cutoff %d", e.ID, e.FetchedAt.Time.UnixMilli(), cutoffBetween.Time.UnixMilli())
		}
	}
	allBeta, _, err := repo.ListByBookID(ctx, bookBetaID, 100, 0)
	if err != nil {
		t.Fatalf("ListByBookID(beta after DeleteOlderThan) returned error: %v", err)
	}
	for _, e := range allBeta {
		if e.FetchedAt.Time.UnixMilli() < cutoffBetween.Time.UnixMilli() {
			t.Fatalf("survivor beta entry %d has fetched_at %d < cutoff %d", e.ID, e.FetchedAt.Time.UnixMilli(), cutoffBetween.Time.UnixMilli())
		}
	}

	// --- DeleteOlderThan(cutoff older than every row) returns affected=0. ---
	cutoffAncient := models.FromUnixMilli(int64(1_000_000_000_000))
	affectedAncient, err := repo.DeleteOlderThan(ctx, cutoffAncient)
	if err != nil {
		t.Fatalf("DeleteOlderThan(ancient) returned error: %v", err)
	}
	if affectedAncient != 0 {
		t.Fatalf("DeleteOlderThan(ancient) affected = %d, want 0", affectedAncient)
	}

	// --- DeleteByBookID(book=Alpha) removes all Alpha entries.
	// (after DeleteOlderThan + DeleteBySource above, alphaOL2 is the only
	// Alpha row remaining.) ListByBookID(Alpha) empty after; beta still on
	// Beta; decoy survives.
	if err := repo.DeleteByBookID(ctx, bookAlphaID); err != nil {
		t.Fatalf("DeleteByBookID(alpha) returned error: %v", err)
	}
	alphaAfterDelete, alphaAfterDeleteTotal, err := repo.ListByBookID(ctx, bookAlphaID, 100, 0)
	if err != nil {
		t.Fatalf("ListByBookID(alpha after DeleteByBookID) returned error: %v", err)
	}
	if alphaAfterDeleteTotal != 0 || len(alphaAfterDelete) != 0 {
		t.Fatalf("ListByBookID(alpha after DeleteByBookID) total=%d len=%d, want 0/0", alphaAfterDeleteTotal, len(alphaAfterDelete))
	}
	betaSurvivor, betaSurvivorTotal, err := repo.ListByBookID(ctx, bookBetaID, 100, 0)
	if err != nil {
		t.Fatalf("ListByBookID(beta after DeleteByBookID(alpha)) returned error: %v", err)
	}
	if betaSurvivorTotal != 1 || len(betaSurvivor) != 1 {
		t.Fatalf("ListByBookID(beta after DeleteByBookID(alpha)) total=%d len=%d, want 1/1", betaSurvivorTotal, len(betaSurvivor))
	}
	assertRecommendationCacheFields(t, &betaSurvivor[0], beta)
	// Decoy survives.
	decoyList2, decoyTotal2, err := repo.ListBySource(ctx, recommendationCacheContractDecoySource, 100, 0)
	if err != nil {
		t.Fatalf("ListBySource(decoy) after DeleteByBookID(alpha) returned error: %v", err)
	}
	if decoyTotal2 != 1 || len(decoyList2) != 1 {
		t.Fatalf("ListBySource(decoy) after DeleteByBookID(alpha) total=%d len=%d, want 1/1", decoyTotal2, len(decoyList2))
	}

	// --- DeleteByBookID(missing book) is documented zero-rows-affected
	// behavior — no ErrNotFound returned.
	if err := repo.DeleteByBookID(ctx, 9_999_999); err != nil {
		t.Fatalf("DeleteByBookID(missing) returned error: %v, want nil (documented zero-rows-affected behavior)", err)
	}

	// --- DeleteBySource(missing source) is the analogous documented
	// zero-rows-affected behavior — no ErrNotFound returned.
	if err := repo.DeleteBySource(ctx, recommendationCacheContractSourcePrefix+"never_existed"); err != nil {
		t.Fatalf("DeleteBySource(missing) returned error: %v, want nil (documented zero-rows-affected behavior)", err)
	}
}

// findCacheEntryByTitle returns the cache entry on a given book whose
// RecommendedTitle matches. The repository has no GetByID; callers use
// ListByBookID + linear scan to locate the on-disk row.
func findCacheEntryByTitle(t *testing.T, repo *RecommendationCacheRepository, bookID int64, title string) models.RecommendationCacheEntry {
	t.Helper()
	entries, _, err := repo.ListByBookID(context.Background(), bookID, 1000, 0)
	if err != nil {
		t.Fatalf("findCacheEntryByTitle ListByBookID(book=%d): %v", bookID, err)
	}
	for _, e := range entries {
		if e.RecommendedTitle == title {
			return e
		}
	}
	t.Fatalf("findCacheEntryByTitle(book=%d title=%q): not found in %+v", bookID, title, entries)
	return models.RecommendationCacheEntry{}
}

// findAlphaCacheEntries returns three cache entries on the Alpha book by
// title, in the order their titles were passed.
func findAlphaCacheEntries(t *testing.T, repo *RecommendationCacheRepository, bookID int64, titleA, titleB, titleC string) (a, b, c models.RecommendationCacheEntry) {
	t.Helper()
	a = findCacheEntryByTitle(t, repo, bookID, titleA)
	b = findCacheEntryByTitle(t, repo, bookID, titleB)
	c = findCacheEntryByTitle(t, repo, bookID, titleC)
	return
}

// forceRecommendationCacheFetchedAt rewrites the recommendation_cache
// fetched_at for a given id via raw SQL. The repository's Upsert path uses
// the Go wall clock; deterministic past timestamps are required so the
// ORDER BY fetched_at DESC and DeleteOlderThan cutoff assertions are exact.
func forceRecommendationCacheFetchedAt(t *testing.T, database *DB, id, fetchedAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE recommendation_cache SET fetched_at = ? WHERE id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamp and id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, fetchedAt, id)
	if err != nil {
		t.Fatalf("forceRecommendationCacheFetchedAt(id=%d, fetched_at=%d): %v", id, fetchedAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceRecommendationCacheFetchedAt RowsAffected(id=%d, fetched_at=%d): %v", id, fetchedAt, err)
	}
	if affected != 1 {
		t.Fatalf("forceRecommendationCacheFetchedAt(id=%d, fetched_at=%d) affected = %d, want 1", id, fetchedAt, affected)
	}
}

// assertRecommendationCacheRecommendedAuthorIsNull probes the raw
// recommended_author column and fails if it is non-NULL. The nullString
// write helper converts an empty string to SQL NULL, so a row written with
// RecommendedAuthor="" must store NULL in the column.
func assertRecommendationCacheRecommendedAuthorIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT recommended_author IS NULL FROM recommendation_cache WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationCacheRecommendedAuthorIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("recommendation_cache.recommended_author for id %d is non-NULL, want NULL (nullString writes NULL for empty)", id)
	}
}

// assertRecommendationCacheRecommendedAuthorNotNull probes the raw
// recommended_author column and fails if it is NULL. Complements
// assertRecommendationCacheRecommendedAuthorIsNull so both branches of the
// nullString write are pinned by the contract.
func assertRecommendationCacheRecommendedAuthorNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT recommended_author IS NULL FROM recommendation_cache WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationCacheRecommendedAuthorNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("recommendation_cache.recommended_author for id %d is NULL, want non-NULL stored value", id)
	}
}

// assertRecommendationCacheReasonIsNull probes the raw reason column and
// fails if it is non-NULL.
func assertRecommendationCacheReasonIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT reason IS NULL FROM recommendation_cache WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationCacheReasonIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("recommendation_cache.reason for id %d is non-NULL, want NULL (nullString writes NULL for empty)", id)
	}
}

// assertRecommendationCacheReasonNotNull probes the raw reason column and
// fails if it is NULL.
func assertRecommendationCacheReasonNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT reason IS NULL FROM recommendation_cache WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationCacheReasonNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("recommendation_cache.reason for id %d is NULL, want non-NULL stored value", id)
	}
}

func assertRecommendationCacheFields(t *testing.T, got, want *models.RecommendationCacheEntry) {
	t.Helper()

	if got == nil {
		t.Fatal("recommendation cache entry = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("recommendation cache entry.ID = %d, want %d", got.ID, want.ID)
	}
	if got.BookID != want.BookID {
		t.Fatalf("recommendation cache entry.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.RecommendedTitle != want.RecommendedTitle {
		t.Fatalf("recommendation cache entry.RecommendedTitle = %q, want %q", got.RecommendedTitle, want.RecommendedTitle)
	}
	if got.RecommendedAuthor != want.RecommendedAuthor {
		t.Fatalf("recommendation cache entry.RecommendedAuthor = %q, want %q", got.RecommendedAuthor, want.RecommendedAuthor)
	}
	if got.Source != want.Source {
		t.Fatalf("recommendation cache entry.Source = %q, want %q", got.Source, want.Source)
	}
	if got.Score != want.Score {
		t.Fatalf("recommendation cache entry.Score = %v, want %v", got.Score, want.Score)
	}
	if got.Reason != want.Reason {
		t.Fatalf("recommendation cache entry.Reason = %q, want %q", got.Reason, want.Reason)
	}
	if got.FetchedAt.Time.UnixMilli() != want.FetchedAt.Time.UnixMilli() {
		t.Fatalf("recommendation cache entry.FetchedAt = %d, want %d", got.FetchedAt.Time.UnixMilli(), want.FetchedAt.Time.UnixMilli())
	}
}
