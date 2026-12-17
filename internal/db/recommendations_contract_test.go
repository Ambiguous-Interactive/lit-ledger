package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	recommendationContractSlug          = "recommendation"
	recommendationContractTitlePrefix   = "Contract Recommendation Book "
	recommendationContractTitlePattern  = recommendationContractTitlePrefix + "%"
	recommendationContractSourcePrefix  = "contract.recommendation."
	recommendationContractSourcePattern = recommendationContractSourcePrefix + "%"
	recommendationContractDecoyTitle    = "Seed Decoy Recommendation Book"
	recommendationContractUserPrefix    = "Contract Recommendation User "
	recommendationContractUserPattern   = recommendationContractUserPrefix + "%"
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
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		// recommendation_dismissals cascade when their parent recommendation is
		// deleted, but the contract seeds dismissals for the contract users too;
		// delete via the contract source / book / user joins so cleanup is
		// order-safe regardless of cascade.
		{
			query: `DELETE FROM recommendation_dismissals
				WHERE recommendation_id IN (
					SELECT id FROM recommendations
					WHERE source LIKE ?
					OR book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?))
				OR user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{recommendationContractSourcePattern, recommendationContractTitlePattern, recommendationContractDecoyTitle, recommendationContractUserPattern},
		},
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
			query: "DELETE FROM books WHERE title = ?",
			args:  []any{recommendationContractDecoyTitle},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{recommendationContractUserPattern},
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

	userA := createRecommendationContractUser(t, database, recommendationContractUserPrefix+"Alpha")
	userB := createRecommendationContractUser(t, database, recommendationContractUserPrefix+"Beta")

	assertRecommendationUserIDGuard(t, repo)

	assertRecommendationNotFound(t, repo, userA, -1)

	bookAlphaID := createRecommendationContractBook(t, database, recommendationContractTitlePrefix+"Alpha")
	bookBetaID := createRecommendationContractBook(t, database, recommendationContractTitlePrefix+"Beta")

	// non-contract decoy book + decoy recommendation, dismissed by userB, keeps
	// the ListRecent set-membership isolation exercised even when no migration
	// seeds this table.
	decoyBookID := createRecommendationDecoyBook(t, database)
	decoy := &models.Recommendation{
		BookID:      decoyBookID,
		Title:       "Seed Decoy Recommendation",
		Author:      "Seed Decoy Author",
		Reason:      "seed decoy reason",
		Confidence:  0.42,
		Source:      "seed.decoy.recommendation",
		GeneratedAt: models.FromUnixMilli(1_700_000_000_000),
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	if err := repo.Dismiss(ctx, userB, decoy.ID); err != nil {
		t.Fatalf("Dismiss(userB, decoy) returned error: %v", err)
	}

	// Per-user baselines, captured after the decoy. The decoy is dismissed by
	// userB, so userA's ListRecent baseline includes it while userB's excludes
	// it: capture each user's own baseline.
	_, baselineTotalA, err := repo.ListRecent(ctx, userA, 1, 0, "")
	if err != nil {
		t.Fatalf("ListRecent(userA baseline) returned error: %v", err)
	}

	alphaLLM := &models.Recommendation{
		BookID:      bookAlphaID,
		Title:       "Contract Recommendation Alpha LLM",
		Author:      "Author Alpha",
		Reason:      "Strongly matches reader history.",
		Confidence:  0.9,
		Source:      recommendationContractSourcePrefix + "llm",
		GeneratedAt: models.FromUnixMilli(1_700_000_000_300),
	}
	// alphaManual: empty Author/Reason to exercise the nullString round-trip.
	alphaManual := &models.Recommendation{
		BookID:      bookAlphaID,
		Title:       "Contract Recommendation Alpha Manual",
		Author:      "",
		Reason:      "",
		Confidence:  0.5,
		Source:      recommendationContractSourcePrefix + "manual",
		GeneratedAt: models.FromUnixMilli(1_700_000_000_200),
	}
	betaLLM := &models.Recommendation{
		BookID:      bookBetaID,
		Title:       "Contract Recommendation Beta LLM",
		Author:      "Author Beta",
		Reason:      "Recommended via embedding similarity.",
		Confidence:  0.75,
		Source:      recommendationContractSourcePrefix + "llm",
		GeneratedAt: models.FromUnixMilli(1_700_000_000_100),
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

	// Raw-SQL probes pin the write-side NULL behavior for empty/non-empty
	// author/reason.
	assertRecommendationAuthorIsNull(t, database, alphaManual.ID)
	assertRecommendationAuthorNotNull(t, database, alphaLLM.ID)
	assertRecommendationReasonIsNull(t, database, alphaManual.ID)
	assertRecommendationReasonNotNull(t, database, alphaLLM.ID)

	// GetByID for userA: all populated, none dismissed.
	for _, want := range []*models.Recommendation{alphaLLM, alphaManual, betaLLM} {
		got, err := repo.GetByID(ctx, userA, want.ID)
		if err != nil {
			t.Fatalf("GetByID(userA, %d) returned error: %v", want.ID, err)
		}
		assertRecommendationFieldsDismissed(t, got, want, false)
	}

	// ListByBookID(userA, bookAlpha, false) returns both alpha rows ordered by
	// confidence DESC.
	alphaListA, err := repo.ListByBookID(ctx, userA, bookAlphaID, false)
	if err != nil {
		t.Fatalf("ListByBookID(userA, alpha, false) returned error: %v", err)
	}
	if len(alphaListA) != 2 {
		t.Fatalf("ListByBookID(userA, alpha, false) len = %d, want 2", len(alphaListA))
	}
	assertRecommendationFieldsDismissed(t, &alphaListA[0], alphaLLM, false)
	assertRecommendationFieldsDismissed(t, &alphaListA[1], alphaManual, false)

	// userA dismisses alphaLLM. It must disappear from userA's non-dismissed
	// list but still appear for userB (cross-user invisibility).
	if err := repo.Dismiss(ctx, userA, alphaLLM.ID); err != nil {
		t.Fatalf("Dismiss(userA, alphaLLM) returned error: %v", err)
	}
	// Idempotent second dismiss is a no-op, not an error.
	if err := repo.Dismiss(ctx, userA, alphaLLM.ID); err != nil {
		t.Fatalf("Dismiss(userA, alphaLLM) repeated returned error: %v", err)
	}

	gotAlphaLLMA, err := repo.GetByID(ctx, userA, alphaLLM.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, alphaLLM after Dismiss) returned error: %v", err)
	}
	if !gotAlphaLLMA.Dismissed {
		t.Fatalf("GetByID(userA, alphaLLM after Dismiss).Dismissed = false, want true")
	}
	gotAlphaLLMB, err := repo.GetByID(ctx, userB, alphaLLM.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, alphaLLM after userA Dismiss) returned error: %v", err)
	}
	if gotAlphaLLMB.Dismissed {
		t.Fatalf("GetByID(userB, alphaLLM).Dismissed = true after only userA dismissed it; cross-user dismissal leak")
	}

	// The global dismissed column must be untouched by the per-user dismiss.
	if got := rawRecommendationDismissed(t, database, alphaLLM.ID); got {
		t.Fatalf("recommendations.dismissed for alphaLLM = true after a per-user Dismiss; the global column must stay at its default")
	}

	// Dismiss(missing) returns ErrNotFound.
	if err := repo.Dismiss(ctx, userA, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Dismiss(userA, -1) error = %v, want ErrNotFound", err)
	}

	// userA's non-dismissed alpha list now excludes alphaLLM.
	alphaListA, err = repo.ListByBookID(ctx, userA, bookAlphaID, false)
	if err != nil {
		t.Fatalf("ListByBookID(userA, alpha, false after Dismiss) returned error: %v", err)
	}
	if len(alphaListA) != 1 {
		t.Fatalf("ListByBookID(userA, alpha, false after Dismiss) len = %d, want 1", len(alphaListA))
	}
	assertRecommendationFieldsDismissed(t, &alphaListA[0], alphaManual, false)

	// userB still sees both alpha rows as non-dismissed.
	alphaListB, err := repo.ListByBookID(ctx, userB, bookAlphaID, false)
	if err != nil {
		t.Fatalf("ListByBookID(userB, alpha, false) returned error: %v", err)
	}
	if len(alphaListB) != 2 {
		t.Fatalf("ListByBookID(userB, alpha, false) len = %d, want 2 (userB dismissed nothing on alpha)", len(alphaListB))
	}
	for _, rec := range alphaListB {
		if rec.Dismissed {
			t.Fatalf("ListByBookID(userB, alpha, false) returned a dismissed row %q for userB", rec.Title)
		}
	}

	// includeDismissed=true for userA returns both, with alphaLLM marked dismissed.
	alphaIncludeA, err := repo.ListByBookID(ctx, userA, bookAlphaID, true)
	if err != nil {
		t.Fatalf("ListByBookID(userA, alpha, true) returned error: %v", err)
	}
	if len(alphaIncludeA) != 2 {
		t.Fatalf("ListByBookID(userA, alpha, true) len = %d, want 2", len(alphaIncludeA))
	}
	alphaLLM.Dismissed = true
	assertRecommendationFieldsDismissed(t, &alphaIncludeA[0], alphaLLM, true)
	alphaManualWant := *alphaManual
	assertRecommendationFieldsDismissed(t, &alphaIncludeA[1], &alphaManualWant, false)

	// ListRecent for userA: non-dismissed (by userA) contract rows are
	// alphaManual + betaLLM = baseline + 2. alphaLLM (dismissed by userA) is
	// excluded.
	listedA, totalA, err := repo.ListRecent(ctx, userA, 100, 0, "")
	if err != nil {
		t.Fatalf("ListRecent(userA all) returned error: %v", err)
	}
	if totalA != baselineTotalA+2 {
		t.Fatalf("ListRecent(userA all) total = %d, want %d", totalA, baselineTotalA+2)
	}
	contractListedA := filterRecommendationContractRows(listedA)
	if len(contractListedA) != 2 {
		t.Fatalf("ListRecent(userA all) contract len = %d, want 2 in %+v", len(contractListedA), listedA)
	}
	for _, rec := range contractListedA {
		if rec.ID == alphaLLM.ID {
			t.Fatalf("ListRecent(userA all) included alphaLLM dismissed by userA")
		}
		if rec.Dismissed {
			t.Fatalf("ListRecent(userA all) returned a dismissed row %+v", rec)
		}
	}

	// ListRecent for userB: userB dismissed only the decoy, so all three
	// contract rows are non-dismissed for userB.
	listedB, _, err := repo.ListRecent(ctx, userB, 100, 0, "")
	if err != nil {
		t.Fatalf("ListRecent(userB all) returned error: %v", err)
	}
	if len(filterRecommendationContractRows(listedB)) != 3 {
		t.Fatalf("ListRecent(userB all) contract len = %d, want 3 (userB dismissed none of the contract rows)", len(filterRecommendationContractRows(listedB)))
	}

	// Source filter for userA: only the manual contract source row.
	manualSource := recommendationContractSourcePrefix + "manual"
	listedManualA, totalManualA, err := repo.ListRecent(ctx, userA, 100, 0, manualSource)
	if err != nil {
		t.Fatalf("ListRecent(userA, manual) returned error: %v", err)
	}
	if totalManualA != 1 {
		t.Fatalf("ListRecent(userA, manual) total = %d, want 1", totalManualA)
	}
	if len(listedManualA) != 1 {
		t.Fatalf("ListRecent(userA, manual) len = %d, want 1", len(listedManualA))
	}
	assertRecommendationFieldsDismissed(t, &listedManualA[0], alphaManual, false)

	// Missing source returns total=0 and an empty page.
	listedMissing, totalMissing, err := repo.ListRecent(ctx, userA, 100, 0, "missing")
	if err != nil {
		t.Fatalf("ListRecent(userA, missing source) returned error: %v", err)
	}
	if totalMissing != 0 || len(listedMissing) != 0 {
		t.Fatalf("ListRecent(userA, missing source) total=%d len=%d, want 0/0", totalMissing, len(listedMissing))
	}

	// Default clamp page equals the explicit page for userA.
	listedDefaultA, totalDefaultA, err := repo.ListRecent(ctx, userA, 0, -1, "")
	if err != nil {
		t.Fatalf("ListRecent(userA, default) returned error: %v", err)
	}
	if totalDefaultA != baselineTotalA+2 {
		t.Fatalf("ListRecent(userA, default) total = %d, want %d", totalDefaultA, baselineTotalA+2)
	}
	if len(listedDefaultA) != len(listedA) {
		t.Fatalf("ListRecent(userA, default) len = %d, want %d", len(listedDefaultA), len(listedA))
	}

	// DeleteByBookIDAndSource removes the llm rows on alpha for everyone
	// (global). alphaLLM (dismissed by userA) is removed, manual + beta survive.
	llmSource := recommendationContractSourcePrefix + "llm"
	if err := repo.DeleteByBookIDAndSource(ctx, bookAlphaID, llmSource); err != nil {
		t.Fatalf("DeleteByBookIDAndSource(alpha, llm) returned error: %v", err)
	}
	assertRecommendationNotFound(t, repo, userA, alphaLLM.ID)
	assertRecommendationNotFound(t, repo, userB, alphaLLM.ID)

	gotManual, err := repo.GetByID(ctx, userA, alphaManual.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, alphaManual after DeleteByBookIDAndSource) returned error: %v", err)
	}
	assertRecommendationFieldsDismissed(t, gotManual, alphaManual, false)

	gotBetaLLM, err := repo.GetByID(ctx, userA, betaLLM.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, betaLLM after DeleteByBookIDAndSource) returned error: %v", err)
	}
	assertRecommendationFieldsDismissed(t, gotBetaLLM, betaLLM, false)

	// DeleteByBookID removes the remaining beta row globally.
	if err := repo.DeleteByBookID(ctx, bookBetaID); err != nil {
		t.Fatalf("DeleteByBookID(beta) returned error: %v", err)
	}
	assertRecommendationNotFound(t, repo, userA, betaLLM.ID)
	if _, err := repo.GetByID(ctx, userA, alphaManual.ID); err != nil {
		t.Fatalf("GetByID(userA, alphaManual after DeleteByBookID(beta)) returned error: %v", err)
	}

	// Delete on missing IDs is a documented zero-rows no-op (not ErrNotFound).
	if err := repo.DeleteByBookID(ctx, -1); err != nil {
		t.Fatalf("DeleteByBookID(-1) returned error: %v, want nil", err)
	}
	if err := repo.DeleteByBookIDAndSource(ctx, -1, "missing"); err != nil {
		t.Fatalf("DeleteByBookIDAndSource(-1, missing) returned error: %v, want nil", err)
	}
}

func createRecommendationContractUser(t *testing.T, database *DB, displayName string) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO users (display_name, email, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; user fields are still bound as parameters
	if err := database.Writer().QueryRowContext(context.Background(), query,
		displayName, displayName+"@contract.recommendation.example.test", "active",
		userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&id); err != nil {
		t.Fatalf("creating recommendation contract user %q: %v", displayName, err)
	}
	return id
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

// rawRecommendationDismissed probes the GLOBAL dismissed column directly so the
// contract can prove a per-user Dismiss does NOT mutate the vestigial flag.
func rawRecommendationDismissed(t *testing.T, database *DB, id int64) bool {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT dismissed FROM recommendations WHERE id = ?")
	var dismissed int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&dismissed); err != nil {
		t.Fatalf("rawRecommendationDismissed(%d) returned error: %v", id, err)
	}
	return dismissed != 0
}

func assertRecommendationUserIDGuard(t *testing.T, repo *RecommendationRepository) {
	t.Helper()
	ctx := context.Background()
	for _, bad := range []int64{0, -1} {
		if _, err := repo.GetByID(ctx, bad, 1); err == nil {
			t.Fatalf("GetByID(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if _, err := repo.ListByBookID(ctx, bad, 1, false); err == nil {
			t.Fatalf("ListByBookID(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if _, _, err := repo.ListRecent(ctx, bad, 10, 0, ""); err == nil {
			t.Fatalf("ListRecent(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if err := repo.Dismiss(ctx, bad, 1); err == nil {
			t.Fatalf("Dismiss(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
	}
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

func assertRecommendationFieldsDismissed(t *testing.T, got, want *models.Recommendation, wantDismissed bool) {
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
	if got.Dismissed != wantDismissed {
		t.Fatalf("recommendation.Dismissed = %v, want %v", got.Dismissed, wantDismissed)
	}
}

func assertRecommendationNotFound(t *testing.T, repo *RecommendationRepository, userID, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), userID, id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d, %d) error = %v, want ErrNotFound", userID, id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d, %d) recommendation = %+v, want nil", userID, id, got)
	}
}

// assertRecommendationAuthorIsNull probes the raw author column and fails if it
// is non-NULL (nullString writes NULL for empty strings).
func assertRecommendationAuthorIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertRecommendationColumnNull(t, database, "author", id, true)
}

func assertRecommendationAuthorNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertRecommendationColumnNull(t, database, "author", id, false)
}

func assertRecommendationReasonIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertRecommendationColumnNull(t, database, "reason", id, true)
}

func assertRecommendationReasonNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertRecommendationColumnNull(t, database, "reason", id, false)
}

// assertRecommendationColumnNull probes a raw text column and asserts its
// NULL-ness, pinning both branches of the nullString write helper. The column
// name comes from a fixed test-local allow-list, never caller input.
func assertRecommendationColumnNull(t *testing.T, database *DB, column string, id int64, wantNull bool) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT " + column + " IS NULL FROM recommendations WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned; column is a fixed allow-list constant and id is bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertRecommendationColumnNull(%q, %d) returned error: %v", column, id, err)
	}
	if isNull != wantNull {
		t.Fatalf("recommendations.%s for id %d IS NULL = %v, want %v", column, id, isNull, wantNull)
	}
}
