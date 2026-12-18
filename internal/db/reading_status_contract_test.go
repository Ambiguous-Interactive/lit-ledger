package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	readingStatusContractSlug             = "reading_status"
	readingStatusContractBookTitlePrefix  = "Contract Reading Status Book "
	readingStatusContractBookTitlePattern = readingStatusContractBookTitlePrefix + "%"
	readingStatusContractDecoyBookTitle   = "Seed Decoy Reading Status Book"

	// Per-user (Phase 5) contract user display names. Both share the
	// userContentContractUserDisplayNamePrefix so cleanReadingStatusContractTables
	// can wipe them via a `display_name LIKE` pattern after the child rows.
	readingStatusContractUserDisplayNamePrefix  = userContentContractUserDisplayNamePrefix + "Reading Status "
	readingStatusContractUserDisplayNamePattern = readingStatusContractUserDisplayNamePrefix + "%"
	readingStatusContractUserADisplayName       = readingStatusContractUserDisplayNamePrefix + "A"
	readingStatusContractUserBDisplayName       = readingStatusContractUserDisplayNamePrefix + "B"

	// Deterministic-past millis used by the timestamp injectors to pin
	// ORDER BY contract assertions. Three distinct values guarantee an
	// unambiguous strictly-ascending sort key across the contract rows
	// regardless of wall-clock resolution. The base value is a
	// "deterministic past" stamp, well before any plausible test run.
	readingStatusForcedAlphaMillis = int64(1_500_000_000_001)
	readingStatusForcedBetaMillis  = int64(1_500_000_000_002)
	readingStatusForcedGammaMillis = int64(1_500_000_000_003)

	// readingStatusExplicitStartedAtMillis is a deterministic far-past
	// millis used as a caller-provided StartedAt to exercise the "explicit
	// value wins over auto-set" branch of Upsert. Distinct from the
	// `readingStatusForced*Millis` injector values so the two contracts
	// (auto-set vs. caller-provided) cannot accidentally compare equal.
	readingStatusExplicitStartedAtMillis = int64(1_600_000_000_000)

	// readingStatusRepeatStartedAtMillis is a deterministic far-past
	// millis used by the repeated-write preservation contract below. It is
	// distinct from the `readingStatusForced*Millis` injector values and
	// from `readingStatusExplicitStartedAtMillis` so an exact-equality
	// failure can only come from this block's row.
	readingStatusRepeatStartedAtMillis = int64(1_450_000_000_000)

	// readingStatusTransitionStartedAtMillis is a deterministic past
	// millis injected into `reading_status.started_at` before the
	// "reading → read" transition Upsert. Pinning the pre-transition
	// value lets the COALESCE(reading_status.started_at,
	// excluded.started_at) preservation contract assert via exact
	// equality instead of comparing against the wall-clock auto-set value.
	// Distinct from `readingStatusForced*Millis` and
	// `readingStatusExplicitStartedAtMillis` so the three contracts
	// (ORDER BY, caller-explicit, COALESCE-preservation) cannot
	// accidentally compare equal.
	readingStatusTransitionStartedAtMillis = int64(1_500_000_000_000)
)

// TestReadingStatusRepositoryContract exercises ReadingStatusRepository
// against both SQLite (locally) and the CI-provisioned Postgres service via
// the shared repository contract harness. The slice pins the documented
// behaviors of the dual-DB conversion that routed every CRUD placeholder
// through the dialect placeholder rewriter, the status auto-set rules for
// reading/read/abandoned, the `COALESCE(reading_status.started_at,
// excluded.started_at)` preservation contract (stored non-null timestamps
// win; stamps only fill gaps), and the NULL on-disk
// shape of started_at / finished_at via raw probes.
//
// ReadingStatusRepository has NO Create method — Upsert is the only write
// path — so this contract leans on Upsert sequences instead of the
// Create→Update→Upsert split used by the user_ratings / user_reviews
// slices.
func TestReadingStatusRepositoryContract(t *testing.T) {
	runRepositoryContract(t, readingStatusContractSlug, func(t *testing.T, database *DB) {
		cleanReadingStatusContractTables(t, database)
		t.Cleanup(func() {
			cleanReadingStatusContractTables(t, database)
		})
		runReadingStatusRepositoryContract(t, database)
		t.Run("export", func(t *testing.T) {
			runReadingHistoryExportContract(t, database)
		})
	})
}

