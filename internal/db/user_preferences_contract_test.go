package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	userPreferenceContractSlug = "user_preferences"

	// Contract user display names. Both share the
	// userContentContractUserDisplayNamePrefix so cleanup can wipe them via a
	// `display_name LIKE` pattern after the child preference rows.
	userPreferenceContractUserDisplayNamePrefix  = userContentContractUserDisplayNamePrefix + "Preference "
	userPreferenceContractUserDisplayNamePattern = userPreferenceContractUserDisplayNamePrefix + "%"
	userPreferenceContractUserADisplayName       = userPreferenceContractUserDisplayNamePrefix + "A"
	userPreferenceContractUserBDisplayName       = userPreferenceContractUserDisplayNamePrefix + "B"
	userPreferenceContractCascadeUserDisplayName = userPreferenceContractUserDisplayNamePrefix + "Cascade"
)

// TestUserPreferenceRepositoryContract exercises UserPreferenceRepository
// against both SQLite (locally) and the CI-provisioned Postgres service via the
// shared repository contract harness.
func TestUserPreferenceRepositoryContract(t *testing.T) {
	runRepositoryContract(t, userPreferenceContractSlug, func(t *testing.T, database *DB) {
		cleanUserPreferenceContractTables(t, database)
		t.Cleanup(func() {
			cleanUserPreferenceContractTables(t, database)
		})
		runUserPreferenceRepositoryContract(t, database)
	})
}

// cleanUserPreferenceContractTables wipes preference rows for the seeded
// contract users, then the seeded users themselves — in FK order (child
// preferences first, then users). `user_preferences.user_id` FK-cascades from
// `users`, but the harness convention is to wipe the dependent table first so a
// future migration that drops the cascade does not silently leak.
func cleanUserPreferenceContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, userPreferenceContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM user_preferences
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{userPreferenceContractUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{userPreferenceContractUserDisplayNamePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning user preference contract table with %q: %v", query, err)
		}
	}
}

func runUserPreferenceRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewUserPreferenceRepository(database)

	userA := createUserContentContractUser(t, database, userPreferenceContractUserADisplayName)
	userB := createUserContentContractUser(t, database, userPreferenceContractUserBDisplayName)

	// --- userID guard: a non-positive principal must fail fast before the DB. ---
	for _, bad := range []int64{0, -1} {
		if _, err := repo.Get(ctx, bad); err == nil {
			t.Fatalf("Get(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
		if err := repo.Upsert(ctx, bad, &models.UserPreferences{}); err == nil {
			t.Fatalf("Upsert(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}

	// --- Get on a user with no row returns ErrNotFound. ---
	if got, err := repo.Get(ctx, userA); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(userA, no row) error = %v, want ErrNotFound (got %+v)", err, got)
	}

	// --- Upsert then Get round-trips both namespaces byte-for-byte. ---
	wantA := &models.UserPreferences{
		NotificationPreferences: models.NotificationPreferences{
			EmailEnabled:           true,
			PushEnabled:            false,
			RecommendationsEnabled: true,
		},
		ReadingPreferences: models.ReadingPreferences{
			Theme:           models.PreferenceThemeDark,
			DefaultBookView: models.PreferenceBookViewList,
		},
	}
	if err := repo.Upsert(ctx, userA, wantA); err != nil {
		t.Fatalf("Upsert(userA insert) returned error: %v", err)
	}
	if wantA.UpdatedAt.Time.IsZero() {
		t.Fatalf("Upsert(userA insert) did not set UpdatedAt on the caller struct: %+v", wantA.UpdatedAt)
	}
	if wantA.CreatedAt.Time.IsZero() {
		t.Fatalf("Upsert(userA insert) did not set CreatedAt on the caller struct: %+v", wantA.CreatedAt)
	}

	gotA, err := repo.Get(ctx, userA)
	if err != nil {
		t.Fatalf("Get(userA after insert) returned error: %v", err)
	}
	assertNotificationPreferencesEqual(t, gotA.NotificationPreferences, wantA.NotificationPreferences)
	assertReadingPreferencesEqual(t, gotA.ReadingPreferences, wantA.ReadingPreferences)
	if gotA.CreatedAt.Time.IsZero() {
		t.Fatalf("Get(userA after insert) CreatedAt not persisted: %+v", gotA.CreatedAt)
	}
	if gotA.UpdatedAt.Time.IsZero() {
		t.Fatalf("Get(userA after insert) UpdatedAt not persisted: %+v", gotA.UpdatedAt)
	}
	insertedCreatedAt := gotA.CreatedAt.Time.UnixMilli()
	insertedUpdatedAt := gotA.UpdatedAt.Time.UnixMilli()

	// --- Force created_at into a deterministic past so the second-Upsert
	// created-at-preserved / updated-at-advances assertions are exact even when
	// both Upserts land in the same wall-clock millisecond. ---
	const forcedPastMillis = int64(1_500_000_000_000)
	forceUserPreferenceTimestamps(t, database, userA, forcedPastMillis, forcedPastMillis)

	// --- Upsert twice: second Get reflects new values, created_at preserved,
	// updated_at advances. ---
	updatedA := &models.UserPreferences{
		NotificationPreferences: models.NotificationPreferences{
			EmailEnabled:           false,
			PushEnabled:            true,
			RecommendationsEnabled: false,
		},
		ReadingPreferences: models.ReadingPreferences{
			Theme:           models.PreferenceThemeLight,
			DefaultBookView: models.PreferenceBookViewGrid,
		},
	}
	if err := repo.Upsert(ctx, userA, updatedA); err != nil {
		t.Fatalf("Upsert(userA update) returned error: %v", err)
	}
	gotAAfter, err := repo.Get(ctx, userA)
	if err != nil {
		t.Fatalf("Get(userA after update) returned error: %v", err)
	}
	assertNotificationPreferencesEqual(t, gotAAfter.NotificationPreferences, updatedA.NotificationPreferences)
	assertReadingPreferencesEqual(t, gotAAfter.ReadingPreferences, updatedA.ReadingPreferences)
	if gotAAfter.CreatedAt.Time.UnixMilli() != forcedPastMillis {
		t.Fatalf("Upsert(update) created_at = %d, want preserved %d", gotAAfter.CreatedAt.Time.UnixMilli(), forcedPastMillis)
	}
	if !gotAAfter.UpdatedAt.Time.After(gotAAfter.CreatedAt.Time) {
		t.Fatalf("Upsert(update) did not advance updated_at: created_at=%v updated_at=%v", gotAAfter.CreatedAt.Time, gotAAfter.UpdatedAt.Time)
	}
	// Sanity: the original inserted timestamps are referenced so the test
	// documents what "advance" means relative to the first write.
	_ = insertedCreatedAt
	_ = insertedUpdatedAt

	// --- Per-user isolation: a decoy user with different prefs is invisible to
	// userA, and userA's update did not leak into userB. ---
	wantB := &models.UserPreferences{
		NotificationPreferences: models.DefaultNotificationPreferences(),
		ReadingPreferences:      models.DefaultReadingPreferences(),
	}
	if err := repo.Upsert(ctx, userB, wantB); err != nil {
		t.Fatalf("Upsert(userB) returned error: %v", err)
	}
	gotB, err := repo.Get(ctx, userB)
	if err != nil {
		t.Fatalf("Get(userB) returned error: %v", err)
	}
	assertNotificationPreferencesEqual(t, gotB.NotificationPreferences, wantB.NotificationPreferences)
	assertReadingPreferencesEqual(t, gotB.ReadingPreferences, wantB.ReadingPreferences)
	// userA still reflects its own (updated) values, not userB's defaults.
	gotAFinal, err := repo.Get(ctx, userA)
	if err != nil {
		t.Fatalf("Get(userA final) returned error: %v", err)
	}
	assertNotificationPreferencesEqual(t, gotAFinal.NotificationPreferences, updatedA.NotificationPreferences)
	assertReadingPreferencesEqual(t, gotAFinal.ReadingPreferences, updatedA.ReadingPreferences)

	// --- ON DELETE CASCADE: deleting a user removes its preferences row. ---
	cascadeUser := createUserContentContractUser(t, database, userPreferenceContractCascadeUserDisplayName)
	if err := repo.Upsert(ctx, cascadeUser, &models.UserPreferences{
		NotificationPreferences: models.DefaultNotificationPreferences(),
		ReadingPreferences:      models.DefaultReadingPreferences(),
	}); err != nil {
		t.Fatalf("Upsert(cascadeUser) returned error: %v", err)
	}
	if _, err := repo.Get(ctx, cascadeUser); err != nil {
		t.Fatalf("Get(cascadeUser before delete) returned error: %v", err)
	}
	deleteQuery := database.Dialect().RewritePlaceholders("DELETE FROM users WHERE id = ?")
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	if _, err := database.Writer().ExecContext(ctx, deleteQuery, cascadeUser); err != nil {
		t.Fatalf("deleting cascade user: %v", err)
	}
	if got, err := repo.Get(ctx, cascadeUser); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(cascadeUser after delete) error = %v, want ErrNotFound (ON DELETE CASCADE should have removed the row, got %+v)", err, got)
	}
}

// forceUserPreferenceTimestamps rewrites a user_preferences row's created_at /
// updated_at via raw SQL so the created-at-preserved / updated-at-advances
// assertions are exact even when two Upserts land in the same wall-clock
// millisecond.
func forceUserPreferenceTimestamps(t *testing.T, database *DB, userID, createdAt, updatedAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE user_preferences SET created_at = ?, updated_at = ? WHERE user_id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamps and user id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, createdAt, updatedAt, userID)
	if err != nil {
		t.Fatalf("forceUserPreferenceTimestamps(user=%d): %v", userID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceUserPreferenceTimestamps RowsAffected(user=%d): %v", userID, err)
	}
	if affected != 1 {
		t.Fatalf("forceUserPreferenceTimestamps(user=%d) affected = %d, want 1", userID, affected)
	}
}

func assertNotificationPreferencesEqual(t *testing.T, got, want models.NotificationPreferences) {
	t.Helper()
	if got != want {
		t.Fatalf("notification preferences = %+v, want %+v", got, want)
	}
}

func assertReadingPreferencesEqual(t *testing.T, got, want models.ReadingPreferences) {
	t.Helper()
	if got != want {
		t.Fatalf("reading preferences = %+v, want %+v", got, want)
	}
}
