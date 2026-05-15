package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	recommendationContractSlug          = "recommendation"
	recommendationContractTitlePrefix   = "Contract Recommendation Book "
	recommendationContractTitlePattern  = recommendationContractTitlePrefix + "%"
	recommendationContractSourcePrefix  = "contract.recommendation."
	recommendationContractSourcePattern = recommendationContractSourcePrefix + "%"
	recommendationContractDecoyTitle    = "Seed Decoy Recommendation Book"
)

func TestRecommendationRepositoryContract(t *testing.T) {
	runRepositoryContract(t, recommendationContractSlug, func(t *testing.T, database *DB) {
		cleanRecommendationContractTables(t, database)
		t.Cleanup(func() {
			cleanRecommendationContractTables(t, database)
		})
		runRecommendationRepositoryContract(t, database)
	})
}

func cleanRecommendationContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, recommendationContractSlug, "")

	ctx := context.Background()
	// Delete recommendations first to keep cleanup order-safe even though the
	// FK declares ON DELETE CASCADE; explicit deletion is what the harness
	// pattern wants so a future migration that drops the cascade does not
	// turn cleanup into a silent leak. Match contract-prefixed sources AND
	// any rows whose book_id maps to a contract-titled book (so the decoy
	// recommendation rooted at a contract book is also cleaned).
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM recommendations
				WHERE source LIKE ?
				OR book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{recommendationContractSourcePattern, recommendationContractTitlePattern, recommendationContractDecoyTitle},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ?",
			args:  []any{recommendationContractTitlePattern},
		},
		{
			// The decoy book uses a literal title that does not match the
			// contract title prefix; clean it explicitly so this helper
			// actually empties the tables it touched, matching its docstring.
			query: "DELETE FROM books WHERE title = ?",
			args:  []any{recommendationContractDecoyTitle},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning recommendation contract table with %q: %v", query, err)
		}
	}
}

func runRecommendationRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewRecommendationRepository(database)

	assertRecommendationNotFound(t, repo, -1)

	bookAlphaID := createRecommendationContractBook(t, database, recommendationContractTitlePrefix+"Alpha")
	bookBetaID := createRecommendationContractBook(t, database, recommendationContractTitlePrefix+"Beta")

	// non-contract decoy book + decoy recommendation keeps the ListRecent
	// set-membership isolation exercised even when no migration seeds this
	// table. The decoy book uses a title that does NOT match the contract
	// prefix; the recommendation uses Source="seed.decoy.recommendation" so
	// it is excluded from any contract-prefixed source filter.
	decoyBookID := createRecommendationDecoyBook(t, database)
	decoy := &models.Recommendation{
		BookID:      decoyBookID,
		Title:       "Seed Decoy Recommendation",
		Author:      "Seed Decoy Author",
		Reason:      "seed decoy reason",
		Confidence:  0.42,
		Source:      "seed.decoy.recommendation",
		GeneratedAt: models.FromUnixMilli(1_700_000_000_000),
		Dismissed:   false,
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	// Capture the pre-contract baseline so the contract delta is deterministic
	// across reseeds (mirrors the import_history slice's baseline pattern).
	_, baselineTotal, err := repo.ListRecent(ctx, 1, 0, "")
	if err != nil {
		t.Fatalf("ListRecent(baseline) returned error: %v", err)
	}

	// alphaLLM: highest confidence + non-empty Author/Reason
	alphaLLM := &models.Recommendation{
		BookID:      bookAlphaID,
		Title:       "Contract Recommendation Alpha LLM",
		Author:      "Author Alpha",
		Reason:      "Strongly matches reader history.",
		Confidence:  0.9,
		Source:      recommendationContractSourcePrefix + "llm",
		GeneratedAt: models.FromUnixMilli(1_700_000_000_300),
		Dismissed:   false,
	}
	// alphaManual: lowest confidence on alpha, empty Author/Reason to exercise
	// the nullString write + sql.NullString scan round-trip (regression to
	// NULL → "" or "" → " " would fail).
	alphaManual := &models.Recommendation{
		BookID:      bookAlphaID,
		Title:       "Contract Recommendation Alpha Manual",
		Author:      "",
		Reason:      "",
		Confidence:  0.5,
		Source:      recommendationContractSourcePrefix + "manual",
		GeneratedAt: models.FromUnixMilli(1_700_000_000_200),
		Dismissed:   false,
	}
	// betaLLM: only beta recommendation
	betaLLM := &models.Recommendation{
		BookID:      bookBetaID,
		Title:       "Contract Recommendation Beta LLM",
		Author:      "Author Beta",
		Reason:      "Recommended via embedding similarity.",
		Confidence:  0.75,
		Source:      recommendationContractSourcePrefix + "llm",
		GeneratedAt: models.FromUnixMilli(1_700_000_000_100),
		Dismissed:   false,
	}
	for _, rec := range []*models.Recommendation{alphaLLM, alphaManual, betaLLM} {
		id, err := repo.Create(ctx, rec)
		if err != nil {
			t.Fatalf("Create(%q) returned error: %v", rec.Source, err)
		}
		if id <= 0 {
			t.Fatalf("Create(%q) id = %d, want > 0", rec.Source, id)
		}
		if rec.ID != id {
			t.Fatalf("Create(%q) recommendation.ID = %d, want %d", rec.Source, rec.ID, id)
		}
	}

	// Raw-SQL probes pin the write-side NULL behavior that the read path
	// would otherwise hide: nullString writes NULL for empty strings and the
	// stored value for non-empty strings, but the scan path resolves NULL
	// into "" via sql.NullString, so a regression that flipped either branch
	// of nullString would still pass a Go-level field comparison. Pinning
	// both branches on both columns (author and reason) locks the contract.
	assertRecommendationAuthorIsNull(t, database, alphaManual.ID)
	assertRecommendationAuthorNotNull(t, database, alphaLLM.ID)
	assertRecommendationReasonIsNull(t, database, alphaManual.ID)
	assertRecommendationReasonNotNull(t, database, alphaLLM.ID)

	// GetByID on each returns the populated row with all fields round-tripped.
	for _, want := range []*models.Recommendation{alphaLLM, alphaManual, betaLLM} {
		got, err := repo.GetByID(ctx, want.ID)
		if err != nil {
			t.Fatalf("GetByID(%d) returned error: %v", want.ID, err)
		}
		assertRecommendationFields(t, got, want)
	}

	// Re-probe after the read-path round-trip to pin that GetByID's
	// sql.NullString scan didn't mutate the underlying column (a regression
	// that rewrote the row on read would be caught here, even though the
	// production read path never writes).
	assertRecommendationAuthorIsNull(t, database, alphaManual.ID)
	assertRecommendationAuthorNotNull(t, database, betaLLM.ID)
	assertRecommendationReasonIsNull(t, database, alphaManual.ID)
	assertRecommendationReasonNotNull(t, database, betaLLM.ID)

	// ListByBookID(bookAlpha, false) returns only non-dismissed alpha rows
	// ordered by confidence DESC.
	alphaList, err := repo.ListByBookID(ctx, bookAlphaID, false)
	if err != nil {
		t.Fatalf("ListByBookID(alpha, false) returned error: %v", err)
	}
	if len(alphaList) != 2 {
		t.Fatalf("ListByBookID(alpha, false) len = %d, want 2", len(alphaList))
	}
	// ORDER BY confidence DESC: alphaLLM (0.9) before alphaManual (0.5).
	assertRecommendationFields(t, &alphaList[0], alphaLLM)
	assertRecommendationFields(t, &alphaList[1], alphaManual)

	// Dismiss alphaLLM; it should no longer appear in ListByBookID(alpha,
	// false) but should appear in ListByBookID(alpha, true).
	if err := repo.Dismiss(ctx, alphaLLM.ID); err != nil {
		t.Fatalf("Dismiss(alphaLLM) returned error: %v", err)
	}
	alphaLLM.Dismissed = true

	// Direct GetByID re-fetch isolates the Dismiss → DB round-trip from the
	// ListByBookID query path: a regression that flipped Dismiss's UPDATE
	// to write a wrong column or value would be caught here even if the
	// ListByBookID query path also regressed in a compensating way.
	gotAlphaLLMAfterDismiss, err := repo.GetByID(ctx, alphaLLM.ID)
	if err != nil {
		t.Fatalf("GetByID(alphaLLM after Dismiss) returned error: %v", err)
	}
	if !gotAlphaLLMAfterDismiss.Dismissed {
		t.Fatalf("GetByID(alphaLLM after Dismiss).Dismissed = false, want true")
	}
	assertRecommendationFields(t, gotAlphaLLMAfterDismiss, alphaLLM)

	alphaList, err = repo.ListByBookID(ctx, bookAlphaID, false)
	if err != nil {
		t.Fatalf("ListByBookID(alpha, false after Dismiss) returned error: %v", err)
	}
	if len(alphaList) != 1 {
		t.Fatalf("ListByBookID(alpha, false after Dismiss) len = %d, want 1", len(alphaList))
	}
	assertRecommendationFields(t, &alphaList[0], alphaManual)

	alphaListInclude, err := repo.ListByBookID(ctx, bookAlphaID, true)
	if err != nil {
		t.Fatalf("ListByBookID(alpha, true) returned error: %v", err)
	}
	if len(alphaListInclude) != 2 {
		t.Fatalf("ListByBookID(alpha, true) len = %d, want 2", len(alphaListInclude))
	}
	// ORDER BY confidence DESC retained even with the dismissed row.
	assertRecommendationFields(t, &alphaListInclude[0], alphaLLM)
	assertRecommendationFields(t, &alphaListInclude[1], alphaManual)

	// Dismiss(missing) returns ErrNotFound.
	if err := repo.Dismiss(ctx, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Dismiss(-1) error = %v, want ErrNotFound", err)
	}

	// ListRecent(100, 0, "") returns all non-dismissed contract rows + the
	// decoy. The dismissed alphaLLM must be excluded.
	listed, total, err := repo.ListRecent(ctx, 100, 0, "")
	if err != nil {
		t.Fatalf("ListRecent(all) returned error: %v", err)
	}
	// 2 non-dismissed contract rows (alphaManual, betaLLM) + decoy = baseline + 2
	if total != baselineTotal+2 {
		t.Fatalf("ListRecent(all) total = %d, want %d", total, baselineTotal+2)
	}
	contractListed := filterRecommendationContractRows(listed)
	if len(contractListed) != 2 {
		t.Fatalf("ListRecent(all) contract recommendations len = %d, want 2 in %+v", len(contractListed), listed)
	}
	gotSources := map[string]models.Recommendation{}
	for _, rec := range contractListed {
		if !strings.HasPrefix(rec.Source, recommendationContractSourcePrefix) {
			t.Fatalf("ListRecent(all) contract slice included non-contract source %q", rec.Source)
		}
		if rec.Dismissed {
			t.Fatalf("ListRecent(all) included dismissed recommendation %+v", rec)
		}
		gotSources[rec.Source+":"+rec.Title] = rec
	}
	for _, want := range []*models.Recommendation{alphaManual, betaLLM} {
		got, ok := gotSources[want.Source+":"+want.Title]
		if !ok {
			t.Fatalf("ListRecent(all) missing contract %q/%q in rows %+v", want.Source, want.Title, contractListed)
		}
		assertRecommendationFields(t, &got, want)
	}

	// ListRecent(100, 0, "manual"-prefixed-contract-source) returns only
	// source="contract.recommendation.manual" rows. Verify the count and IDs
	// match the manual contract slice.
	manualSource := recommendationContractSourcePrefix + "manual"
	listedManual, totalManual, err := repo.ListRecent(ctx, 100, 0, manualSource)
	if err != nil {
		t.Fatalf("ListRecent(manual) returned error: %v", err)
	}
	if totalManual != 1 {
		t.Fatalf("ListRecent(manual) total = %d, want 1", totalManual)
	}
	if len(listedManual) != 1 {
		t.Fatalf("ListRecent(manual) len = %d, want 1", len(listedManual))
	}
	assertRecommendationFields(t, &listedManual[0], alphaManual)

	// ListRecent(100, 0, "missing") returns total=0 and an empty page.
	listedMissing, totalMissing, err := repo.ListRecent(ctx, 100, 0, "missing")
	if err != nil {
		t.Fatalf("ListRecent(missing source) returned error: %v", err)
	}
	if totalMissing != 0 {
		t.Fatalf("ListRecent(missing source) total = %d, want 0", totalMissing)
	}
	if len(listedMissing) != 0 {
		t.Fatalf("ListRecent(missing source) len = %d, want 0", len(listedMissing))
	}

	// ListRecent(0, -1, "") clamps to limit=20 offset=0 and uses default page
	// bounds. The contract is: limit <= 0 → 20, offset < 0 → 0. The default
	// page is the same WHERE/ORDER BY shape as ListRecent(100, 0, ""), so the
	// non-dismissed contract slice and decoy must all appear.
	listedDefault, totalDefault, err := repo.ListRecent(ctx, 0, -1, "")
	if err != nil {
		t.Fatalf("ListRecent(default) returned error: %v", err)
	}
	if totalDefault != baselineTotal+2 {
		t.Fatalf("ListRecent(default) total = %d, want %d", totalDefault, baselineTotal+2)
	}
	// Exact page-length assertion: baseline + 2 contract rows is well under
	// the default limit of 20, so the default-clamped page must contain
	// every non-dismissed row (no truncation). A regression that set the
	// default limit too low — or one that double-applied a limit clamp on
	// the count vs. list paths — would be caught. The asserted page must
	// also equal the explicit ListRecent(100, 0, "") slice above it under
	// the contract.
	if len(listedDefault) != baselineTotal+2 {
		t.Fatalf("ListRecent(default) len = %d, want %d (every non-dismissed row, no truncation under default clamp)", len(listedDefault), baselineTotal+2)
	}
	if len(listedDefault) != len(listed) {
		t.Fatalf("ListRecent(default) len = %d, want %d (ListRecent(100, 0, \"\") equivalent under contract)", len(listedDefault), len(listed))
	}
	contractDefault := filterRecommendationContractRows(listedDefault)
	if len(contractDefault) != 2 {
		t.Fatalf("ListRecent(default) contract len = %d, want 2", len(contractDefault))
	}

	// DeleteByBookIDAndSource removes only the llm rows on alpha. Since
	// alphaLLM is dismissed but still present, this should remove it. The
	// manual alpha and the llm beta must survive.
	llmSource := recommendationContractSourcePrefix + "llm"
	if err := repo.DeleteByBookIDAndSource(ctx, bookAlphaID, llmSource); err != nil {
		t.Fatalf("DeleteByBookIDAndSource(alpha, llm) returned error: %v", err)
	}
	assertRecommendationNotFound(t, repo, alphaLLM.ID)

	gotManual, err := repo.GetByID(ctx, alphaManual.ID)
	if err != nil {
		t.Fatalf("GetByID(alphaManual after DeleteByBookIDAndSource) returned error: %v", err)
	}
	assertRecommendationFields(t, gotManual, alphaManual)

	gotBetaLLM, err := repo.GetByID(ctx, betaLLM.ID)
	if err != nil {
		t.Fatalf("GetByID(betaLLM after DeleteByBookIDAndSource) returned error: %v", err)
	}
	assertRecommendationFields(t, gotBetaLLM, betaLLM)

	// DeleteByBookID removes the remaining beta row.
	if err := repo.DeleteByBookID(ctx, bookBetaID); err != nil {
		t.Fatalf("DeleteByBookID(beta) returned error: %v", err)
	}
	assertRecommendationNotFound(t, repo, betaLLM.ID)
	// alphaManual still exists since it's on bookAlphaID.
	if _, err := repo.GetByID(ctx, alphaManual.ID); err != nil {
		t.Fatalf("GetByID(alphaManual after DeleteByBookID(beta)) returned error: %v", err)
	}

	// DeleteByBookID and DeleteByBookIDAndSource on missing IDs do NOT return
	// an error — the production methods don't return ErrNotFound, they just
	// affect 0 rows. Documented behavior.
	if err := repo.DeleteByBookID(ctx, -1); err != nil {
		t.Fatalf("DeleteByBookID(-1) returned error: %v, want nil (documented zero-rows-affected behavior)", err)
	}
	if err := repo.DeleteByBookIDAndSource(ctx, -1, "missing"); err != nil {
		t.Fatalf("DeleteByBookIDAndSource(-1, missing) returned error: %v, want nil (documented zero-rows-affected behavior)", err)
	}
}

