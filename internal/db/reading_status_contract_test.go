package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	readingStatusContractSlug             = "reading_status"
	readingStatusContractBookTitlePrefix  = "Contract Reading Status Book "
	readingStatusContractBookTitlePattern = readingStatusContractBookTitlePrefix + "%"
	readingStatusContractDecoyBookTitle   = "Seed Decoy Reading Status Book"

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

	// readingStatusTransitionStartedAtMillis is a deterministic past
	// millis injected into `reading_status.started_at` before the
	// "reading → read" transition Upsert. Pinning the pre-transition
	// value lets the COALESCE(excluded.started_at,
	// reading_status.started_at) preservation contract assert via exact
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
// reading/read/abandoned, the `COALESCE(excluded.started_at,
// reading_status.started_at)` preservation contract, and the NULL on-disk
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
	})
}

// cleanReadingStatusContractTables wipes reading_status rows for
// contract-prefixed and decoy books, then the books rows themselves.
// `reading_status.book_id` FK-cascades from `books`, but the harness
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
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{readingStatusContractBookTitlePattern, readingStatusContractDecoyBookTitle},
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

	// --- Missing-row paths up front. ---
	if got, err := repo.GetByBookID(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(missing) error = %v, want ErrNotFound (got status=%+v)", err, got)
	}
	if err := repo.Delete(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}

	// --- Non-contract decoy keeps the List set-membership isolation
	// exercised. The decoy uses status="want_to_read" so it is excluded
	// from the `ListByStatus("reading", ...)` filter result but included
	// in the unfiltered `List(...)` result.
	decoyBookID := createUserContentContractBook(t, database, readingStatusContractDecoyBookTitle)
	decoyStatus := &models.ReadingStatus{BookID: decoyBookID, Status: "want_to_read"}
	if err := repo.Upsert(ctx, decoyStatus); err != nil {
		t.Fatalf("Upsert(decoy) returned error: %v", err)
	}

	// Capture baseline counts so the contract delta is deterministic.
	baselineCounts, err := repo.CountByStatus(ctx)
	if err != nil {
		t.Fatalf("CountByStatus(baseline) returned error: %v", err)
	}
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	if err != nil {
		t.Fatalf("List(baseline) returned error: %v", err)
	}
	_, baselineReadingTotal, err := repo.ListByStatus(ctx, "reading", 1, 0)
	if err != nil {
		t.Fatalf("ListByStatus(reading, baseline) returned error: %v", err)
	}

	// --- Upsert first-call with status="want_to_read", StartedAt=nil,
	// FinishedAt=nil. Round-trip via GetByBookID and assert StartedAt /
	// FinishedAt are nil pointers (not zero models.UnixTime). The raw
	// probes assert the on-disk columns are actually SQL NULL — a
	// regression that wrote 0 sentinel would round-trip as nil through
	// sql.NullInt64.
	bookWantID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Want")
	want := &models.ReadingStatus{BookID: bookWantID, Status: "want_to_read"}
	if err := repo.Upsert(ctx, want); err != nil {
		t.Fatalf("Upsert(want_to_read) returned error: %v", err)
	}
	gotWant, err := repo.GetByBookID(ctx, bookWantID)
	if err != nil {
		t.Fatalf("GetByBookID(want_to_read) returned error: %v", err)
	}
	if gotWant.StartedAt != nil {
		t.Fatalf("Upsert(want_to_read) round-trip StartedAt = %v, want nil", gotWant.StartedAt)
	}
	if gotWant.FinishedAt != nil {
		t.Fatalf("Upsert(want_to_read) round-trip FinishedAt = %v, want nil", gotWant.FinishedAt)
	}
	assertReadingStatusStartedAtIsNULL(t, database, bookWantID)
	assertReadingStatusFinishedAtIsNULL(t, database, bookWantID)

	// --- Upsert with status="reading", StartedAt=nil. The implementation
	// auto-sets `StartedAt = models.Now()`. Verify via re-fetch and a
	// wall-clock proximity check.
	bookReadingID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Reading")
	beforeReading := time.Now().UTC()
	reading := &models.ReadingStatus{BookID: bookReadingID, Status: "reading"}
	if err := repo.Upsert(ctx, reading); err != nil {
		t.Fatalf("Upsert(reading) returned error: %v", err)
	}
	afterReading := time.Now().UTC()
	gotReading, err := repo.GetByBookID(ctx, bookReadingID)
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
	assertReadingStatusFinishedAtIsNULL(t, database, bookReadingID)

	// --- Upsert with status="read", FinishedAt=nil. The implementation
	// auto-sets `FinishedAt = models.Now()` (and also `StartedAt`
	// because Upsert auto-sets StartedAt when status is "reading"; for
	// "read" only FinishedAt is auto-set per the implementation).
	bookReadID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Read")
	beforeRead := time.Now().UTC()
	read := &models.ReadingStatus{BookID: bookReadID, Status: "read"}
	if err := repo.Upsert(ctx, read); err != nil {
		t.Fatalf("Upsert(read) returned error: %v", err)
	}
	afterRead := time.Now().UTC()
	gotRead, err := repo.GetByBookID(ctx, bookReadID)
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
	assertReadingStatusStartedAtIsNULL(t, database, bookReadID)

	// --- Upsert with status="abandoned", FinishedAt=nil. Same auto-set
	// for FinishedAt; StartedAt stays nil because abandoned does not
	// auto-set StartedAt.
	bookAbandonedID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Abandoned")
	beforeAbandoned := time.Now().UTC()
	abandoned := &models.ReadingStatus{BookID: bookAbandonedID, Status: "abandoned"}
	if err := repo.Upsert(ctx, abandoned); err != nil {
		t.Fatalf("Upsert(abandoned) returned error: %v", err)
	}
	afterAbandoned := time.Now().UTC()
	gotAbandoned, err := repo.GetByBookID(ctx, bookAbandonedID)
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
	// without providing StartedAt. The COALESCE(excluded.started_at,
	// reading_status.started_at) clause preserves the existing
	// started_at. Use the deterministic-past injector to make the
	// equality check exact.
	forceReadingStatusStartedAt(t, database, bookReadingID, readingStatusTransitionStartedAtMillis)
	transition := &models.ReadingStatus{BookID: bookReadingID, Status: "read"}
	if err := repo.Upsert(ctx, transition); err != nil {
		t.Fatalf("Upsert(transition reading→read) returned error: %v", err)
	}
	gotTransitioned, err := repo.GetByBookID(ctx, bookReadingID)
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
		t.Fatalf("Upsert(transition) StartedAt = %d, want %d (COALESCE(excluded.started_at, reading_status.started_at) must preserve existing)",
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
	if err := repo.Upsert(ctx, wantToReading); err != nil {
		t.Fatalf("Upsert(want_to_read→reading) returned error: %v", err)
	}
	afterWantToReading := time.Now().UTC()
	gotWantToReading, err := repo.GetByBookID(ctx, bookWantID)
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
	// exactly via COALESCE(excluded.started_at, reading_status.started_at)
	// because the second Upsert passes a nil StartedAt that round-trips
	// as SQL NULL through unixTimeToNullInt64.
	bookReading2ID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Reading2")
	reading2 := &models.ReadingStatus{BookID: bookReading2ID, Status: "reading"}
	if err := repo.Upsert(ctx, reading2); err != nil {
		t.Fatalf("Upsert(reading2) returned error: %v", err)
	}
	gotReading2, err := repo.GetByBookID(ctx, bookReading2ID)
	if err != nil {
		t.Fatalf("GetByBookID(reading2) returned error: %v", err)
	}
	if gotReading2.StartedAt == nil {
		t.Fatalf("Upsert(reading2) StartedAt = nil, want auto-set")
	}
	capturedStartedAtMillis := gotReading2.StartedAt.Time.UnixMilli()
	beforeAbandonTransition := time.Now().UTC()
	reading2Abandoned := &models.ReadingStatus{BookID: bookReading2ID, Status: "abandoned"}
	if err := repo.Upsert(ctx, reading2Abandoned); err != nil {
		t.Fatalf("Upsert(reading2→abandoned) returned error: %v", err)
	}
	afterAbandonTransition := time.Now().UTC()
	gotReading2Abandoned, err := repo.GetByBookID(ctx, bookReading2ID)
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
		t.Fatalf("Upsert(reading2→abandoned) StartedAt = %d, want preserved %d (COALESCE(excluded.started_at, reading_status.started_at) must preserve existing)",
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
	if err := repo.Upsert(ctx, explicit); err != nil {
		t.Fatalf("Upsert(explicit StartedAt) returned error: %v", err)
	}
	gotExplicit, err := repo.GetByBookID(ctx, bookAbandonedID)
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

	// --- ListByStatus("reading"): baseline + 2 contract rows.
	//   - bookWantID:     transitioned want_to_read → reading
	//   - bookAbandonedID: transitioned abandoned → reading (explicit Upsert)
	// The `bookReadingID` row transitioned to "read" earlier,
	// `bookReading2ID` transitioned to "abandoned", and the decoy uses
	// "want_to_read", so all three are excluded from this filter.
	//
	// Inject deterministic-ascending updated_at on the two "reading" rows
	// so the ORDER BY updated_at DESC assertion below is unambiguous.
	forceReadingStatusUpdatedAt(t, database, bookWantID, readingStatusForcedAlphaMillis)
	forceReadingStatusUpdatedAt(t, database, bookAbandonedID, readingStatusForcedBetaMillis)
	readingList, readingTotal, err := repo.ListByStatus(ctx, "reading", 20, 0)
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
	if _, totalNegLimit, err := repo.ListByStatus(ctx, "reading", -1, 0); err != nil {
		t.Fatalf("ListByStatus(reading, -1, 0) returned error: %v", err)
	} else if totalNegLimit != baselineReadingTotal+2 {
		t.Fatalf("ListByStatus(reading, -1, 0) total = %d, want %d", totalNegLimit, baselineReadingTotal+2)
	}
	if got, _, err := repo.ListByStatus(ctx, "reading", 2000, 0); err != nil {
		t.Fatalf("ListByStatus(reading, 2000, 0) returned error: %v", err)
	} else if len(got) > 1000 {
		t.Fatalf("ListByStatus(reading, 2000, 0) len = %d, want <= 1000 (limit clamp)", len(got))
	}
	if _, _, err := repo.ListByStatus(ctx, "reading", 20, -5); err != nil {
		t.Fatalf("ListByStatus(reading, 20, -5) returned error: %v", err)
	}

	// --- List baseline-delta total + ORDER BY updated_at DESC. The
	// decoy IS expected to appear in the unfiltered list.
	//
	// Contract row count is 5 distinct book_ids: bookWantID (now
	// "reading"), bookReadingID ("read"), bookReadID ("read"),
	// bookAbandonedID ("reading"), and bookReading2ID ("abandoned").
	//
	// Inject deterministic-ascending updated_at on three of the contract
	// rows so the ORDER BY updated_at DESC clause produces a known
	// suffix in the result. The other two rows retain their wall-clock
	// updated_at (which will be larger than the forced past millis and
	// therefore sort earlier in DESC order).
	forceReadingStatusUpdatedAt(t, database, bookReadID, readingStatusForcedAlphaMillis)
	forceReadingStatusUpdatedAt(t, database, bookReadingID, readingStatusForcedBetaMillis)
	forceReadingStatusUpdatedAt(t, database, bookWantID, readingStatusForcedGammaMillis)
	allList, allTotal, err := repo.List(ctx, 20, 0)
	if err != nil {
		t.Fatalf("List(20, 0) returned error: %v", err)
	}
	if allTotal != baselineTotal+5 {
		t.Fatalf("List(20, 0) total = %d, want %d (baseline=%d + 5 contract rows)",
			allTotal, baselineTotal+5, baselineTotal)
	}
	if !readingStatusListContainsBookID(allList, decoyBookID) {
		t.Fatalf("List(20, 0) did not include decoy book_id %d; List has no status filter and must surface the decoy", decoyBookID)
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
		t.Fatalf("List(20, 0) forced-row contract rows len = %d, want 3 (gamma, beta, alpha all present)", len(forcedAllOrder))
	}
	if forcedAllOrder[0] != bookWantID || forcedAllOrder[1] != bookReadingID || forcedAllOrder[2] != bookReadID {
		t.Fatalf("List(20, 0) ORDER BY updated_at DESC violated; got forced bookIDs %v, want [%d, %d, %d]",
			forcedAllOrder, bookWantID, bookReadingID, bookReadID)
	}

	// --- List clamp coverage. ---
	if _, totalNegLimit, err := repo.List(ctx, -1, 0); err != nil {
		t.Fatalf("List(-1, 0) returned error: %v", err)
	} else if totalNegLimit != baselineTotal+5 {
		t.Fatalf("List(-1, 0) total = %d, want %d", totalNegLimit, baselineTotal+5)
	}
	if got, _, err := repo.List(ctx, 2000, 0); err != nil {
		t.Fatalf("List(2000, 0) returned error: %v", err)
	} else if len(got) > 1000 {
		t.Fatalf("List(2000, 0) len = %d, want <= 1000 (limit clamp)", len(got))
	}
	if _, _, err := repo.List(ctx, 20, -5); err != nil {
		t.Fatalf("List(20, -5) returned error: %v", err)
	}

	// --- CountByStatus baseline-delta. Current contract state:
	//   bookWantID:      status=reading (after want_to_read→reading transition)
	//   bookReadingID:   status=read (after reading→read transition)
	//   bookReadID:      status=read
	//   bookAbandonedID: status=reading (after explicit upsert above)
	//   bookReading2ID:  status=abandoned (after reading→abandoned transition)
	//   decoyBookID:     status=want_to_read (baseline-only contribution)
	//
	// So contract delta over baseline:
	//   want_to_read: +0 (bookWantID transitioned out; decoy already in baseline)
	//   reading:      +2 (bookWantID, bookAbandonedID)
	//   read:         +2 (bookReadingID, bookReadID)
	//   abandoned:    +1 (bookReading2ID)
	gotCounts, err := repo.CountByStatus(ctx)
	if err != nil {
		t.Fatalf("CountByStatus(after contract) returned error: %v", err)
	}
	wantDeltas := map[string]int{
		"want_to_read": 0,
		"reading":      2,
		"read":         2,
		"abandoned":    1,
	}
	for status, wantDelta := range wantDeltas {
		base := baselineCounts[status]
		got := gotCounts[status]
		if got != base+wantDelta {
			t.Fatalf("CountByStatus[%q] = %d, want %d (baseline=%d + contract delta %d)",
				status, got, base+wantDelta, base, wantDelta)
		}
	}

	// --- CHECK constraint: status NOT IN allowed list returns an error. ---
	bookInvalidID := createUserContentContractBook(t, database, readingStatusContractBookTitlePrefix+"Invalid")
	invalid := &models.ReadingStatus{BookID: bookInvalidID, Status: "invalid_status"}
	if err := repo.Upsert(ctx, invalid); err == nil {
		t.Fatalf("Upsert(invalid_status) returned nil error, want CHECK constraint failure")
	}
}

// forceReadingStatusStartedAt rewrites reading_status.started_at for a
// book_id row via raw SQL so the COALESCE preservation assertion can use
// exact-equality comparison against a forced value (instead of comparing
// against the wall-clock-derived auto-set value).
func forceReadingStatusStartedAt(t *testing.T, database *DB, bookID, startedAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE reading_status SET started_at = ? WHERE book_id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamp and book id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, startedAt, bookID)
	if err != nil {
		t.Fatalf("forceReadingStatusStartedAt(book=%d, started_at=%d): %v", bookID, startedAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceReadingStatusStartedAt RowsAffected(book=%d, started_at=%d): %v", bookID, startedAt, err)
	}
	if affected != 1 {
		t.Fatalf("forceReadingStatusStartedAt(book=%d, started_at=%d) affected = %d, want 1", bookID, startedAt, affected)
	}
}

// forceReadingStatusUpdatedAt rewrites reading_status.updated_at for a
// book_id row via raw SQL. The repository's Upsert sets `updated_at =
// models.Now()` from the Go wall clock; if multiple Upserts land in the
// same millisecond the ORDER BY updated_at DESC clause used by List /
// ListByStatus would yield a non-deterministic tiebreak. Forcing a
// strictly-ascending past value on each contract row makes the ORDER BY
// assertion exact regardless of wall-clock resolution.
func forceReadingStatusUpdatedAt(t *testing.T, database *DB, bookID, updatedAt int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`UPDATE reading_status SET updated_at = ? WHERE book_id = ?`)
	//#nosec G701 -- test-owned injector routed through dialect rewriter; bookID and updatedAt are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, updatedAt, bookID)
	if err != nil {
		t.Fatalf("forceReadingStatusUpdatedAt(book=%d, updated_at=%d): %v", bookID, updatedAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceReadingStatusUpdatedAt RowsAffected(book=%d): %v", bookID, err)
	}
	if affected != 1 {
		t.Fatalf("forceReadingStatusUpdatedAt(book=%d) affected = %d, want 1", bookID, affected)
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
func assertReadingStatusStartedAtIsNULL(t *testing.T, database *DB, bookID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT CASE WHEN started_at IS NULL THEN 1 ELSE 0 END
		   FROM reading_status WHERE book_id = ?`)
	var got int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; book id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, bookID).Scan(&got); err != nil {
		t.Fatalf("assertReadingStatusStartedAtIsNULL(book=%d) returned error: %v", bookID, err)
	}
	if got != 1 {
		t.Fatalf("reading_status.started_at for book %d is non-NULL, want NULL (unixTimeToNullInt64 writes NULL for nil/zero)", bookID)
	}
}

// assertReadingStatusFinishedAtIsNULL — same shape as
// assertReadingStatusStartedAtIsNULL, on finished_at.
func assertReadingStatusFinishedAtIsNULL(t *testing.T, database *DB, bookID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT CASE WHEN finished_at IS NULL THEN 1 ELSE 0 END
		   FROM reading_status WHERE book_id = ?`)
	var got int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; book id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, bookID).Scan(&got); err != nil {
		t.Fatalf("assertReadingStatusFinishedAtIsNULL(book=%d) returned error: %v", bookID, err)
	}
	if got != 1 {
		t.Fatalf("reading_status.finished_at for book %d is non-NULL, want NULL (unixTimeToNullInt64 writes NULL for nil/zero)", bookID)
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
