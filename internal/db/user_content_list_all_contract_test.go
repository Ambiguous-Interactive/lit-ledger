package db

import (
	"context"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	listAllContractSlug = "user_content_list_all"

	listAllContractBookTitlePrefix  = "Contract List All Book "
	listAllContractBookTitlePattern = listAllContractBookTitlePrefix + "%"
	listAllContractDecoyBookTitle   = "Seed Decoy List All Book"

	listAllContractUserDisplayNamePrefix  = userContentContractUserDisplayNamePrefix + "ListAll "
	listAllContractUserDisplayNamePattern = listAllContractUserDisplayNamePrefix + "%"
	listAllContractUserADisplayName       = listAllContractUserDisplayNamePrefix + "A"
	listAllContractUserBDisplayName       = listAllContractUserDisplayNamePrefix + "B"
)

// TestUserContentListAllByUserContract exercises the Phase 5 export list-all
// methods (UserRatingRepository / UserReviewRepository /
// ReadingStatusRepository.ListAllByUser) against both SQLite (locally) and the
// CI-provisioned Postgres service via the shared repository contract harness.
//
// Each sub-contract seeds its own user (userA) plus a decoy row owned by a
// DIFFERENT user (userB) so the per-user isolation assertion proves ownership
// scoping, not just set membership (Rule 32). ListAllByUser is unbounded
// (full dump, ORDER BY id ASC) so the assertions pin the exact owned rows and
// their ascending-id ordering.
func TestUserContentListAllByUserContract(t *testing.T) {
	runRepositoryContract(t, listAllContractSlug, func(t *testing.T, database *DB) {
		cleanListAllContractTables(t, database)
		t.Cleanup(func() {
			cleanListAllContractTables(t, database)
		})

		userA := createUserContentContractUser(t, database, listAllContractUserADisplayName)
		userB := createUserContentContractUser(t, database, listAllContractUserBDisplayName)

		runRatingListAllContract(t, database, userA, userB)
		runReviewListAllContract(t, database, userA, userB)
		runReadingStatusListAllContract(t, database, userA, userB)
	})
}

func cleanListAllContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, listAllContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM user_ratings WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args:  []any{listAllContractUserDisplayNamePattern},
		},
		{
			query: `DELETE FROM user_reviews WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args:  []any{listAllContractUserDisplayNamePattern},
		},
		{
			query: `DELETE FROM reading_status WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args:  []any{listAllContractUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{listAllContractBookTitlePattern, listAllContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{listAllContractUserDisplayNamePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning list-all contract table with %q: %v", query, err)
		}
	}
}

func runRatingListAllContract(t *testing.T, database *DB, userA, userB int64) {
	t.Helper()

	ctx := context.Background()
	repo := NewUserRatingRepository(database)

	// userID guard.
	for _, bad := range []int64{0, -1} {
		if _, err := repo.ListAllByUser(ctx, bad); err == nil {
			t.Fatalf("rating ListAllByUser(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}

	// Empty before any seed.
	got, err := repo.ListAllByUser(ctx, userA)
	if err != nil {
		t.Fatalf("rating ListAllByUser(userA empty) returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("rating ListAllByUser(userA empty) len = %d, want 0", len(got))
	}

	// Decoy owned by userB.
	decoyBookID := createUserContentContractBook(t, database, listAllContractDecoyBookTitle)
	if _, err := repo.Create(ctx, userB, &models.UserRating{BookID: decoyBookID, Rating: 4}); err != nil {
		t.Fatalf("rating Create(userB decoy) returned error: %v", err)
	}

	// userA owns two rows; capture their ids to assert ascending-id ordering.
	bookAID := createUserContentContractBook(t, database, listAllContractBookTitlePrefix+"Rating Alpha")
	bookBID := createUserContentContractBook(t, database, listAllContractBookTitlePrefix+"Rating Beta")
	r1 := &models.UserRating{BookID: bookAID, Rating: 5}
	if _, err := repo.Create(ctx, userA, r1); err != nil {
		t.Fatalf("rating Create(userA alpha) returned error: %v", err)
	}
	r2 := &models.UserRating{BookID: bookBID, Rating: 3}
	if _, err := repo.Create(ctx, userA, r2); err != nil {
		t.Fatalf("rating Create(userA beta) returned error: %v", err)
	}

	got, err = repo.ListAllByUser(ctx, userA)
	if err != nil {
		t.Fatalf("rating ListAllByUser(userA) returned error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("rating ListAllByUser(userA) len = %d, want 2 (per-user scope, decoy excluded) in %+v", len(got), got)
	}
	if got[0].ID != r1.ID || got[1].ID != r2.ID {
		t.Fatalf("rating ListAllByUser(userA) ORDER BY id ASC violated: got ids [%d, %d], want [%d, %d]", got[0].ID, got[1].ID, r1.ID, r2.ID)
	}
	for _, r := range got {
		if r.BookID == decoyBookID {
			t.Fatalf("rating ListAllByUser(userA) leaked userB decoy book_id %d", decoyBookID)
		}
	}
}

func runReviewListAllContract(t *testing.T, database *DB, userA, userB int64) {
	t.Helper()

	ctx := context.Background()
	repo := NewUserReviewRepository(database)

	for _, bad := range []int64{0, -1} {
		if _, err := repo.ListAllByUser(ctx, bad); err == nil {
			t.Fatalf("review ListAllByUser(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}

	got, err := repo.ListAllByUser(ctx, userA)
	if err != nil {
		t.Fatalf("review ListAllByUser(userA empty) returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("review ListAllByUser(userA empty) len = %d, want 0", len(got))
	}

	decoyBookID := createUserContentContractBook(t, database, listAllContractBookTitlePrefix+"Review Decoy")
	if _, err := repo.Create(ctx, userB, &models.UserReview{BookID: decoyBookID, ReviewText: "decoy review", ContainsSpoilers: true}); err != nil {
		t.Fatalf("review Create(userB decoy) returned error: %v", err)
	}

	bookAID := createUserContentContractBook(t, database, listAllContractBookTitlePrefix+"Review Alpha")
	bookBID := createUserContentContractBook(t, database, listAllContractBookTitlePrefix+"Review Beta")
	rv1 := &models.UserReview{BookID: bookAID, ReviewText: "alpha review", ContainsSpoilers: false}
	if _, err := repo.Create(ctx, userA, rv1); err != nil {
		t.Fatalf("review Create(userA alpha) returned error: %v", err)
	}
	rv2 := &models.UserReview{BookID: bookBID, ReviewText: "beta review", ContainsSpoilers: true}
	if _, err := repo.Create(ctx, userA, rv2); err != nil {
		t.Fatalf("review Create(userA beta) returned error: %v", err)
	}

	got, err = repo.ListAllByUser(ctx, userA)
	if err != nil {
		t.Fatalf("review ListAllByUser(userA) returned error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("review ListAllByUser(userA) len = %d, want 2 (per-user scope, decoy excluded) in %+v", len(got), got)
	}
	if got[0].ID != rv1.ID || got[1].ID != rv2.ID {
		t.Fatalf("review ListAllByUser(userA) ORDER BY id ASC violated: got ids [%d, %d], want [%d, %d]", got[0].ID, got[1].ID, rv1.ID, rv2.ID)
	}
	// Round-trip the contains_spoilers boolean from the scan path.
	if got[0].ContainsSpoilers != false || got[1].ContainsSpoilers != true {
		t.Fatalf("review ListAllByUser(userA) contains_spoilers round-trip wrong: got [%v, %v], want [false, true]", got[0].ContainsSpoilers, got[1].ContainsSpoilers)
	}
	for _, r := range got {
		if r.BookID == decoyBookID {
			t.Fatalf("review ListAllByUser(userA) leaked userB decoy book_id %d", decoyBookID)
		}
	}
}

func runReadingStatusListAllContract(t *testing.T, database *DB, userA, userB int64) {
	t.Helper()

	ctx := context.Background()
	repo := NewReadingStatusRepository(database)

	for _, bad := range []int64{0, -1} {
		if _, err := repo.ListAllByUser(ctx, bad); err == nil {
			t.Fatalf("reading status ListAllByUser(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}

	got, err := repo.ListAllByUser(ctx, userA)
	if err != nil {
		t.Fatalf("reading status ListAllByUser(userA empty) returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("reading status ListAllByUser(userA empty) len = %d, want 0", len(got))
	}

	decoyBookID := createUserContentContractBook(t, database, listAllContractBookTitlePrefix+"Status Decoy")
	if err := repo.Upsert(ctx, userB, &models.ReadingStatus{BookID: decoyBookID, Status: "want_to_read"}); err != nil {
		t.Fatalf("reading status Upsert(userB decoy) returned error: %v", err)
	}

	bookAID := createUserContentContractBook(t, database, listAllContractBookTitlePrefix+"Status Alpha")
	bookBID := createUserContentContractBook(t, database, listAllContractBookTitlePrefix+"Status Beta")
	// status="reading" auto-sets StartedAt; status="read" auto-sets FinishedAt —
	// exercises the nullable timestamp scan path in ListAllByUser.
	if err := repo.Upsert(ctx, userA, &models.ReadingStatus{BookID: bookAID, Status: "reading"}); err != nil {
		t.Fatalf("reading status Upsert(userA alpha) returned error: %v", err)
	}
	if err := repo.Upsert(ctx, userA, &models.ReadingStatus{BookID: bookBID, Status: "read"}); err != nil {
		t.Fatalf("reading status Upsert(userA beta) returned error: %v", err)
	}

	got, err = repo.ListAllByUser(ctx, userA)
	if err != nil {
		t.Fatalf("reading status ListAllByUser(userA) returned error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("reading status ListAllByUser(userA) len = %d, want 2 (per-user scope, decoy excluded) in %+v", len(got), got)
	}
	// ORDER BY id ASC: alpha was upserted before beta, so its id sorts first.
	if got[0].BookID != bookAID || got[1].BookID != bookBID {
		t.Fatalf("reading status ListAllByUser(userA) ORDER BY id ASC violated: got bookIDs [%d, %d], want [%d, %d]", got[0].BookID, got[1].BookID, bookAID, bookBID)
	}
	if got[0].Status != "reading" || got[0].StartedAt == nil {
		t.Fatalf("reading status ListAllByUser(userA)[0] = %+v, want status=reading with non-nil StartedAt", got[0])
	}
	if got[1].Status != "read" || got[1].FinishedAt == nil {
		t.Fatalf("reading status ListAllByUser(userA)[1] = %+v, want status=read with non-nil FinishedAt", got[1])
	}
	for _, s := range got {
		if s.BookID == decoyBookID {
			t.Fatalf("reading status ListAllByUser(userA) leaked userB decoy book_id %d", decoyBookID)
		}
	}
}