func createRecommendationContractBook(t *testing.T, database *DB, title string) int64 {
	t.Helper()

	return createRecommendationBook(t, database, title)
}

func createRecommendationDecoyBook(t *testing.T, database *DB) int64 {
	t.Helper()

	return createRecommendationBook(t, database, recommendationContractDecoyTitle)
}

func createRecommendationBook(t *testing.T, database *DB, title string) int64 {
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
		t.Fatalf("creating recommendation contract book %q: %v", title, err)
	}
	return id
}

func filterRecommendationContractRows(recs []models.Recommendation) []models.Recommendation {
	var contractRecs []models.Recommendation
	for _, r := range recs {
		if strings.HasPrefix(r.Source, recommendationContractSourcePrefix) {
			contractRecs = append(contractRecs, r)
		}
	}
	return contractRecs
}

func assertRecommendationFields(t *testing.T, got, want *models.Recommendation) {
	t.Helper()

	if got == nil {
		t.Fatal("recommendation = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("recommendation.ID = %d, want %d", got.ID, want.ID)
	}
	if got.BookID != want.BookID {
		t.Fatalf("recommendation.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.Title != want.Title {
		t.Fatalf("recommendation.Title = %q, want %q", got.Title, want.Title)
	}
	if got.Author != want.Author {
		t.Fatalf("recommendation.Author = %q, want %q", got.Author, want.Author)
	}
	if got.Reason != want.Reason {
		t.Fatalf("recommendation.Reason = %q, want %q", got.Reason, want.Reason)
	}
	if got.Confidence != want.Confidence {
		t.Fatalf("recommendation.Confidence = %v, want %v", got.Confidence, want.Confidence)
	}
	if got.Source != want.Source {
		t.Fatalf("recommendation.Source = %q, want %q", got.Source, want.Source)
	}
	if got.GeneratedAt.Time.UnixMilli() != want.GeneratedAt.Time.UnixMilli() {
		t.Fatalf("recommendation.GeneratedAt = %d, want %d", got.GeneratedAt.Time.UnixMilli(), want.GeneratedAt.Time.UnixMilli())
	}
	if got.Dismissed != want.Dismissed {
		t.Fatalf("recommendation.Dismissed = %v, want %v", got.Dismissed, want.Dismissed)
	}
}

func assertRecommendationNotFound(t *testing.T, repo *RecommendationRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) recommendation = %+v, want nil", id, got)
	}
}

