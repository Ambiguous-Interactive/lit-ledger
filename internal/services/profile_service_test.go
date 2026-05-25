package services

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// profileServiceTestEnv bundles a ProfileService with the underlying
// repositories so tests can seed users/admins/content directly.
type profileServiceTestEnv struct {
	svc               *ProfileService
	database          *db.DB
	userRepo          *db.UserRepository
	preferenceRepo    *db.UserPreferenceRepository
	sessionRepo       *db.SessionRepository
	ratingRepo        *db.UserRatingRepository
	reviewRepo        *db.UserReviewRepository
	readingStatusRepo *db.ReadingStatusRepository
}

func newProfileServiceTestEnv(t *testing.T) *profileServiceTestEnv {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "profile-svc-test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	userRepo := db.NewUserRepository(database)
	preferenceRepo := db.NewUserPreferenceRepository(database)
	sessionRepo := db.NewSessionRepository(database)
	ratingRepo := db.NewUserRatingRepository(database)
	reviewRepo := db.NewUserReviewRepository(database)
	readingStatusRepo := db.NewReadingStatusRepository(database)

	svc := NewProfileService(userRepo, preferenceRepo, ratingRepo, reviewRepo, readingStatusRepo)

	return &profileServiceTestEnv{
		svc:               svc,
		database:          database,
		userRepo:          userRepo,
		preferenceRepo:    preferenceRepo,
		sessionRepo:       sessionRepo,
		ratingRepo:        ratingRepo,
		reviewRepo:        reviewRepo,
		readingStatusRepo: readingStatusRepo,
	}
}

func (e *profileServiceTestEnv) createUser(t *testing.T, displayName, email string) int64 {
	t.Helper()
	user := &models.User{DisplayName: displayName, Email: email, Status: models.UserStatusActive}
	if _, err := e.userRepo.Create(context.Background(), user); err != nil {
		t.Fatalf("createUser(%q): %v", displayName, err)
	}
	return user.ID
}

