package services_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// NOTE: the seed helpers in this file (seedLibrary, seedSyncLog, seedBook,
// seedPresence) intentionally duplicate the ones in
// internal/db/calibre_overlap_repo_test.go. Extracting them to a shared
// dbtest package would force exporting test-only plumbing across the
// internal/db boundary (e.g. sortInt64s, package-scoped migration helpers)
// for a ~40-line helper; the duplication is cheap and keeps each test
// package self-contained.

// overlapTestEnv bundles the three things every overlap-service test needs:
// a fresh migrated DB, its repository handle, and the service under test.
type overlapTestEnv struct {
	db      *db.DB
	repo    *db.CalibreRepository
	service *services.OverlapService
}

// newOverlapTestEnv spins up a fresh test environment. Uses setupTestDB from
// the sibling calibre_sync_service_test.go file (same _test package).
func newOverlapTestEnv(t *testing.T) *overlapTestEnv {
	t.Helper()
	database := setupTestDB(t)
	repo := db.NewCalibreRepository(database)
	return &overlapTestEnv{
		db:      database,
		repo:    repo,
		service: services.NewOverlapService(repo),
	}
}

// seedOverlapLibrary inserts a library with a unique name tied to the test.
func (e *overlapTestEnv) seedLibrary(t *testing.T, ctx context.Context, name string) int64 {
	t.Helper()
	lib := &models.CalibreLibrary{
		Name:        name,
		LibraryPath: "/tmp/" + name,
		IsActive:    true,
	}
	id, err := e.repo.CreateLibrary(ctx, lib)
	if err != nil {
		t.Fatalf("seed library %q: %v", name, err)
	}
	return id
}

// seedSyncLog inserts a sync_log with explicit started_at so tests can pin
// presence.observed_at anywhere in their chosen timeline without tripping the
// cross-table monotonic trigger.
func (e *overlapTestEnv) seedSyncLog(
	t *testing.T, ctx context.Context, libraryID int64, status string, startedAtMs int64,
) int64 {
	t.Helper()
	started := models.FromUnixMilli(startedAtMs)
	log := &models.CalibreSyncLog{
		LibraryID: libraryID,
		Status:    status,
		StartedAt: started,
	}
	if status == "completed" || status == "failed" {
		log.CompletedAt = &started
	}
	id, err := e.repo.CreateSyncLog(ctx, log)
	if err != nil {
		t.Fatalf("seed sync_log (%s): %v", status, err)
	}
	return id
}