// assertRecommendationAuthorIsNull probes the raw author column and fails
// if it is non-NULL. The nullString write helper converts an empty string
// to SQL NULL, so a contract row written with Author="" must store NULL in
// the column. A regression that wrote the empty string verbatim would still
// round-trip as "" via sql.NullString on the read path, so only the raw
// probe catches it.
func assertRecommendationAuthorIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT author IS NULL FROM recommendations WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationAuthorIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("recommendations.author for id %d is non-NULL, want NULL (nullString writes NULL for empty)", id)
	}
}

// assertRecommendationAuthorNotNull probes the raw author column and fails
// if it is NULL. Complements assertRecommendationAuthorIsNull so both
// branches of the nullString write are pinned by the contract.
func assertRecommendationAuthorNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT author IS NULL FROM recommendations WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationAuthorNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("recommendations.author for id %d is NULL, want non-NULL stored value", id)
	}
}

// assertRecommendationReasonIsNull probes the raw reason column and fails
// if it is non-NULL. The nullString write helper converts an empty string
// to SQL NULL, so a contract row written with Reason="" must store NULL in
// the column.
func assertRecommendationReasonIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT reason IS NULL FROM recommendations WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationReasonIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("recommendations.reason for id %d is non-NULL, want NULL (nullString writes NULL for empty)", id)
	}
}

// assertRecommendationReasonNotNull probes the raw reason column and fails
// if it is NULL. Complements assertRecommendationReasonIsNull so both
// branches of the nullString write are pinned by the contract.
func assertRecommendationReasonNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT reason IS NULL FROM recommendations WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationReasonNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("recommendations.reason for id %d is NULL, want non-NULL stored value", id)
	}
}