func (e *profileServiceTestEnv) grantAdmin(t *testing.T, userID int64) {
	t.Helper()
	query := e.database.Dialect().RewritePlaceholders(`
		INSERT INTO instance_admins (user_id, granted_by_user_id, bootstrap, granted_at)
		VALUES (?, NULL, 0, ?)`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; admin fields are still bound as parameters
	if _, err := e.database.Writer().ExecContext(context.Background(), query, userID, models.Now()); err != nil {
		t.Fatalf("grantAdmin(%d): %v", userID, err)
	}
}

// forcePreferenceTimestamps rewrites a user_preferences row's created_at /
// updated_at via raw SQL so created-at-preservation assertions are exact even
// when writes land in the same wall-clock millisecond.
func (e *profileServiceTestEnv) forcePreferenceTimestamps(t *testing.T, userID, createdAt, updatedAt int64) {
	t.Helper()
	query := e.database.Dialect().RewritePlaceholders(
		`UPDATE user_preferences SET created_at = ?, updated_at = ? WHERE user_id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamps and user id are still bound as parameters
	result, err := e.database.Writer().ExecContext(context.Background(), query, createdAt, updatedAt, userID)
	if err != nil {
		t.Fatalf("forcePreferenceTimestamps(user=%d): %v", userID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forcePreferenceTimestamps RowsAffected(user=%d): %v", userID, err)
	}
	if affected != 1 {
		t.Fatalf("forcePreferenceTimestamps(user=%d) affected = %d, want 1", userID, affected)
	}
}

func ptr[T any](v T) *T { return &v }

func TestProfileServiceGetProfile(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	env := newProfileServiceTestEnv(t)
	userID := env.createUser(t, "Reader One", "reader.one@example.test")

	t.Run("no stored preferences returns defaults", func(t *testing.T) {
		view, err := env.svc.GetProfile(ctx, userID)
		if err != nil {
			t.Fatalf("GetProfile returned error: %v", err)
		}
		if view.User.ID != userID {
			t.Fatalf("GetProfile User.ID = %d, want %d", view.User.ID, userID)
		}
		if view.Preferences.NotificationPreferences != models.DefaultNotificationPreferences() {
			t.Fatalf("GetProfile notification prefs = %+v, want defaults", view.Preferences.NotificationPreferences)
		}
		if view.Preferences.ReadingPreferences != models.DefaultReadingPreferences() {
			t.Fatalf("GetProfile reading prefs = %+v, want defaults", view.Preferences.ReadingPreferences)
		}
	})

	t.Run("stored preferences are returned", func(t *testing.T) {
		stored := &models.UserPreferences{
			NotificationPreferences: models.NotificationPreferences{EmailEnabled: false, PushEnabled: true, RecommendationsEnabled: false},
			ReadingPreferences:      models.ReadingPreferences{Theme: models.PreferenceThemeDark, DefaultBookView: models.PreferenceBookViewList},
		}
		if err := env.preferenceRepo.Upsert(ctx, userID, stored); err != nil {
			t.Fatalf("Upsert(stored prefs): %v", err)
		}
		view, err := env.svc.GetProfile(ctx, userID)
		if err != nil {
			t.Fatalf("GetProfile returned error: %v", err)
		}
		if view.Preferences.NotificationPreferences != stored.NotificationPreferences {
			t.Fatalf("GetProfile notification prefs = %+v, want %+v", view.Preferences.NotificationPreferences, stored.NotificationPreferences)
		}
		if view.Preferences.ReadingPreferences != stored.ReadingPreferences {
			t.Fatalf("GetProfile reading prefs = %+v, want %+v", view.Preferences.ReadingPreferences, stored.ReadingPreferences)
		}
	})

	t.Run("missing user returns ErrNotFound", func(t *testing.T) {
		if _, err := env.svc.GetProfile(ctx, 9_999_999); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("GetProfile(missing user) error = %v, want db.ErrNotFound", err)
		}
	})
}

func TestProfileServiceUpdateProfile(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("display name only preserves default preferences", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Original Name", "update.one@example.test")

		view, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{DisplayName: ptr("New Name")})
		if err != nil {
			t.Fatalf("UpdateProfile returned error: %v", err)
		}
		if view.User.DisplayName != "New Name" {
			t.Fatalf("UpdateProfile DisplayName = %q, want %q", view.User.DisplayName, "New Name")
		}
		// A display-name-only update on a user with no preferences row still
		// returns defaults consistently and writes no preferences row.
		if view.Preferences.ReadingPreferences != models.DefaultReadingPreferences() {
			t.Fatalf("UpdateProfile reading prefs = %+v, want defaults", view.Preferences.ReadingPreferences)
		}
		if _, err := env.preferenceRepo.Get(ctx, userID); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("preferences row was written by a display-name-only update: %v", err)
		}
		// The display name is persisted.
		stored, err := env.userRepo.GetByID(ctx, userID)
		if err != nil {
			t.Fatalf("GetByID returned error: %v", err)
		}
		if stored.DisplayName != "New Name" {
			t.Fatalf("persisted DisplayName = %q, want %q", stored.DisplayName, "New Name")
		}
	})

	t.Run("empty display name is a validation error", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Keep Me", "update.two@example.test")

		_, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{DisplayName: ptr("   ")})
		assertValidationField(t, err, "displayName")
		// The original display name is untouched.
		stored, _ := env.userRepo.GetByID(ctx, userID)
		if stored.DisplayName != "Keep Me" {
			t.Fatalf("display name mutated despite validation error: %q", stored.DisplayName)
		}
	})

	t.Run("notification preferences replace wholesale", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Notif User", "update.notif@example.test")

		want := &models.NotificationPreferences{EmailEnabled: false, PushEnabled: false, RecommendationsEnabled: true}
		view, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{NotificationPreferences: want})
		if err != nil {
			t.Fatalf("UpdateProfile returned error: %v", err)
		}
		if view.Preferences.NotificationPreferences != *want {
			t.Fatalf("notification prefs = %+v, want %+v", view.Preferences.NotificationPreferences, *want)
		}
		// Reading preferences untouched → defaults.
		if view.Preferences.ReadingPreferences != models.DefaultReadingPreferences() {
			t.Fatalf("reading prefs = %+v, want defaults", view.Preferences.ReadingPreferences)
		}
		// Persisted.
		stored, err := env.preferenceRepo.Get(ctx, userID)
		if err != nil {
			t.Fatalf("Get(prefs) returned error: %v", err)
		}
		if stored.NotificationPreferences != *want {
			t.Fatalf("persisted notification prefs = %+v, want %+v", stored.NotificationPreferences, *want)
		}
	})

	t.Run("valid reading preferences replace wholesale", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Reading User", "update.reading@example.test")

		want := &models.ReadingPreferences{Theme: models.PreferenceThemeLight, DefaultBookView: models.PreferenceBookViewList}
		view, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{ReadingPreferences: want})
		if err != nil {
			t.Fatalf("UpdateProfile returned error: %v", err)
		}
		if view.Preferences.ReadingPreferences != *want {
			t.Fatalf("reading prefs = %+v, want %+v", view.Preferences.ReadingPreferences, *want)
		}
	})

	t.Run("invalid theme is a validation error", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Bad Theme", "update.theme@example.test")

		_, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{
			ReadingPreferences: &models.ReadingPreferences{Theme: "neon", DefaultBookView: models.PreferenceBookViewGrid},
		})
		assertValidationField(t, err, "readingPreferences.theme")
	})

	t.Run("invalid default book view is a validation error", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Bad View", "update.view@example.test")

		_, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{
			ReadingPreferences: &models.ReadingPreferences{Theme: models.PreferenceThemeSystem, DefaultBookView: "carousel"},
		})
		assertValidationField(t, err, "readingPreferences.defaultBookView")
	})

	t.Run("partial update preserves untouched sections", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Partial User", "update.partial@example.test")

		// Seed both namespaces to non-defaults.
		seed := &models.UserPreferences{
			NotificationPreferences: models.NotificationPreferences{EmailEnabled: false, PushEnabled: false, RecommendationsEnabled: false},
			ReadingPreferences:      models.ReadingPreferences{Theme: models.PreferenceThemeDark, DefaultBookView: models.PreferenceBookViewList},
		}
		if err := env.preferenceRepo.Upsert(ctx, userID, seed); err != nil {
			t.Fatalf("Upsert(seed): %v", err)
		}

		// Update only reading preferences; notification prefs must persist.
		newReading := &models.ReadingPreferences{Theme: models.PreferenceThemeLight, DefaultBookView: models.PreferenceBookViewGrid}
		view, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{ReadingPreferences: newReading})
		if err != nil {
			t.Fatalf("UpdateProfile returned error: %v", err)
		}
		if view.Preferences.ReadingPreferences != *newReading {
			t.Fatalf("reading prefs = %+v, want %+v", view.Preferences.ReadingPreferences, *newReading)
		}
		if view.Preferences.NotificationPreferences != seed.NotificationPreferences {
			t.Fatalf("notification prefs not preserved: got %+v, want %+v", view.Preferences.NotificationPreferences, seed.NotificationPreferences)
		}
	})

	t.Run("update preserves the persisted created_at", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "CreatedAt User", "update.createdat@example.test")

		// Seed a preferences row, then force its created_at into a known past so
		// the assertion is exact regardless of wall-clock skew.
		if err := env.preferenceRepo.Upsert(ctx, userID, &models.UserPreferences{
			NotificationPreferences: models.DefaultNotificationPreferences(),
			ReadingPreferences:      models.DefaultReadingPreferences(),
		}); err != nil {
			t.Fatalf("Upsert(seed prefs): %v", err)
		}
		const oldCreatedAtMillis = int64(1_500_000_000_000)
		env.forcePreferenceTimestamps(t, userID, oldCreatedAtMillis, oldCreatedAtMillis)

		// Update a preference. The PUT response must report the persisted (old)
		// created_at, not now — preferenceRepo.Upsert clobbers the in-memory
		// created_at on the UPDATE branch, so UpdateProfile must re-read.
		view, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{
			ReadingPreferences: &models.ReadingPreferences{Theme: models.PreferenceThemeDark, DefaultBookView: models.PreferenceBookViewList},
		})
		if err != nil {
			t.Fatalf("UpdateProfile returned error: %v", err)
		}
		if got := view.Preferences.CreatedAt.Time.UnixMilli(); got != oldCreatedAtMillis {
			t.Fatalf("UpdateProfile Preferences.CreatedAt = %d, want preserved %d (not now)", got, oldCreatedAtMillis)
		}
		if !view.Preferences.UpdatedAt.Time.After(view.Preferences.CreatedAt.Time) {
			t.Fatalf("UpdateProfile Preferences.UpdatedAt = %v, want newer than CreatedAt %v", view.Preferences.UpdatedAt.Time, view.Preferences.CreatedAt.Time)
		}
	})

	t.Run("display name and preferences update atomically", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Atomic Original", "update.atomic@example.test")
		env.failNextPreferenceInsert(t)

		_, err := env.svc.UpdateProfile(ctx, userID, UpdateProfileInput{
			DisplayName: ptr("Atomic Mutated"),
			ReadingPreferences: &models.ReadingPreferences{
				Theme:           models.PreferenceThemeDark,
				DefaultBookView: models.PreferenceBookViewList,
			},
		})
		if err == nil {
			t.Fatal("UpdateProfile returned nil error, want forced preference write failure")
		}

		stored, err := env.userRepo.GetByID(ctx, userID)
		if err != nil {
			t.Fatalf("GetByID returned error: %v", err)
		}
		if stored.DisplayName != "Atomic Original" {
			t.Fatalf("display name committed despite preference failure: got %q, want original", stored.DisplayName)
		}
		if _, err := env.preferenceRepo.Get(ctx, userID); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("preference row state after failed atomic update = %v, want ErrNotFound", err)
		}
	})

	t.Run("missing user returns ErrNotFound", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		if _, err := env.svc.UpdateProfile(ctx, 9_999_999, UpdateProfileInput{DisplayName: ptr("X")}); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("UpdateProfile(missing user) error = %v, want db.ErrNotFound", err)
		}
	})
}

func TestProfileServiceExportData(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("empty content yields empty non-nil slices", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Empty Export", "export.empty@example.test")
		fixedNow := models.FromUnixMilli(1_800_000_000_000)
		env.svc.now = func() models.UnixTime { return fixedNow }

		export, err := env.svc.ExportData(ctx, userID)
		if err != nil {
			t.Fatalf("ExportData returned error: %v", err)
		}
		if export.ExportedAt.Time.UnixMilli() != fixedNow.Time.UnixMilli() {
			t.Fatalf("ExportData ExportedAt = %d, want injected %d", export.ExportedAt.Time.UnixMilli(), fixedNow.Time.UnixMilli())
		}
		if export.Ratings == nil || export.Reviews == nil || export.ReadingStatus == nil {
			t.Fatalf("ExportData empty slices are nil: %+v", export)
		}
		if len(export.Ratings) != 0 || len(export.Reviews) != 0 || len(export.ReadingStatus) != 0 {
			t.Fatalf("ExportData empty content lengths nonzero: %+v", export)
		}
		if export.Profile.User.ID != userID {
			t.Fatalf("ExportData Profile.User.ID = %d, want %d", export.Profile.User.ID, userID)
		}
	})

	t.Run("gathers ratings reviews and reading status", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Full Export", "export.full@example.test")
		bookID := env.createBook(t, "Export Book")

		if _, err := env.ratingRepo.Create(ctx, userID, &models.UserRating{BookID: bookID, Rating: 4}); err != nil {
			t.Fatalf("seed rating: %v", err)
		}
		if _, err := env.reviewRepo.Create(ctx, userID, &models.UserReview{BookID: bookID, ReviewText: "good"}); err != nil {
			t.Fatalf("seed review: %v", err)
		}
		if err := env.readingStatusRepo.Upsert(ctx, userID, &models.ReadingStatus{BookID: bookID, Status: "reading"}); err != nil {
			t.Fatalf("seed reading status: %v", err)
		}

		export, err := env.svc.ExportData(ctx, userID)
		if err != nil {
			t.Fatalf("ExportData returned error: %v", err)
		}
		if len(export.Ratings) != 1 {
			t.Fatalf("ExportData Ratings len = %d, want 1", len(export.Ratings))
		}
		if len(export.Reviews) != 1 {
			t.Fatalf("ExportData Reviews len = %d, want 1", len(export.Reviews))
		}
		if len(export.ReadingStatus) != 1 {
			t.Fatalf("ExportData ReadingStatus len = %d, want 1", len(export.ReadingStatus))
		}
	})

	t.Run("missing user returns ErrNotFound", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		if _, err := env.svc.ExportData(ctx, 9_999_999); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("ExportData(missing user) error = %v, want db.ErrNotFound", err)
		}
	})
}

func TestProfileServiceDeactivateAccount(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("non-admin user deactivates and sessions are revoked", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Deactivate Me", "deactivate.one@example.test")
		sessionID := env.createSession(t, userID, "deactivate-one")

		if err := env.svc.DeactivateAccount(ctx, userID); err != nil {
			t.Fatalf("DeactivateAccount returned error: %v", err)
		}
		stored, err := env.userRepo.GetByID(ctx, userID)
		if err != nil {
			t.Fatalf("GetByID returned error: %v", err)
		}
		if stored.Status != models.UserStatusDisabled {
			t.Fatalf("user status = %q, want %q", stored.Status, models.UserStatusDisabled)
		}
		session, err := env.sessionRepo.GetByID(ctx, sessionID)
		if err != nil {
			t.Fatalf("GetByID(session) returned error: %v", err)
		}
		if session.RevokedAt == nil {
			t.Fatalf("DeactivateAccount did not revoke the user's session")
		}
	})

	t.Run("idempotent on already-disabled account", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Already Disabled", "deactivate.idem@example.test")
		// First deactivation.
		if err := env.svc.DeactivateAccount(ctx, userID); err != nil {
			t.Fatalf("DeactivateAccount(first) returned error: %v", err)
		}
		// Second deactivation is a no-op (returns nil).
		if err := env.svc.DeactivateAccount(ctx, userID); err != nil {
			t.Fatalf("DeactivateAccount(second) returned error: %v, want nil (idempotent)", err)
		}
	})

	t.Run("already-disabled account revokes stranded active sessions", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		userID := env.createUser(t, "Partially Disabled", "deactivate.partial@example.test")
		sessionID := env.createSession(t, userID, "deactivate-partial")
		env.forceUserStatus(t, userID, models.UserStatusDisabled)

		if err := env.svc.DeactivateAccount(ctx, userID); err != nil {
			t.Fatalf("DeactivateAccount(already disabled with active session) returned error: %v", err)
		}
		stored, err := env.userRepo.GetByID(ctx, userID)
		if err != nil {
			t.Fatalf("GetByID returned error: %v", err)
		}
		if stored.Status != models.UserStatusDisabled {
			t.Fatalf("user status = %q, want disabled", stored.Status)
		}
		session, err := env.sessionRepo.GetByID(ctx, sessionID)
		if err != nil {
			t.Fatalf("GetByID(session) returned error: %v", err)
		}
		if session.RevokedAt == nil {
			t.Fatalf("DeactivateAccount did not revoke stranded session on already-disabled user")
		}
	})

	t.Run("sole active admin cannot deactivate", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		adminID := env.createUser(t, "Sole Admin", "deactivate.sole-admin@example.test")
		env.grantAdmin(t, adminID)

		err := env.svc.DeactivateAccount(ctx, adminID)
		if !errors.Is(err, ErrLastInstanceAdmin) {
			t.Fatalf("DeactivateAccount(sole admin) error = %v, want ErrLastInstanceAdmin", err)
		}
		// The admin's account stays active.
		stored, _ := env.userRepo.GetByID(ctx, adminID)
		if stored.Status != models.UserStatusActive {
			t.Fatalf("sole admin status = %q, want active (deactivation must have been refused)", stored.Status)
		}
	})

	t.Run("admin can deactivate when another active admin exists", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		adminA := env.createUser(t, "Admin A", "deactivate.admin-a@example.test")
		adminB := env.createUser(t, "Admin B", "deactivate.admin-b@example.test")
		env.grantAdmin(t, adminA)
		env.grantAdmin(t, adminB)
		sessionID := env.createSession(t, adminA, "deactivate-admin-a")

		if err := env.svc.DeactivateAccount(ctx, adminA); err != nil {
			t.Fatalf("DeactivateAccount(adminA, two active admins) returned error: %v", err)
		}
		stored, _ := env.userRepo.GetByID(ctx, adminA)
		if stored.Status != models.UserStatusDisabled {
			t.Fatalf("adminA status = %q, want disabled", stored.Status)
		}
		// adminB stays active so the instance still has an administrator.
		storedB, _ := env.userRepo.GetByID(ctx, adminB)
		if storedB.Status != models.UserStatusActive {
			t.Fatalf("adminB status = %q, want active (must remain administrator)", storedB.Status)
		}
		// adminA's sessions are revoked by the deactivation.
		session, err := env.sessionRepo.GetByID(ctx, sessionID)
		if err != nil {
			t.Fatalf("GetByID(session) returned error: %v", err)
		}
		if session.RevokedAt == nil {
			t.Fatalf("DeactivateAccount(adminA) did not revoke adminA's session")
		}
	})

	t.Run("missing user returns ErrNotFound", func(t *testing.T) {
		env := newProfileServiceTestEnv(t)
		if err := env.svc.DeactivateAccount(ctx, 9_999_999); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("DeactivateAccount(missing user) error = %v, want db.ErrNotFound", err)
		}
	})
}

func (e *profileServiceTestEnv) createBook(t *testing.T, title string) int64 {
	t.Helper()
	query := e.database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, 'manual', ?, ?, ?)
		RETURNING id`)
	var id int64
	now := models.Now()
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	if err := e.database.Writer().QueryRowContext(context.Background(), query, title, models.MediaTypeUnknown, now, now).Scan(&id); err != nil {
		t.Fatalf("createBook(%q): %v", title, err)
	}
	return id
}

func (e *profileServiceTestEnv) forceUserStatus(t *testing.T, userID int64, status string) {
	t.Helper()
	query := e.database.Dialect().RewritePlaceholders(
		`UPDATE users SET status = ?, updated_at = ? WHERE id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; status and user id are still bound as parameters
	result, err := e.database.Writer().ExecContext(context.Background(), query, status, models.Now(), userID)
	if err != nil {
		t.Fatalf("forceUserStatus(user=%d): %v", userID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceUserStatus RowsAffected(user=%d): %v", userID, err)
	}
	if affected != 1 {
		t.Fatalf("forceUserStatus(user=%d) affected = %d, want 1", userID, affected)
	}
}

func (e *profileServiceTestEnv) createSession(t *testing.T, userID int64, label string) int64 {
	t.Helper()
	tokenHash, err := models.HashSessionToken("profile.svc." + label)
	if err != nil {
		t.Fatalf("HashSessionToken(%q): %v", label, err)
	}
	session := &models.Session{
		TokenHash: tokenHash,
		UserID:    userID,
		ExpiresAt: models.FromUnixMilli(1_900_000_000_000),
	}
	if _, err := e.sessionRepo.Create(context.Background(), session); err != nil {
		t.Fatalf("createSession(%q): %v", label, err)
	}
	return session.ID
}

func (e *profileServiceTestEnv) failNextPreferenceInsert(t *testing.T) {
	t.Helper()
	for _, stmt := range []string{
		`CREATE TEMP TRIGGER fail_next_user_preferences_insert
		 BEFORE INSERT ON user_preferences
		 BEGIN
		   SELECT RAISE(FAIL, 'forced user preference insert failure');
		 END`,
		`CREATE TEMP TRIGGER fail_next_user_preferences_update
		 BEFORE UPDATE ON user_preferences
		 BEGIN
		   SELECT RAISE(FAIL, 'forced user preference update failure');
		 END`,
	} {
		if _, err := e.database.Writer().ExecContext(context.Background(), stmt); err != nil {
			t.Fatalf("installing forced preference failure trigger: %v", err)
		}
	}
	t.Cleanup(func() {
		_, _ = e.database.Writer().ExecContext(context.Background(), `DROP TRIGGER IF EXISTS fail_next_user_preferences_insert`)
		_, _ = e.database.Writer().ExecContext(context.Background(), `DROP TRIGGER IF EXISTS fail_next_user_preferences_update`)
	})
}

func assertValidationField(t *testing.T, err error, wantField string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected *ValidationError with field %q, got nil", wantField)
	}
	var valErr *ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("error type = %T, want *ValidationError", err)
	}
	if valErr.Field != wantField {
		t.Fatalf("ValidationError.Field = %q, want %q", valErr.Field, wantField)
	}
	if valErr.Message == "" {
		t.Fatalf("ValidationError.Message is empty for field %q", wantField)
	}
}