// seedBook inserts a books row via the raw writer so presence.book_id FKs
// resolve. Keeps to a minimal column set -- overlap is indifferent to the
// book's metadata.
func (e *overlapTestEnv) seedBook(t *testing.T, ctx context.Context, id int64, title string) int64 {
	t.Helper()
	now := int64(1_700_000_000_000)
	if _, err := e.db.Writer().ExecContext(ctx,
		`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		id, title, now, now,
	); err != nil {
		t.Fatalf("seed book %d: %v", id, err)
	}
	return id
}

// seedPresence is a thin wrapper over repo.CreateBookPresence.
func (e *overlapTestEnv) seedPresence(
	t *testing.T, ctx context.Context,
	syncLogID, libraryID, calibreBookID, bookID int64,
	hash *string, observedAtMs int64,
) {
	t.Helper()
	var bID *int64
	if bookID != 0 {
		id := bookID
		bID = &id
	}
	p := &models.CalibreBookPresence{
		SyncLogID:     syncLogID,
		LibraryID:     libraryID,
		CalibreBookID: calibreBookID,
		BookID:        bID,
		FileHash:      hash,
		ObservedAt:    models.FromUnixMilli(observedAtMs),
	}
	if err := e.repo.CreateBookPresence(ctx, p); err != nil {
		t.Fatalf("seed presence lib=%d cal=%d: %v", libraryID, calibreBookID, err)
	}
}

// hashFor generates a deterministic pseudo-hash from an int seed. We do not
// need real SHA-256s here -- only strings that pass the repo's client-side
// regex gate (64 lowercase hex chars).
func hashFor(seed int) string {
	h := fmt.Sprintf("%064x", seed)
	// fmt.Sprintf %x is always lowercase; defensive guard for readability.
	return strings.ToLower(h)
}

// TestOverlapListReturnsNoRowsForSingleLibraryBook seeds a book in exactly
// one library; overlap must be empty.
func TestOverlapListReturnsNoRowsForSingleLibraryBook(t *testing.T) {
	t.Parallel()

	env := newOverlapTestEnv(t)
	ctx := context.Background()

	libA := env.seedLibrary(t, ctx, "solo-A")
	syncA := env.seedSyncLog(t, ctx, libA, "completed", 1_700_000_000_000)
	bookID := env.seedBook(t, ctx, 1, "Only in A")
	env.seedPresence(t, ctx, syncA, libA, 1, bookID, nil, 1_700_000_001_000)

	got, err := env.service.ListOverlap(ctx)
	if err != nil {
		t.Fatalf("ListOverlap: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("overlap len = %d, want 0", len(got))
	}
}

// TestOverlapListIsSymmetric is a property test: if book B appears in
// overlap for (libA, libB), then swapping libA<->libB in the seeding does
// not change the logical overlap result for B -- the library set is identity
// modulo ordering. We run 20 randomized trials.
func TestOverlapListIsSymmetric(t *testing.T) {
	t.Parallel()

	const trials = 20
	//#nosec G404 -- deterministic test fixture seed; symmetric overlap property must reproduce across runs
	rng := rand.New(rand.NewSource(0xC0FFEE))

	for trial := 0; trial < trials; trial++ {
		seed := rng.Int63()
		t.Run(fmt.Sprintf("trial-%d", trial), func(t *testing.T) {
			t.Parallel()

			// Snapshot 1: A seeded before B.
			env1 := newOverlapTestEnv(t)
			ctx := context.Background()
			libA1 := env1.seedLibrary(t, ctx, fmt.Sprintf("symA-%d", seed))
			libB1 := env1.seedLibrary(t, ctx, fmt.Sprintf("symB-%d", seed))
			sA1 := env1.seedSyncLog(t, ctx, libA1, "completed", 1_700_000_000_000)
			sB1 := env1.seedSyncLog(t, ctx, libB1, "completed", 1_700_000_000_000)
			book1 := env1.seedBook(t, ctx, 1, "Shared")
			env1.seedPresence(t, ctx, sA1, libA1, 10, book1, nil, 1_700_000_001_000)
			env1.seedPresence(t, ctx, sB1, libB1, 20, book1, nil, 1_700_000_002_000)

			got1, err := env1.service.ListOverlap(ctx)
			if err != nil {
				t.Fatalf("snapshot 1: %v", err)
			}

			// Snapshot 2: insertion order reversed (B before A).
			env2 := newOverlapTestEnv(t)
			libB2 := env2.seedLibrary(t, ctx, fmt.Sprintf("symB-%d-r", seed))
			libA2 := env2.seedLibrary(t, ctx, fmt.Sprintf("symA-%d-r", seed))
			sB2 := env2.seedSyncLog(t, ctx, libB2, "completed", 1_700_000_000_000)
			sA2 := env2.seedSyncLog(t, ctx, libA2, "completed", 1_700_000_000_000)
			book2 := env2.seedBook(t, ctx, 1, "Shared")
			env2.seedPresence(t, ctx, sB2, libB2, 20, book2, nil, 1_700_000_002_000)
			env2.seedPresence(t, ctx, sA2, libA2, 10, book2, nil, 1_700_000_001_000)

			got2, err := env2.service.ListOverlap(ctx)
			if err != nil {
				t.Fatalf("snapshot 2: %v", err)
			}

			if len(got1) != 1 || len(got2) != 1 {
				t.Fatalf("overlap rows: snap1=%d snap2=%d, want 1 each", len(got1), len(got2))
			}
			if got1[0].LibraryCount != got2[0].LibraryCount {
				t.Errorf("library_count differs: %d vs %d", got1[0].LibraryCount, got2[0].LibraryCount)
			}
			// Symmetric-across-two-libs test: ground truth for LibraryCount
			// is exactly 2 on both snapshots.
			if got1[0].LibraryCount != 2 {
				t.Errorf("snap1 library_count = %d, want 2", got1[0].LibraryCount)
			}
			if got2[0].LibraryCount != 2 {
				t.Errorf("snap2 library_count = %d, want 2", got2[0].LibraryCount)
			}
			// Each snapshot's LibraryIDs must equal the two seeded IDs in
			// ascending order -- the two envs will have numerically
			// different IDs (fresh DBs) so we compare against each env's
			// own pair rather than a global constant.
			want1 := []int64{libA1, libB1}
			sort.Slice(want1, func(i, j int) bool { return want1[i] < want1[j] })
			if !reflect.DeepEqual(got1[0].LibraryIDs, want1) {
				t.Errorf("snap1 library_ids = %v, want %v", got1[0].LibraryIDs, want1)
			}
			want2 := []int64{libA2, libB2}
			sort.Slice(want2, func(i, j int) bool { return want2[i] < want2[j] })
			if !reflect.DeepEqual(got2[0].LibraryIDs, want2) {
				t.Errorf("snap2 library_ids = %v, want %v", got2[0].LibraryIDs, want2)
			}
		})
	}
}

// TestOverlapListIsDeterministic is a property test: repeated ListOverlap
// calls against the same DB state return identical row sets with identical
// sorted library_ids. We call it 25 times.
func TestOverlapListIsDeterministic(t *testing.T) {
	t.Parallel()

	env := newOverlapTestEnv(t)
	ctx := context.Background()

	libA := env.seedLibrary(t, ctx, "det-A")
	libB := env.seedLibrary(t, ctx, "det-B")
	libC := env.seedLibrary(t, ctx, "det-C")
	sA := env.seedSyncLog(t, ctx, libA, "completed", 1_700_000_000_000)
	sB := env.seedSyncLog(t, ctx, libB, "completed", 1_700_000_000_000)
	sC := env.seedSyncLog(t, ctx, libC, "completed", 1_700_000_000_000)
	shared := env.seedBook(t, ctx, 1, "Shared in A and B and C")
	onlyAB := env.seedBook(t, ctx, 2, "Only in A and B")
	env.seedPresence(t, ctx, sA, libA, 10, shared, nil, 1_700_000_001_000)
	env.seedPresence(t, ctx, sB, libB, 20, shared, nil, 1_700_000_002_000)
	env.seedPresence(t, ctx, sC, libC, 30, shared, nil, 1_700_000_003_000)
	env.seedPresence(t, ctx, sA, libA, 11, onlyAB, nil, 1_700_000_004_000)
	env.seedPresence(t, ctx, sB, libB, 21, onlyAB, nil, 1_700_000_005_000)

	first, err := env.service.ListOverlap(ctx)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	for i := 0; i < 25; i++ {
		got, err := env.service.ListOverlap(ctx)
		if err != nil {
			t.Fatalf("iter %d: %v", i, err)
		}
		if !reflect.DeepEqual(first, got) {
			t.Fatalf("iter %d drifted:\n first=%+v\n got  =%+v", i, first, got)
		}
	}
	// Sanity: library_ids within each row are sorted ascending.
	for _, row := range first {
		for j := 1; j < len(row.LibraryIDs); j++ {
			if row.LibraryIDs[j-1] > row.LibraryIDs[j] {
				t.Errorf("row book_id=%d library_ids not sorted: %v", row.BookID, row.LibraryIDs)
			}
		}
	}
}

// TestBookPresenceTimelineIsDeterministic reconstructs the same history
// twice and asserts equality.
func TestBookPresenceTimelineIsDeterministic(t *testing.T) {
	t.Parallel()

	env := newOverlapTestEnv(t)
	ctx := context.Background()

	libA := env.seedLibrary(t, ctx, "timeline-det-A")
	libB := env.seedLibrary(t, ctx, "timeline-det-B")
	s1 := env.seedSyncLog(t, ctx, libA, "completed", 1_700_000_000_000)
	s2 := env.seedSyncLog(t, ctx, libB, "completed", 1_700_000_000_000)
	bookID := env.seedBook(t, ctx, 1, "Book")

	h := hashFor(1)
	env.seedPresence(t, ctx, s1, libA, 10, bookID, &h, 1_700_000_001_000)
	env.seedPresence(t, ctx, s2, libB, 20, bookID, &h, 1_700_000_002_000)

	// Tombstone against libB at a later time.
	removed := models.FromUnixMilli(1_700_000_003_000)
	bID := bookID
	if err := env.repo.UpsertTombstone(ctx, &models.CalibreBookTombstone{
		LibraryID:     libB,
		CalibreBookID: 20,
		BookID:        &bID,
		FirstSeenAt:   models.FromUnixMilli(1_700_000_002_000),
		LastSeenAt:    models.FromUnixMilli(1_700_000_002_000),
		RemovedAt:     &removed,
	}); err != nil {
		t.Fatalf("upsert tombstone: %v", err)
	}

	first, err := env.service.BookPresenceHistory(ctx, bookID)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	for i := 0; i < 20; i++ {
		again, err := env.service.BookPresenceHistory(ctx, bookID)
		if err != nil {
			t.Fatalf("iter %d: %v", i, err)
		}
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("iter %d drifted:\n first=%+v\n again=%+v", i, first, again)
		}
	}
}

// TestBookPresenceTimelineMonotonicObservedAt is a property test: for any
// randomized batch of presence insertions, the returned Observations slice is
// non-decreasing on observed_at. 20 trials.
func TestBookPresenceTimelineMonotonicObservedAt(t *testing.T) {
	t.Parallel()

	const trials = 20
	//#nosec G404 -- deterministic test fixture seed; monotonic-observed-at property must reproduce across runs
	rng := rand.New(rand.NewSource(0xFEED))

	for trial := 0; trial < trials; trial++ {
		seed := rng.Int63()
		t.Run(fmt.Sprintf("trial-%d", trial), func(t *testing.T) {
			t.Parallel()

			env := newOverlapTestEnv(t)
			ctx := context.Background()
			libA := env.seedLibrary(t, ctx, fmt.Sprintf("mono-%d", seed))
			sA := env.seedSyncLog(t, ctx, libA, "completed", 1_700_000_000_000)
			bookID := env.seedBook(t, ctx, 1, fmt.Sprintf("Book-%d", seed))

			trng := rand.New(rand.NewSource(seed))
			n := 3 + trng.Intn(10)
			observedTimes := make([]int64, 0, n)
			for i := 0; i < n; i++ {
				// All timestamps >= started_at; randomly distributed.
				observedTimes = append(observedTimes, 1_700_000_001_000+trng.Int63n(1_000_000))
			}
			for i, ts := range observedTimes {
				env.seedPresence(t, ctx, sA, libA, int64(i+1), bookID, nil, ts)
			}

			timeline, err := env.service.BookPresenceHistory(ctx, bookID)
			if err != nil {
				t.Fatalf("history: %v", err)
			}
			if len(timeline.Observations) != n {
				t.Fatalf("observations len = %d, want %d", len(timeline.Observations), n)
			}
			for i := 1; i < len(timeline.Observations); i++ {
				prev := timeline.Observations[i-1].ObservedAt.Time.UnixMilli()
				cur := timeline.Observations[i].ObservedAt.Time.UnixMilli()
				if cur < prev {
					t.Fatalf("not monotonic at %d: prev=%d cur=%d", i, prev, cur)
				}
			}
		})
	}
}

// TestBookVersionsGroupingTransitivity is a property test: if two presence
// rows share the same file_hash, they land in the same version group; no
// hash value ever appears in more than one group. 25 randomized trials.
func TestBookVersionsGroupingTransitivity(t *testing.T) {
	t.Parallel()

	const trials = 25
	rng := rand.New(rand.NewSource(0xD00D))

	for trial := 0; trial < trials; trial++ {
		seed := rng.Int63()
		t.Run(fmt.Sprintf("trial-%d", trial), func(t *testing.T) {
			t.Parallel()

			env := newOverlapTestEnv(t)
			ctx := context.Background()
			trng := rand.New(rand.NewSource(seed))

			libA := env.seedLibrary(t, ctx, fmt.Sprintf("trans-A-%d", seed))
			libB := env.seedLibrary(t, ctx, fmt.Sprintf("trans-B-%d", seed))
			sA := env.seedSyncLog(t, ctx, libA, "completed", 1_700_000_000_000)
			sB := env.seedSyncLog(t, ctx, libB, "completed", 1_700_000_000_000)
			bookID := env.seedBook(t, ctx, 1, "Book")

			// Two or three hash classes, 2-5 presence rows per class.
			hashCount := 2 + trng.Intn(2)
			hashes := make([]string, hashCount)
			for i := range hashes {
				hashes[i] = hashFor(int(seed) + i*17)
			}

			// Record ground truth: which hash -> which set of library IDs.
			expected := make(map[string]map[int64]bool, hashCount)
			calID := int64(1)
			for _, h := range hashes {
				if expected[h] == nil {
					expected[h] = map[int64]bool{}
				}
				// Insert multiple presence rows for this hash across both libs.
				rowsPerHash := 2 + trng.Intn(4)
				for j := 0; j < rowsPerHash; j++ {
					pickLibA := trng.Intn(2) == 0
					lib := libB
					sync := sB
					if pickLibA {
						lib = libA
						sync = sA
					}
					hh := h
					env.seedPresence(t, ctx, sync, lib, calID, bookID, &hh,
						1_700_000_001_000+trng.Int63n(1_000))
					expected[h][lib] = true
					calID++
				}
			}

			versions, err := env.service.BookVersions(ctx, bookID)
			if err != nil {
				t.Fatalf("BookVersions: %v", err)
			}
			// Every hash in ground truth appears exactly once in versions.
			seen := map[string]bool{}
			for _, v := range versions {
				if seen[v.Hash] {
					t.Fatalf("hash %q appears in more than one group (transitivity violation)", v.Hash)
				}
				seen[v.Hash] = true

				wantSet := expected[v.Hash]
				if wantSet == nil {
					t.Fatalf("hash %q not in ground truth", v.Hash)
				}
				if len(v.LibraryIDs) != len(wantSet) {
					t.Fatalf("hash %q: got %d library IDs, want %d", v.Hash, len(v.LibraryIDs), len(wantSet))
				}
				for _, id := range v.LibraryIDs {
					if !wantSet[id] {
						t.Errorf("hash %q: unexpected library %d", v.Hash, id)
					}
				}
			}
			if len(seen) != len(expected) {
				t.Errorf("group count = %d, want %d", len(seen), len(expected))
			}
			// Reverse coverage: every hash in ground truth must have been
			// emitted at least once (guards against a repo that silently
			// drops a group even when the count matches by coincidence).
			for h := range expected {
				if !seen[h] {
					t.Errorf("expected hash %q not found in versions", h)
				}
			}
		})
	}
}

// TestBookVersionsStabilityAcrossReSync re-syncs identical (hash, library,
// calibre_book_id) presence rows in a new sync cycle and asserts the version
// set does not grow. Only a byte-level change (new hash) may introduce a new
// group.
func TestBookVersionsStabilityAcrossReSync(t *testing.T) {
	t.Parallel()

	env := newOverlapTestEnv(t)
	ctx := context.Background()

	libA := env.seedLibrary(t, ctx, "stable-A")
	libB := env.seedLibrary(t, ctx, "stable-B")
	h1 := hashFor(1)
	h2 := hashFor(2)

	// Cycle 1.
	sA1 := env.seedSyncLog(t, ctx, libA, "completed", 1_700_000_000_000)
	sB1 := env.seedSyncLog(t, ctx, libB, "completed", 1_700_000_000_000)
	bookID := env.seedBook(t, ctx, 1, "Book")
	env.seedPresence(t, ctx, sA1, libA, 10, bookID, &h1, 1_700_000_001_000)
	env.seedPresence(t, ctx, sB1, libB, 20, bookID, &h2, 1_700_000_002_000)

	before, err := env.service.BookVersions(ctx, bookID)
	if err != nil {
		t.Fatalf("before: %v", err)
	}
	// Snapshot FirstSeenAt per hash from cycle 1 so cycle 2 can assert the
	// earliest-observation timestamp never moves forward when identical
	// presence rows are re-synced.
	firstSeenByHash := make(map[string]models.UnixTime, len(before))
	for _, v := range before {
		firstSeenByHash[v.Hash] = v.FirstSeenAt
	}

	// Cycle 2: same hashes, same libraries, new sync_log_ids.
	sA2 := env.seedSyncLog(t, ctx, libA, "completed", 1_700_000_010_000)
	sB2 := env.seedSyncLog(t, ctx, libB, "completed", 1_700_000_010_000)
	env.seedPresence(t, ctx, sA2, libA, 10, bookID, &h1, 1_700_000_011_000)
	env.seedPresence(t, ctx, sB2, libB, 20, bookID, &h2, 1_700_000_012_000)

	after, err := env.service.BookVersions(ctx, bookID)
	if err != nil {
		t.Fatalf("after: %v", err)
	}
	if len(before) != len(after) {
		t.Fatalf("version count changed: before=%d after=%d", len(before), len(after))
	}
	// Hash sets must match; LastSeenAt may have advanced in `after`.
	beforeHashes := map[string]bool{}
	for _, v := range before {
		beforeHashes[v.Hash] = true
	}
	afterHashes := map[string]bool{}
	for _, v := range after {
		afterHashes[v.Hash] = true
	}
	if !reflect.DeepEqual(beforeHashes, afterHashes) {
		t.Errorf("hash sets differ: before=%v after=%v", beforeHashes, afterHashes)
	}
	// Library membership per hash is identical.
	for _, v := range after {
		var match *models.BookVersion
		for i := range before {
			if before[i].Hash == v.Hash {
				match = &before[i]
				break
			}
		}
		if match == nil {
			t.Errorf("hash %q missing in before snapshot", v.Hash)
			continue
		}
		if !reflect.DeepEqual(match.LibraryIDs, v.LibraryIDs) {
			t.Errorf("hash %q library_ids changed: before=%v after=%v",
				v.Hash, match.LibraryIDs, v.LibraryIDs)
		}
		// FirstSeenAt must be pinned to the earliest observation across all
		// cycles -- a re-sync of the same hash cannot make first-seen newer.
		want := firstSeenByHash[v.Hash]
		if v.FirstSeenAt.Time.UnixMilli() != want.Time.UnixMilli() {
			t.Errorf("hash %q FirstSeenAt drifted: before=%d after=%d",
				v.Hash, want.Time.UnixMilli(), v.FirstSeenAt.Time.UnixMilli())
		}
	}

	// Cycle 3: introduce a genuinely new hash (simulated byte change on lib A).
	h3 := hashFor(3)
	sA3 := env.seedSyncLog(t, ctx, libA, "completed", 1_700_000_020_000)
	env.seedPresence(t, ctx, sA3, libA, 11, bookID, &h3, 1_700_000_021_000)

	withNew, err := env.service.BookVersions(ctx, bookID)
	if err != nil {
		t.Fatalf("with-new: %v", err)
	}
	if len(withNew) != len(after)+1 {
		t.Errorf("after genuine change, version count = %d, want %d", len(withNew), len(after)+1)
	}
}

// TestOverlapIgnoresNonCompletedSyncs asserts a running/failed sync with
// conflicting presence does not show up in overlap.
func TestOverlapIgnoresNonCompletedSyncs(t *testing.T) {
	t.Parallel()

	env := newOverlapTestEnv(t)
	ctx := context.Background()

	libA := env.seedLibrary(t, ctx, "noncomplete-A")
	libB := env.seedLibrary(t, ctx, "noncomplete-B")

	// Neither library has a completed sync yet; only a running and a failed.
	running := env.seedSyncLog(t, ctx, libA, "running", 1_700_000_000_000)
	failed := env.seedSyncLog(t, ctx, libB, "failed", 1_700_000_000_000)
	shared := env.seedBook(t, ctx, 1, "Shared but not yet completed")
	env.seedPresence(t, ctx, running, libA, 10, shared, nil, 1_700_000_001_000)
	env.seedPresence(t, ctx, failed, libB, 20, shared, nil, 1_700_000_002_000)

	got, err := env.service.ListOverlap(ctx)
	if err != nil {
		t.Fatalf("ListOverlap: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("overlap len = %d, want 0 (no completed sync should contribute)", len(got))
	}
}

// TestOverlapServiceContextCancelled asserts every read method on
// OverlapService propagates a cancelled context as a wrapped
// context.Canceled error. Each method routes through database/sql's
// QueryContext path, which is contract-bound to return ctx.Err() when the
// context is already done -- this test pins that behaviour at the service
// boundary so callers can rely on errors.Is(err, context.Canceled).
func TestOverlapServiceContextCancelled(t *testing.T) {
	t.Parallel()

	env := newOverlapTestEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := env.service.ListOverlap(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("ListOverlap err = %v, want wrapping context.Canceled", err)
	}
	if _, err := env.service.BookPresenceHistory(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("BookPresenceHistory err = %v, want wrapping context.Canceled", err)
	}
	if _, err := env.service.BookVersions(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("BookVersions err = %v, want wrapping context.Canceled", err)
	}
}