// cleanReadingStatusContractTables wipes reading_status rows for
// contract-prefixed and decoy books, then the books rows, then the seeded
// contract users — in FK order (child content first, then books, then users).
// `reading_status.book_id` FK-cascades from `books` and
// `reading_status.user_id` FK-cascades from `users`, but the harness
// convention (mirrored from source_configs_contract_test.go) is to wipe the
// dependent table first so a future migration that drops the cascade does
// not silently leak.
func cleanReadingStatusContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, readingStatusContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM reading_status
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{readingStatusContractBookTitlePattern, readingStatusContractDecoyBookTitle},
		},
		{
			query: `DELETE FROM reading_status
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{readingStatusContractUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{readingStatusContractBookTitlePattern, readingStatusContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{readingStatusContractUserDisplayNamePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning reading status contract table with %q: %v", query, err)
		}
	}
}

func runReadingStatusRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewReadingStatusRepository(database)

	// Per-user (Phase 5) seed: a primary user (userA) every CRUD / auto-set /
	// COALESCE / order / clamp / CHECK / count assertion below is scoped to,
	// and a second user (userB) that owns the decoy plus same-book cross-user
	// rows used by the isolation block at the end.
	userA := createUserContentContractUser(t, database, readingStatusContractUserADisplayName)
	userB := createUserContentContractUser(t, database, readingStatusContractUserBDisplayName)

	// --- userID guard: a non-positive principal must fail fast before the DB. ---
	if _, err := repo.GetByBookID(ctx, 0, 1); err == nil {
		t.Fatalf("GetByBookID(userID=0) returned nil error, want positive-userID guard failure")
	}
	if err := repo.Upsert(ctx, 0, &models.ReadingStatus{BookID: 1, Status: "reading"}); err == nil {
		t.Fatalf("Upsert(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.CountByStatus(ctx, 0); err == nil {
		t.Fatalf("CountByStatus(userID=0) returned nil error, want positive-userID guard failure")
	}

	// --- Missing-row paths up front, scoped to userA. ---
	if got, err := repo.GetByBookID(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(missing) error = %v, want ErrNotFound (got status=%+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}

	// --- Non-contract decoy belongs to userB so the per-user List / count
	// isolation is exercised. The decoy uses status="want_to_read".
	decoyBookID := createUserContentContractBook(t, database, readingStatusContractDecoyBookTitle)
	decoyStatus := &models.ReadingStatus{BookID: decoyBookID, Status: "want_to_read"}
	if err := repo.Upsert(ctx, userB, decoyStatus); err != nil {
		t.Fatalf("Upsert(userB decoy) returned error: %v", err)
	}

	// userA's baselines must all be empty (fresh per-user scope); capture them
	// anyway so the contract delta logic stays robust if the harness changes.
	baselineCounts, err := repo.CountByStatus(ctx, userA)
	if err != nil {
		t.Fatalf("CountByStatus(userA baseline) returned error: %v", err)
	}
	if len(baselineCounts) != 0 {
		t.Fatalf("CountByStatus(userA baseline) = %+v, want empty (fresh per-user scope must not see userB's decoy)", baselineCounts)
	}
	_, baselineTotal, err := repo.List(ctx, userA, 1, 0)
	if err != nil {
		t.Fatalf("List(userA baseline) returned error: %v", err)
	}
	if baselineTotal != 0 {
		t.Fatalf("List(userA baseline) total = %d, want 0", baselineTotal)
	}
	_, baselineReadingTotal, err := repo.ListByStatus(ctx, userA, "reading", 1, 0)
	if err != nil {
		t.Fatalf("ListByStatus(userA, reading, baseline) returned error: %v", err)
	}

	// --- Upsert first-call with status="want_to_read", StartedAt=nil,
	// FinishedAt=nil. Round-trip via GetByBookID and assert StartedAt /
	// FinishedAt are nil pointers (not zero models.UnixTime). The raw
	// probes assert the on-disk columns are actually SQL NULL — a
	// regression that wrote 0 sentinel would round-trip as nil through
	// sql.NullInt64.
	bookWantID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Want")
	want := &models.ReadingStatus{BookID: bookWantID, Status: "want_to_read"}
	if err := repo.Upsert(ctx, userA, want); err != nil {
		t.Fatalf("Upsert(want_to_read) returned error: %v", err)
	}
	gotWant, err := repo.GetByBookID(ctx, userA, bookWantID)
	if err != nil {
		t.Fatalf("GetByBookID(want_to_read) returned error: %v", err)
	}
	if gotWant.StartedAt != nil {
		t.Fatalf("Upsert(want_to_read) round-trip StartedAt = %v, want nil", gotWant.StartedAt)
	}
	if gotWant.FinishedAt != nil {
		t.Fatalf("Upsert(want_to_read) round-trip FinishedAt = %v, want nil", gotWant.FinishedAt)
	}
	assertReadingStatusStartedAtIsNULL(t, database, userA, bookWantID)
	assertReadingStatusFinishedAtIsNULL(t, database, userA, bookWantID)

	// --- Upsert with status="reading", StartedAt=nil. The implementation
	// auto-sets `StartedAt = models.Now()`. Verify via re-fetch and a
	// wall-clock proximity check.
	bookReadingID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Reading")
	beforeReading := time.Now().UTC()
	reading := &models.ReadingStatus{BookID: bookReadingID, Status: "reading"}
	if err := repo.Upsert(ctx, userA, reading); err != nil {
		t.Fatalf("Upsert(reading) returned error: %v", err)
	}
	afterReading := time.Now().UTC()
	gotReading, err := repo.GetByBookID(ctx, userA, bookReadingID)
	if err != nil {
		t.Fatalf("GetByBookID(reading) returned error: %v", err)
	}
	if gotReading.StartedAt == nil {
		t.Fatalf("Upsert(reading) StartedAt = nil, want non-nil (auto-set)")
	}
	if delta := gotReading.StartedAt.Time.Sub(beforeReading); delta < -time.Second {
		t.Fatalf("Upsert(reading) StartedAt %v is more than 1s before wall clock %v", gotReading.StartedAt.Time, beforeReading)
	}
	if delta := afterReading.Sub(gotReading.StartedAt.Time); delta < -time.Second {
		t.Fatalf("Upsert(reading) StartedAt %v is more than 1s after wall clock %v", gotReading.StartedAt.Time, afterReading)
	}
	if gotReading.FinishedAt != nil {
		t.Fatalf("Upsert(reading) FinishedAt = %v, want nil", gotReading.FinishedAt)
	}
	assertReadingStatusFinishedAtIsNULL(t, database, userA, bookReadingID)

	// --- Upsert with status="read", FinishedAt=nil. The implementation
	// auto-sets `FinishedAt = models.Now()` (and also `StartedAt`
	// because Upsert auto-sets StartedAt when status is "reading"; for
	// "read" only FinishedAt is auto-set per the implementation).
	bookReadID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Read")
	beforeRead := time.Now().UTC()
	read := &models.ReadingStatus{BookID: bookReadID, Status: "read"}
	if err := repo.Upsert(ctx, userA, read); err != nil {
		t.Fatalf("Upsert(read) returned error: %v", err)
	}
	afterRead := time.Now().UTC()
	gotRead, err := repo.GetByBookID(ctx, userA, bookReadID)
	if err != nil {
		t.Fatalf("GetByBookID(read) returned error: %v", err)
	}
	if gotRead.FinishedAt == nil {
		t.Fatalf("Upsert(read) FinishedAt = nil, want non-nil (auto-set)")
	}
	if delta := gotRead.FinishedAt.Time.Sub(beforeRead); delta < -time.Second {
		t.Fatalf("Upsert(read) FinishedAt %v is more than 1s before wall clock %v", gotRead.FinishedAt.Time, beforeRead)
	}
	if delta := afterRead.Sub(gotRead.FinishedAt.Time); delta < -time.Second {
		t.Fatalf("Upsert(read) FinishedAt %v is more than 1s after wall clock %v", gotRead.FinishedAt.Time, afterRead)
	}
	if gotRead.StartedAt != nil {
		t.Fatalf("Upsert(read) StartedAt = %v, want nil (only FinishedAt is auto-set for status=read)", gotRead.StartedAt)
	}
	assertReadingStatusStartedAtIsNULL(t, database, userA, bookReadID)

	// --- Upsert with status="abandoned", FinishedAt=nil. Same auto-set
	// for FinishedAt; StartedAt stays nil because abandoned does not
	// auto-set StartedAt.
	bookAbandonedID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Abandoned")
	beforeAbandoned := time.Now().UTC()
	abandoned := &models.ReadingStatus{BookID: bookAbandonedID, Status: "abandoned"}
	if err := repo.Upsert(ctx, userA, abandoned); err != nil {
		t.Fatalf("Upsert(abandoned) returned error: %v", err)
	}
	afterAbandoned := time.Now().UTC()
	gotAbandoned, err := repo.GetByBookID(ctx, userA, bookAbandonedID)
	if err != nil {
		t.Fatalf("GetByBookID(abandoned) returned error: %v", err)
	}
	if gotAbandoned.FinishedAt == nil {
		t.Fatalf("Upsert(abandoned) FinishedAt = nil, want non-nil (auto-set)")
	}
	if delta := gotAbandoned.FinishedAt.Time.Sub(beforeAbandoned); delta < -time.Second {
		t.Fatalf("Upsert(abandoned) FinishedAt %v is more than 1s before wall clock %v", gotAbandoned.FinishedAt.Time, beforeAbandoned)
	}
	if delta := afterAbandoned.Sub(gotAbandoned.FinishedAt.Time); delta < -time.Second {
		t.Fatalf("Upsert(abandoned) FinishedAt %v is more than 1s after wall clock %v", gotAbandoned.FinishedAt.Time, afterAbandoned)
	}

	// --- Upsert second call that switches status="reading" → "read"
	// without providing StartedAt. The COALESCE(reading_status.started_at,
	// excluded.started_at) clause preserves the existing
	// started_at (excluded is NULL here, so this pins the NULL-excluded
	// half of the contract). Use the deterministic-past injector to make the
	// equality check exact.
	forceReadingStatusStartedAt(t, database, userA, bookReadingID, readingStatusTransitionStartedAtMillis)
	transition := &models.ReadingStatus{BookID: bookReadingID, Status: "read"}
	if err := repo.Upsert(ctx, userA, transition); err != nil {
		t.Fatalf("Upsert(transition reading→read) returned error: %v", err)
	}
	gotTransitioned, err := repo.GetByBookID(ctx, userA, bookReadingID)
	if err != nil {
		t.Fatalf("GetByBookID(transition) returned error: %v", err)
	}
	if gotTransitioned.Status != "read" {
		t.Fatalf("Upsert(transition) status = %q, want %q", gotTransitioned.Status, "read")
	}
	if gotTransitioned.StartedAt == nil {
		t.Fatalf("Upsert(transition) StartedAt = nil, want preserved %d (COALESCE preservation)", readingStatusTransitionStartedAtMillis)
	}
	if gotTransitioned.StartedAt.Time.UnixMilli() != readingStatusTransitionStartedAtMillis {
		t.Fatalf("Upsert(transition) StartedAt = %d, want %d (COALESCE(reading_status.started_at, excluded.started_at) must preserve existing)",
			gotTransitioned.StartedAt.Time.UnixMilli(), readingStatusTransitionStartedAtMillis)
	}
	if gotTransitioned.FinishedAt == nil {
		t.Fatalf("Upsert(transition) FinishedAt = nil, want auto-set (status=read auto-sets FinishedAt)")
	}

	// --- Transition matrix: want_to_read → reading. The seeded bookWantID
	// row currently has status="want_to_read" with NULL started_at /
	// finished_at (verified earlier via the IS NULL probes). Upserting
	// with status="reading" and nil StartedAt must auto-set StartedAt to
	// approximately wall-clock-now per the implementation's
	// `if status.Status == "reading" && status.StartedAt == nil` branch.
	beforeWantToReading := time.Now().UTC()
	wantToReading := &models.ReadingStatus{BookID: bookWantID, Status: "reading"}
	if err := repo.Upsert(ctx, userA, wantToReading); err != nil {
		t.Fatalf("Upsert(want_to_read→reading) returned error: %v", err)
	}
	afterWantToReading := time.Now().UTC()
	gotWantToReading, err := repo.GetByBookID(ctx, userA, bookWantID)
	if err != nil {
		t.Fatalf("GetByBookID(want_to_read→reading) returned error: %v", err)
	}
	if gotWantToReading.Status != "reading" {
		t.Fatalf("Upsert(want_to_read→reading) status = %q, want %q", gotWantToReading.Status, "reading")
	}
	if gotWantToReading.StartedAt == nil {
		t.Fatalf("Upsert(want_to_read→reading) StartedAt = nil, want auto-set non-nil")
	}
	if delta := gotWantToReading.StartedAt.Time.Sub(beforeWantToReading); delta < -time.Second {
		t.Fatalf("Upsert(want_to_read→reading) StartedAt %v is more than 1s before wall clock %v", gotWantToReading.StartedAt.Time, beforeWantToReading)
	}
	if delta := afterWantToReading.Sub(gotWantToReading.StartedAt.Time); delta < -time.Second {
		t.Fatalf("Upsert(want_to_read→reading) StartedAt %v is more than 1s after wall clock %v", gotWantToReading.StartedAt.Time, afterWantToReading)
	}

	// --- Transition matrix: reading → abandoned. Seed a fresh book with
	// status="reading" via Upsert (auto-set StartedAt), capture the
	// auto-set StartedAt from the round-trip, then Upsert again with
	// status="abandoned" and explicit FinishedAt=nil. The implementation
	// must (a) auto-set FinishedAt to ~now (per the `if status == "read"
	// || status == "abandoned"` branch) and (b) preserve StartedAt
	// exactly via COALESCE(reading_status.started_at, excluded.started_at)
	// because the second Upsert passes a nil StartedAt that round-trips
	// as SQL NULL through unixTimeToNullInt64.
	bookReading2ID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Reading2")
	reading2 := &models.ReadingStatus{BookID: bookReading2ID, Status: "reading"}
	if err := repo.Upsert(ctx, userA, reading2); err != nil {
		t.Fatalf("Upsert(reading2) returned error: %v", err)
	}
	gotReading2, err := repo.GetByBookID(ctx, userA, bookReading2ID)
	if err != nil {
		t.Fatalf("GetByBookID(reading2) returned error: %v", err)
	}
	if gotReading2.StartedAt == nil {
		t.Fatalf("Upsert(reading2) StartedAt = nil, want auto-set")
	}
	capturedStartedAtMillis := gotReading2.StartedAt.Time.UnixMilli()
	beforeAbandonTransition := time.Now().UTC()
	reading2Abandoned := &models.ReadingStatus{BookID: bookReading2ID, Status: "abandoned"}
	if err := repo.Upsert(ctx, userA, reading2Abandoned); err != nil {
		t.Fatalf("Upsert(reading2→abandoned) returned error: %v", err)
	}
	afterAbandonTransition := time.Now().UTC()
	gotReading2Abandoned, err := repo.GetByBookID(ctx, userA, bookReading2ID)
	if err != nil {
		t.Fatalf("GetByBookID(reading2→abandoned) returned error: %v", err)
	}
	if gotReading2Abandoned.Status != "abandoned" {
		t.Fatalf("Upsert(reading2→abandoned) status = %q, want %q", gotReading2Abandoned.Status, "abandoned")
	}
	if gotReading2Abandoned.FinishedAt == nil {
		t.Fatalf("Upsert(reading2→abandoned) FinishedAt = nil, want auto-set non-nil")
	}
	if delta := gotReading2Abandoned.FinishedAt.Time.Sub(beforeAbandonTransition); delta < -time.Second {
		t.Fatalf("Upsert(reading2→abandoned) FinishedAt %v is more than 1s before wall clock %v", gotReading2Abandoned.FinishedAt.Time, beforeAbandonTransition)
	}
	if delta := afterAbandonTransition.Sub(gotReading2Abandoned.FinishedAt.Time); delta < -time.Second {
		t.Fatalf("Upsert(reading2→abandoned) FinishedAt %v is more than 1s after wall clock %v", gotReading2Abandoned.FinishedAt.Time, afterAbandonTransition)
	}
	if gotReading2Abandoned.StartedAt == nil {
		t.Fatalf("Upsert(reading2→abandoned) StartedAt = nil, want preserved (COALESCE preservation)")
	}
	if gotReading2Abandoned.StartedAt.Time.UnixMilli() != capturedStartedAtMillis {
		t.Fatalf("Upsert(reading2→abandoned) StartedAt = %d, want preserved %d (COALESCE(reading_status.started_at, excluded.started_at) must preserve existing)",
			gotReading2Abandoned.StartedAt.Time.UnixMilli(), capturedStartedAtMillis)
	}

	// --- Upsert with explicit non-nil StartedAt provided. The
	// implementation auto-sets only `if status.StartedAt == nil`, so a
	// caller-provided value wins. Re-use bookAbandonedID (currently has
	// FinishedAt populated, StartedAt nil) and supply an explicit
	// StartedAt.
	explicitStarted := models.FromUnixMilli(readingStatusExplicitStartedAtMillis)
	explicit := &models.ReadingStatus{
		BookID:    bookAbandonedID,
		Status:    "reading",
		StartedAt: &explicitStarted,
	}
	if err := repo.Upsert(ctx, userA, explicit); err != nil {
		t.Fatalf("Upsert(explicit StartedAt) returned error: %v", err)
	}
	gotExplicit, err := repo.GetByBookID(ctx, userA, bookAbandonedID)
	if err != nil {
		t.Fatalf("GetByBookID(explicit) returned error: %v", err)
	}
	if gotExplicit.StartedAt == nil {
		t.Fatalf("Upsert(explicit) StartedAt = nil, want explicit value")
	}
	if gotExplicit.StartedAt.Time.UnixMilli() != readingStatusExplicitStartedAtMillis {
		t.Fatalf("Upsert(explicit) StartedAt = %d, want %d (caller-provided value wins over auto-set)",
			gotExplicit.StartedAt.Time.UnixMilli(), readingStatusExplicitStartedAtMillis)
	}

	// --- Repeated-write preservation: re-stamping an existing timestamp
	// must not erase the recorded one. The service layer Upserts a fresh
	// model per write, so a repeat of status="reading" arrives with a
	// newly auto-set excluded.started_at, and a read → abandoned switch
	// arrives with a newly auto-set excluded.finished_at. The conflict
	// clause must keep the stored non-null value in both cases (existing
	// value wins; the stamp only fills a missing one), or a family
	// member's "started reading" date drifts every time they re-enter
	// reading.
	//
	// 1. Seed with an explicit far-past StartedAt (deterministic).
	bookRepeatID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Repeat")
	repeatStarted := models.FromUnixMilli(readingStatusRepeatStartedAtMillis)
	repeatSeed := &models.ReadingStatus{
		BookID:    bookRepeatID,
		Status:    "reading",
		StartedAt: &repeatStarted,
	}
	if err := repo.Upsert(ctx, userA, repeatSeed); err != nil {
		t.Fatalf("Upsert(repeat seed) returned error: %v", err)
	}
	// 2. Repeat "reading" with a nil StartedAt: the fresh model auto-stamps
	//    excluded.started_at to ~now, which must NOT replace the stored
	//    far-past value.
	if err := repo.Upsert(ctx, userA, &models.ReadingStatus{BookID: bookRepeatID, Status: "reading"}); err != nil {
		t.Fatalf("Upsert(repeat reading) returned error: %v", err)
	}
	gotRepeat, err := repo.GetByBookID(ctx, userA, bookRepeatID)
	if err != nil {
		t.Fatalf("GetByBookID(repeat reading) returned error: %v", err)
	}
	if gotRepeat.StartedAt == nil {
		t.Fatalf("Upsert(repeat reading) StartedAt = nil, want preserved %d", readingStatusRepeatStartedAtMillis)
	}
	if gotRepeat.StartedAt.Time.UnixMilli() != readingStatusRepeatStartedAtMillis {
		t.Fatalf("Upsert(repeat reading) StartedAt = %d, want preserved %d (re-stamping must not erase started_at)",
			gotRepeat.StartedAt.Time.UnixMilli(), readingStatusRepeatStartedAtMillis)
	}
	// 3. read with a nil FinishedAt: first finish, so FinishedAt stamps
	//    ~now; capture it for step 4.
	beforeRepeatRead := time.Now().UTC()
	if err := repo.Upsert(ctx, userA, &models.ReadingStatus{BookID: bookRepeatID, Status: "read"}); err != nil {
		t.Fatalf("Upsert(repeat read) returned error: %v", err)
	}
	afterRepeatRead := time.Now().UTC()
	gotRepeatRead, err := repo.GetByBookID(ctx, userA, bookRepeatID)
	if err != nil {
		t.Fatalf("GetByBookID(repeat read) returned error: %v", err)
	}
	if gotRepeatRead.FinishedAt == nil {
		t.Fatalf("Upsert(repeat read) FinishedAt = nil, want auto-set (status=read auto-sets FinishedAt)")
	}
	if delta := gotRepeatRead.FinishedAt.Time.Sub(beforeRepeatRead); delta < -time.Second {
		t.Fatalf("Upsert(repeat read) FinishedAt %v is more than 1s before wall clock %v", gotRepeatRead.FinishedAt.Time, beforeRepeatRead)
	}
	if delta := afterRepeatRead.Sub(gotRepeatRead.FinishedAt.Time); delta < -time.Second {
		t.Fatalf("Upsert(repeat read) FinishedAt %v is more than 1s after wall clock %v", gotRepeatRead.FinishedAt.Time, afterRepeatRead)
	}
	if gotRepeatRead.StartedAt == nil || gotRepeatRead.StartedAt.Time.UnixMilli() != readingStatusRepeatStartedAtMillis {
		gotMillis := int64(-1)
		if gotRepeatRead.StartedAt != nil {
			gotMillis = gotRepeatRead.StartedAt.Time.UnixMilli()
		}
		t.Fatalf("Upsert(repeat read) StartedAt = %d, want preserved %d", gotMillis, readingStatusRepeatStartedAtMillis)
	}
	repeatFinishedMillis := gotRepeatRead.FinishedAt.Time.UnixMilli()
	// 4. abandoned with a nil FinishedAt: excluded.finished_at stamps ~now,
	//    which must NOT replace the captured read stamp.
	if err := repo.Upsert(ctx, userA, &models.ReadingStatus{BookID: bookRepeatID, Status: "abandoned"}); err != nil {
		t.Fatalf("Upsert(repeat abandoned) returned error: %v", err)
	}
	gotRepeatAbandoned, err := repo.GetByBookID(ctx, userA, bookRepeatID)
	if err != nil {
		t.Fatalf("GetByBookID(repeat abandoned) returned error: %v", err)
	}
	if gotRepeatAbandoned.FinishedAt == nil {
		t.Fatalf("Upsert(repeat abandoned) FinishedAt = nil, want preserved %d", repeatFinishedMillis)
	}
	if gotRepeatAbandoned.FinishedAt.Time.UnixMilli() != repeatFinishedMillis {
		t.Fatalf("Upsert(repeat abandoned) FinishedAt = %d, want preserved %d (re-stamping must not erase finished_at)",
			gotRepeatAbandoned.FinishedAt.Time.UnixMilli(), repeatFinishedMillis)
	}
	if gotRepeatAbandoned.StartedAt == nil || gotRepeatAbandoned.StartedAt.Time.UnixMilli() != readingStatusRepeatStartedAtMillis {
		gotMillis := int64(-1)
		if gotRepeatAbandoned.StartedAt != nil {
			gotMillis = gotRepeatAbandoned.StartedAt.Time.UnixMilli()
		}
		t.Fatalf("Upsert(repeat abandoned) StartedAt = %d, want preserved %d", gotMillis, readingStatusRepeatStartedAtMillis)
	}

	// --- ListByStatus("reading"): baseline + 2 contract rows.
	//   - bookWantID:     transitioned want_to_read → reading
	//   - bookAbandonedID: transitioned abandoned → reading (explicit Upsert)
	// The `bookReadingID` row transitioned to "read" earlier,
	// `bookReading2ID` and `bookRepeatID` transitioned to "abandoned", and
	// the decoy uses "want_to_read", so all four are excluded from this
	// filter.
	//
	// Inject deterministic-ascending updated_at on the two "reading" rows
	// so the ORDER BY updated_at DESC assertion below is unambiguous.
	forceReadingStatusUpdatedAt(t, database, userA, bookWantID, readingStatusForcedAlphaMillis)
	forceReadingStatusUpdatedAt(t, database, userA, bookAbandonedID, readingStatusForcedBetaMillis)
	readingList, readingTotal, err := repo.ListByStatus(ctx, userA, "reading", 20, 0)
	if err != nil {
		t.Fatalf("ListByStatus(reading, 20, 0) returned error: %v", err)
	}
	if readingTotal != baselineReadingTotal+2 {
		t.Fatalf("ListByStatus(reading) total = %d, want %d (baseline=%d + 2 contract rows)",
			readingTotal, baselineReadingTotal+2, baselineReadingTotal)
	}
	if len(readingList) < 1 {
		t.Fatalf("ListByStatus(reading) len = %d, want >= 1 (at least one contract row in 'reading')", len(readingList))
	}
	// Positive set-membership: at least one entry must carry
	// BookID == bookWantID (the row most recently transitioned into
	// "reading" via the want_to_read → reading branch above).
	foundWant := false
	for _, s := range readingList {
		if s.BookID == bookWantID {
			foundWant = true
			break
		}
	}
	if !foundWant {
		t.Fatalf("ListByStatus(reading) did not include bookWantID %d after want_to_read→reading transition; got %+v", bookWantID, readingList)
	}
	// Set-membership isolation: the decoy uses status="want_to_read"
	// and MUST NOT appear in the "reading" filter result.
	for _, s := range readingList {
		if s.BookID == decoyBookID {
			t.Fatalf("ListByStatus(reading) leaked decoy book_id %d (status=%q) into result", decoyBookID, decoyStatus.Status)
		}
		if s.Status != "reading" {
			t.Fatalf("ListByStatus(reading) returned non-reading row: %+v", s)
		}
	}
	// ORDER BY updated_at DESC contract: the two forced rows must appear
	// with bookAbandonedID (beta, higher millis) ahead of bookWantID
	// (alpha, lower millis) somewhere in the result. Build a filtered
	// view limited to the contract rows so the assertion ignores any
	// baseline rows that may sit between them.
	forcedReadingOrder := make([]int64, 0, 2)
	for _, s := range readingList {
		if s.BookID == bookWantID || s.BookID == bookAbandonedID {
			forcedReadingOrder = append(forcedReadingOrder, s.BookID)
		}
	}
	if len(forcedReadingOrder) != 2 {
		t.Fatalf("ListByStatus(reading) forced-row contract rows len = %d, want 2", len(forcedReadingOrder))
	}
	if forcedReadingOrder[0] != bookAbandonedID || forcedReadingOrder[1] != bookWantID {
		t.Fatalf("ListByStatus(reading) ORDER BY updated_at DESC violated; got forced bookIDs %v, want [%d, %d]",
			forcedReadingOrder, bookAbandonedID, bookWantID)
	}

	// --- ListByStatus offset+limit clamp coverage. ---
	if _, totalNegLimit, err := repo.ListByStatus(ctx, userA, "reading", -1, 0); err != nil {
		t.Fatalf("ListByStatus(reading, -1, 0) returned error: %v", err)
	} else if totalNegLimit != baselineReadingTotal+2 {
		t.Fatalf("ListByStatus(reading, -1, 0) total = %d, want %d", totalNegLimit, baselineReadingTotal+2)
	}
	if got, _, err := repo.ListByStatus(ctx, userA, "reading", 2000, 0); err != nil {
		t.Fatalf("ListByStatus(reading, 2000, 0) returned error: %v", err)
	} else if len(got) > 1000 {
		t.Fatalf("ListByStatus(reading, 2000, 0) len = %d, want <= 1000 (limit clamp)", len(got))
	}
	if _, _, err := repo.ListByStatus(ctx, userA, "reading", 20, -5); err != nil {
		t.Fatalf("ListByStatus(reading, 20, -5) returned error: %v", err)
	}

	// --- List(userA) per-user total + ORDER BY updated_at DESC. The decoy
	// belongs to userB, so it MUST NOT appear in userA's unfiltered list.
	//
	// userA owns exactly 5 distinct book_ids: bookWantID (now "reading"),
	// bookReadingID ("read"), bookReadID ("read"), bookAbandonedID
	// ("reading"), and bookReading2ID ("abandoned").
	//
	// Inject deterministic-ascending updated_at on three of the contract
	// rows so the ORDER BY updated_at DESC clause produces a known
	// suffix in the result. The other two rows retain their wall-clock
	// updated_at (which will be larger than the forced past millis and
	// therefore sort earlier in DESC order).
	forceReadingStatusUpdatedAt(t, database, userA, bookReadID, readingStatusForcedAlphaMillis)
	forceReadingStatusUpdatedAt(t, database, userA, bookReadingID, readingStatusForcedBetaMillis)
	forceReadingStatusUpdatedAt(t, database, userA, bookWantID, readingStatusForcedGammaMillis)
	allList, allTotal, err := repo.List(ctx, userA, 20, 0)
	if err != nil {
		t.Fatalf("List(userA, 20, 0) returned error: %v", err)
	}
	if allTotal != baselineTotal+6 {
		t.Fatalf("List(userA, 20, 0) total = %d, want %d (baseline=%d + 6 contract rows)",
			allTotal, baselineTotal+6, baselineTotal)
	}
	if len(allList) != 6 {
		t.Fatalf("List(userA, 20, 0) len = %d, want 6 (per-user scope)", len(allList))
	}
	// Per-user isolation: userA's unfiltered list must NOT contain userB's decoy.
	if readingStatusListContainsBookID(allList, decoyBookID) {
		t.Fatalf("List(userA, 20, 0) leaked userB decoy book_id %d into userA's results", decoyBookID)
	}
	// ORDER BY updated_at DESC: among the three forced rows, gamma
	// (bookWantID, highest millis) precedes beta (bookReadingID) which
	// precedes alpha (bookReadID, lowest millis).
	forcedAllOrder := make([]int64, 0, 3)
	for _, s := range allList {
		if s.BookID == bookReadID || s.BookID == bookReadingID || s.BookID == bookWantID {
			forcedAllOrder = append(forcedAllOrder, s.BookID)
		}
	}
	if len(forcedAllOrder) != 3 {
		t.Fatalf("List(userA, 20, 0) forced-row contract rows len = %d, want 3 (gamma, beta, alpha all present)", len(forcedAllOrder))
	}
	if forcedAllOrder[0] != bookWantID || forcedAllOrder[1] != bookReadingID || forcedAllOrder[2] != bookReadID {
		t.Fatalf("List(userA, 20, 0) ORDER BY updated_at DESC violated; got forced bookIDs %v, want [%d, %d, %d]",
			forcedAllOrder, bookWantID, bookReadingID, bookReadID)
	}

	// --- List clamp coverage scoped to userA. ---
	if _, totalNegLimit, err := repo.List(ctx, userA, -1, 0); err != nil {
		t.Fatalf("List(userA, -1, 0) returned error: %v", err)
	} else if totalNegLimit != baselineTotal+6 {
		t.Fatalf("List(userA, -1, 0) total = %d, want %d", totalNegLimit, baselineTotal+6)
	}
	if got, _, err := repo.List(ctx, userA, 2000, 0); err != nil {
		t.Fatalf("List(userA, 2000, 0) returned error: %v", err)
	} else if len(got) > 1000 {
		t.Fatalf("List(userA, 2000, 0) len = %d, want <= 1000 (limit clamp)", len(got))
	}
	if _, _, err := repo.List(ctx, userA, 20, -5); err != nil {
		t.Fatalf("List(userA, 20, -5) returned error: %v", err)
	}

	// --- CountByStatus(userA) baseline-delta. userA's current contract state:
	//   bookWantID:      status=reading (after want_to_read→reading transition)
	//   bookReadingID:   status=read (after reading→read transition)
	//   bookReadID:      status=read
	//   bookAbandonedID: status=reading (after explicit upsert above)
	//   bookReading2ID:  status=abandoned (after reading→abandoned transition)
	//   bookRepeatID:    status=abandoned (after repeated-write preservation)
	// The decoy (status=want_to_read) belongs to userB, so it must NOT appear
	// in userA's counts. Contract delta over userA's empty baseline:
	//   want_to_read: +0 (userA owns none; the only want_to_read row is userB's decoy)
	//   reading:      +2 (bookWantID, bookAbandonedID)
	//   read:         +2 (bookReadingID, bookReadID)
	//   abandoned:    +2 (bookReading2ID, bookRepeatID)
	gotCounts, err := repo.CountByStatus(ctx, userA)
	if err != nil {
		t.Fatalf("CountByStatus(userA after contract) returned error: %v", err)
	}
	wantDeltas := map[string]int{
		"want_to_read": 0,
		"reading":      2,
		"read":         2,
		"abandoned":    2,
	}
	for status, wantDelta := range wantDeltas {
		base := baselineCounts[status]
		got := gotCounts[status]
		if got != base+wantDelta {
			t.Fatalf("CountByStatus(userA)[%q] = %d, want %d (baseline=%d + contract delta %d)",
				status, got, base+wantDelta, base, wantDelta)
		}
	}

	// --- Cross-user CountByStatus isolation: userB has want_to_read rows
	// (its decoy plus a fresh same-book row in a status userA does not hold)
	// that must not leak into userA's counts, and userA's reading/read/
	// abandoned rows must not leak into userB's counts. Give userB a SECOND
	// row for one of userA's books (bookReadID, which userA has as "read") but
	// with status="want_to_read" so the same book contributes to different
	// per-user buckets — proving CountByStatus is scoped to user_id, not
	// book_id.
	bSharedRead := &models.ReadingStatus{BookID: bookReadID, Status: "want_to_read"}
	if err := repo.Upsert(ctx, userB, bSharedRead); err != nil {
		t.Fatalf("Upsert(userB shared read book as want_to_read) returned error: %v", err)
	}
	// userA's count for bookReadID's status ("read") is unchanged; userA still
	// has exactly the +2 read delta and zero want_to_read.
	gotCountsAAfter, err := repo.CountByStatus(ctx, userA)
	if err != nil {
		t.Fatalf("CountByStatus(userA after userB shared upsert) returned error: %v", err)
	}
	if gotCountsAAfter["want_to_read"] != baselineCounts["want_to_read"] {
		t.Fatalf("CountByStatus(userA)[want_to_read] = %d after userB upsert, want %d (userB's want_to_read must not leak)",
			gotCountsAAfter["want_to_read"], baselineCounts["want_to_read"])
	}
	if gotCountsAAfter["read"] != gotCounts["read"] {
		t.Fatalf("CountByStatus(userA)[read] = %d, want %d (userB upsert on the same book must not change userA's count)",
			gotCountsAAfter["read"], gotCounts["read"])
	}
	// userB now holds exactly two want_to_read rows (decoy + shared read book)
	// and nothing else; userA's reading/read/abandoned rows must not leak in.
	gotCountsB, err := repo.CountByStatus(ctx, userB)
	if err != nil {
		t.Fatalf("CountByStatus(userB) returned error: %v", err)
	}
	if gotCountsB["want_to_read"] != 2 {
		t.Fatalf("CountByStatus(userB)[want_to_read] = %d, want 2 (decoy + shared read book)", gotCountsB["want_to_read"])
	}
	if gotCountsB["reading"] != 0 || gotCountsB["read"] != 0 || gotCountsB["abandoned"] != 0 {
		t.Fatalf("CountByStatus(userB) leaked userA's non-want statuses: %+v", gotCountsB)
	}
	// And the headline cross-user GetByBookID isolation for reading_status:
	// userA's bookReadID is "read"; userB's bookReadID is "want_to_read".
	gotAReadShared, err := repo.GetByBookID(ctx, userA, bookReadID)
	if err != nil {
		t.Fatalf("GetByBookID(userA shared read book) returned error: %v", err)
	}
	if gotAReadShared.Status != "read" {
		t.Fatalf("GetByBookID(userA shared read book) status = %q, want %q", gotAReadShared.Status, "read")
	}
	gotBReadShared, err := repo.GetByBookID(ctx, userB, bookReadID)
	if err != nil {
		t.Fatalf("GetByBookID(userB shared read book) returned error: %v", err)
	}
	if gotBReadShared.Status != "want_to_read" {
		t.Fatalf("GetByBookID(userB shared read book) status = %q, want %q", gotBReadShared.Status, "want_to_read")
	}
	if gotAReadShared.ID == gotBReadShared.ID {
		t.Fatalf("userA and userB share reading_status row id %d for the same book; want distinct per-user rows", gotAReadShared.ID)
	}

	// --- Cross-user negative paths: userA cannot see/delete a book whose
	// only reading_status row belongs to userB (the decoy). ---
	if got, err := repo.GetByBookID(ctx, userA, decoyBookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(userA, userB-only book) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, decoyBookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(userA, userB-only book) error = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetByBookID(ctx, userB, decoyBookID); err != nil {
		t.Fatalf("GetByBookID(userB decoy after userA failed delete) returned error: %v, want intact row", err)
	}
	// Delete(userA, sharedBook) leaves userB's row for that book intact.
	if err := repo.Delete(ctx, userA, bookReadID); err != nil {
		t.Fatalf("Delete(userA, shared read book) returned error: %v", err)
	}
	if got, err := repo.GetByBookID(ctx, userA, bookReadID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(userA shared read book after delete) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if gotBStillThere, err := repo.GetByBookID(ctx, userB, bookReadID); err != nil {
		t.Fatalf("GetByBookID(userB shared read book after userA delete) returned error: %v, want userB row intact", err)
	} else if gotBStillThere.Status != "want_to_read" {
		t.Fatalf("Delete(userA shared) corrupted userB row: status = %q, want want_to_read", gotBStillThere.Status)
	}

	// --- CHECK constraint: status NOT IN allowed list returns an error. ---
	bookInvalidID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Invalid")
	invalid := &models.ReadingStatus{BookID: bookInvalidID, Status: "invalid_status"}
	if err := repo.Upsert(ctx, userA, invalid); err == nil {
		t.Fatalf("Upsert(invalid_status) returned nil error, want CHECK constraint failure")
	}
}

// forceReadingStatusStartedAt rewrites reading_status.started_at for a
// (user_id, book_id) row via raw SQL so the COALESCE preservation assertion
// can use exact-equality comparison against a forced value (instead of
// comparing against the wall-clock-derived auto-set value). Scoped by
// user_id because reading_status is now per-user (one row per
// (user_id, book_id)), mirroring forceUserRatingTimestamps /
// forceUserReviewTimestamps.
func forceReadingStatusStartedAt(t *testing.T, database *DB, userID, bookID, startedAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE reading_status SET started_at = ? WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamp, user id, and book id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, startedAt, userID, bookID)
	if err != nil {
		t.Fatalf("forceReadingStatusStartedAt(user=%d, book=%d, started_at=%d): %v", userID, bookID, startedAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceReadingStatusStartedAt RowsAffected(user=%d, book=%d, started_at=%d): %v", userID, bookID, startedAt, err)
	}
	if affected != 1 {
		t.Fatalf("forceReadingStatusStartedAt(user=%d, book=%d, started_at=%d) affected = %d, want 1", userID, bookID, startedAt, affected)
	}
}

// forceReadingStatusUpdatedAt rewrites reading_status.updated_at for a
// book_id row via raw SQL. The repository's Upsert sets `updated_at =
// models.Now()` from the Go wall clock; if multiple Upserts land in the
// same millisecond the ORDER BY updated_at DESC clause used by List /
// ListByStatus would yield a non-deterministic tiebreak. Forcing a
// strictly-ascending past value on each contract row makes the ORDER BY
// assertion exact regardless of wall-clock resolution. Scoped by user_id
// because reading_status is now per-user (one row per (user_id, book_id)).
func forceReadingStatusUpdatedAt(t *testing.T, database *DB, userID, bookID, updatedAt int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`UPDATE reading_status SET updated_at = ? WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- test-owned injector routed through dialect rewriter; updatedAt, user id, and book id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, updatedAt, userID, bookID)
	if err != nil {
		t.Fatalf("forceReadingStatusUpdatedAt(user=%d, book=%d, updated_at=%d): %v", userID, bookID, updatedAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceReadingStatusUpdatedAt RowsAffected(user=%d, book=%d): %v", userID, bookID, err)
	}
	if affected != 1 {
		t.Fatalf("forceReadingStatusUpdatedAt(user=%d, book=%d) affected = %d, want 1", userID, bookID, affected)
	}
}

// assertReadingStatusStartedAtIsNULL pins the on-disk NULL-ness of
// reading_status.started_at via a raw probe. The Go read path resolves
// SQL NULL through sql.NullInt64 into a nil *models.UnixTime, which is
// also what the Go scanner would do for an on-disk 0 value, so only the
// raw probe distinguishes them.
//
// The query is shaped as `CASE WHEN started_at IS NULL THEN 1 ELSE 0
// END` so both dialects return an integer: SQLite `(col IS NULL)` is
// already integer, but Postgres `(col IS NULL)` is boolean; the CASE
// normalizes both into a portable 0/1 scan target.
func assertReadingStatusStartedAtIsNULL(t *testing.T, database *DB, userID, bookID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT CASE WHEN started_at IS NULL THEN 1 ELSE 0 END
		   FROM reading_status WHERE user_id = ? AND book_id = ?`)
	var got int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; user id and book id are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, userID, bookID).Scan(&got); err != nil {
		t.Fatalf("assertReadingStatusStartedAtIsNULL(user=%d, book=%d) returned error: %v", userID, bookID, err)
	}
	if got != 1 {
		t.Fatalf("reading_status.started_at for user %d book %d is non-NULL, want NULL (unixTimeToNullInt64 writes NULL for nil/zero)", userID, bookID)
	}
}

// assertReadingStatusFinishedAtIsNULL — same shape as
// assertReadingStatusStartedAtIsNULL, on finished_at.
func assertReadingStatusFinishedAtIsNULL(t *testing.T, database *DB, userID, bookID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT CASE WHEN finished_at IS NULL THEN 1 ELSE 0 END
		   FROM reading_status WHERE user_id = ? AND book_id = ?`)
	var got int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; user id and book id are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, userID, bookID).Scan(&got); err != nil {
		t.Fatalf("assertReadingStatusFinishedAtIsNULL(user=%d, book=%d) returned error: %v", userID, bookID, err)
	}
	if got != 1 {
		t.Fatalf("reading_status.finished_at for user %d book %d is non-NULL, want NULL (unixTimeToNullInt64 writes NULL for nil/zero)", userID, bookID)
	}
}

func readingStatusListContainsBookID(all []models.ReadingStatus, bookID int64) bool {
	for _, s := range all {
		if s.BookID == bookID {
			return true
		}
	}
	return false
}
