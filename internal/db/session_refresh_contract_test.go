package db

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	sessionRefreshContractSlug   = "session_refresh"
	sessionRefreshContractPrefix = "contract.session-refresh."
)

// TestSessionRefreshRepositoryContract exercises the rotation/reuse-detection
// repository surface added for session refresh: Rotate (guarded revoke +
// successor insert in one transaction), RevokeFamily (idempotent family
// collapse keyed on the family root via the indexable
// (lineage_id = root OR id = root) form), and GetByID.
func TestSessionRefreshRepositoryContract(t *testing.T) {
	runRepositoryContract(t, sessionRefreshContractSlug, func(t *testing.T, database *DB) {
		runSessionRefreshRepositoryContract(t, database)
	})
}

func runSessionRefreshRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)
	sessionRepo := NewSessionRepository(database)

	user := &models.User{
		DisplayName: "Session Refresh Contract User",
		Email:       sessionRefreshContractPrefix + "user@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("Create(user) returned error: %v", err)
	}

	t.Run("GetByID", func(t *testing.T) {
		if _, err := sessionRepo.GetByID(ctx, -1); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID(missing) error = %v, want ErrNotFound", err)
		}

		absolute := models.FromUnixMilli(1_900_000_000_000)
		session := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "getbyid-session"),
			UserID:            user.ID,
			ExpiresAt:         models.FromUnixMilli(1_800_000_000_000),
			AbsoluteExpiresAt: &absolute,
			UserAgent:         "session-refresh-getbyid-agent",
			IPAddress:         "203.0.113.40",
		}
		if _, err := sessionRepo.Create(ctx, session); err != nil {
			t.Fatalf("Create(getbyid session) returned error: %v", err)
		}

		got, err := sessionRepo.GetByID(ctx, session.ID)
		if err != nil {
			t.Fatalf("GetByID(session) returned error: %v", err)
		}
		assertSessionFields(t, got, session)
		if got.LineageID != nil {
			t.Fatalf("GetByID(session).LineageID = %v, want nil (self-root)", *got.LineageID)
		}
		assertUnixTimePtrEqual(t, "GetByID AbsoluteExpiresAt", got.AbsoluteExpiresAt, session.AbsoluteExpiresAt)
	})

	t.Run("Rotate", func(t *testing.T) {
		absolute := models.FromUnixMilli(1_900_000_000_000)
		current := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "rotate-current"),
			UserID:            user.ID,
			ExpiresAt:         models.FromUnixMilli(1_800_000_000_000),
			AbsoluteExpiresAt: &absolute,
			UserAgent:         "rotate-current-agent",
			IPAddress:         "203.0.113.41",
		}
		if _, err := sessionRepo.Create(ctx, current); err != nil {
			t.Fatalf("Create(rotate current) returned error: %v", err)
		}

		now := models.FromUnixMilli(1_700_000_900_000)
		cappedExpiry := models.FromUnixMilli(1_700_000_950_000)
		for _, invalidUserID := range []int64{0, -1} {
			invalidSuccessor := &models.Session{
				TokenHash:         mustSessionRefreshHash(t, fmt.Sprintf("rotate-invalid-user-%d", invalidUserID)),
				UserID:            invalidUserID,
				ExpiresAt:         cappedExpiry,
				LineageID:         &current.ID,
				AbsoluteExpiresAt: current.AbsoluteExpiresAt,
			}
			if _, err := sessionRepo.Rotate(ctx, current.ID, invalidSuccessor, now); err == nil {
				t.Fatalf("Rotate(successor userID=%d) returned nil error, want positive-userID guard failure", invalidUserID)
			}
			gotCurrent, err := sessionRepo.GetByID(ctx, current.ID)
			if err != nil {
				t.Fatalf("GetByID(current after invalid successor userID=%d) returned error: %v", invalidUserID, err)
			}
			if gotCurrent.RevokedAt != nil {
				t.Fatalf("Rotate(successor userID=%d) revoked current before userID guard: revokedAt=%v", invalidUserID, *gotCurrent.RevokedAt)
			}
			if _, err := sessionRepo.GetByTokenHash(ctx, invalidSuccessor.TokenHash); !errors.Is(err, ErrNotFound) {
				t.Fatalf("Rotate(successor userID=%d) inserted invalid successor: %v", invalidUserID, err)
			}
		}
		successor := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "rotate-successor"),
			UserID:            user.ID,
			ExpiresAt:         cappedExpiry,
			LineageID:         &current.ID, // current is a self-root => its own id is the family root
			AbsoluteExpiresAt: current.AbsoluteExpiresAt,
			UserAgent:         "rotate-successor-agent",
			IPAddress:         "203.0.113.42",
		}
		rotated, err := sessionRepo.Rotate(ctx, current.ID, successor, now)
		if err != nil {
			t.Fatalf("Rotate(current) returned error: %v", err)
		}
		if rotated.ID <= 0 || rotated.ID == current.ID {
			t.Fatalf("Rotate successor ID = %d, want a fresh positive id distinct from current %d", rotated.ID, current.ID)
		}

		// Old row is revoked at now.
		gotCurrent, err := sessionRepo.GetByID(ctx, current.ID)
		if err != nil {
			t.Fatalf("GetByID(rotated current) returned error: %v", err)
		}
		if gotCurrent.RevokedAt == nil {
			t.Fatal("rotated current RevokedAt = nil, want revoked")
		}
		assertUnixTimeEqual(t, "rotated current RevokedAt", *gotCurrent.RevokedAt, now)

		// Successor carries inherited absolute_expires_at, the family lineage
		// (= COALESCE(old.lineage_id, old.id) = current.ID), and the capped expiry.
		gotSuccessor, err := sessionRepo.GetByID(ctx, rotated.ID)
		if err != nil {
			t.Fatalf("GetByID(successor) returned error: %v", err)
		}
		if gotSuccessor.RevokedAt != nil {
			t.Fatalf("successor RevokedAt = %v, want nil (active)", *gotSuccessor.RevokedAt)
		}
		if gotSuccessor.LineageID == nil || *gotSuccessor.LineageID != current.ID {
			t.Fatalf("successor LineageID = %v, want %d", gotSuccessor.LineageID, current.ID)
		}
		assertUnixTimePtrEqual(t, "successor AbsoluteExpiresAt", gotSuccessor.AbsoluteExpiresAt, current.AbsoluteExpiresAt)
		assertUnixTimeEqual(t, "successor ExpiresAt", gotSuccessor.ExpiresAt, cappedExpiry)

		// Guarded-revoke race: rotating an already-revoked current returns
		// ErrNotFound and does NOT insert a successor.
		racingSuccessor := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "rotate-race-successor"),
			UserID:            user.ID,
			ExpiresAt:         cappedExpiry,
			LineageID:         &current.ID,
			AbsoluteExpiresAt: current.AbsoluteExpiresAt,
		}
		if _, err := sessionRepo.Rotate(ctx, current.ID, racingSuccessor, now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Rotate(already-revoked current) error = %v, want ErrNotFound", err)
		}
		if _, err := sessionRepo.GetByTokenHash(ctx, racingSuccessor.TokenHash); !errors.Is(err, ErrNotFound) {
			t.Fatalf("racing successor was inserted despite a lost rotation race: %v", err)
		}
	})

	t.Run("Rotate/concurrent", func(t *testing.T) {
		// Load-bearing concurrency proof for the guarded-revoke rotation: N
		// goroutines race to rotate the SAME active session S, each with a
		// distinct successor + distinct token hash. The guarded revoke
		// (WHERE id = ? AND revoked_at IS NULL) is the single source of truth
		// for rotation uniqueness, so EXACTLY ONE goroutine may win: it revokes
		// S in place and inserts its successor; every loser's guarded revoke
		// affects zero rows, returns ErrNotFound, and inserts NO successor.
		// Mirrors the redemption fan-out proof in identity_contract_test.go.
		absolute := models.FromUnixMilli(1_900_000_000_000)
		current := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "rotate-concurrent-current"),
			UserID:            user.ID,
			ExpiresAt:         models.FromUnixMilli(1_800_000_000_000),
			AbsoluteExpiresAt: &absolute, // S is a self-root => its own id is the family root.
			UserAgent:         "rotate-concurrent-current-agent",
			IPAddress:         "203.0.113.50",
		}
		if _, err := sessionRepo.Create(ctx, current); err != nil {
			t.Fatalf("Create(rotate-concurrent current) returned error: %v", err)
		}

		// Baseline so we can prove "exactly +1 session" holds across the fan-out:
		// the winner inserts one successor; losers insert nothing; S is
		// revoked-in-place, never deleted.
		baselineSessions := countTableRows(t, database, "sessions")

		const goroutines = 8

		now := models.FromUnixMilli(1_700_000_900_000)
		cappedExpiry := models.FromUnixMilli(1_700_000_950_000)

		// Pre-build each goroutine's successor (distinct canonical token hash)
		// on the caller goroutine: HashSessionToken is cheap but doing it inside
		// the worker would widen the window between revoke and insert without
		// improving the proof — the guarded UPDATE still serializes winners.
		successors := make([]*models.Session, goroutines)
		for i := 0; i < goroutines; i++ {
			successors[i] = &models.Session{
				TokenHash:         mustSessionRefreshHash(t, fmt.Sprintf("rotate-concurrent-successor-%d", i)),
				UserID:            user.ID,
				ExpiresAt:         cappedExpiry,
				LineageID:         &current.ID,
				AbsoluteExpiresAt: current.AbsoluteExpiresAt,
				UserAgent:         "rotate-concurrent-successor-agent",
				IPAddress:         "203.0.113.51",
			}
		}

		rotatedResults := make([]*models.Session, goroutines)
		errs := make([]error, goroutines)
		start := make(chan struct{})
		var mu sync.Mutex
		var wg sync.WaitGroup
		wg.Add(goroutines)
		for i := 0; i < goroutines; i++ {
			i := i
			go func() {
				defer wg.Done()
				<-start
				rotated, err := sessionRepo.Rotate(ctx, current.ID, successors[i], now)
				mu.Lock()
				rotatedResults[i] = rotated
				errs[i] = err
				mu.Unlock()
			}()
		}
		close(start)
		wg.Wait()

		successes := 0
		winnerIndex := -1
		for i, err := range errs {
			switch {
			case err == nil:
				successes++
				winnerIndex = i
			case errors.Is(err, ErrNotFound):
				// Expected loser path: lost the guarded-revoke race.
				if rotatedResults[i] != nil {
					t.Fatalf("losing rotation %d returned a non-nil successor %+v alongside ErrNotFound", i, rotatedResults[i])
				}
			default:
				t.Fatalf("rotation goroutine %d returned unexpected error: %v", i, err)
			}
		}
		if successes != 1 {
			t.Fatalf("concurrent rotation successes = %d, want exactly 1", successes)
		}
		if winnerIndex < 0 {
			t.Fatal("winnerIndex not recorded despite single success")
		}
		winner := rotatedResults[winnerIndex]
		if winner == nil || winner.ID <= 0 {
			t.Fatalf("winning rotation successor = %+v, want a non-nil successor with a positive id", winner)
		}

		// Net delta MUST be exactly +1 session: only the winner's successor is
		// inserted; loser transactions roll back, and S is revoked in place.
		afterSessions := countTableRows(t, database, "sessions")
		if afterSessions-baselineSessions != 1 {
			t.Fatalf("sessions delta = %d, want 1 (loser successors committed, or S deleted instead of revoked?)", afterSessions-baselineSessions)
		}

		// S is revoked exactly once, in place (not deleted), at now.
		gotCurrent, err := sessionRepo.GetByID(ctx, current.ID)
		if err != nil {
			t.Fatalf("GetByID(concurrently-rotated current) returned error: %v", err)
		}
		if gotCurrent.RevokedAt == nil {
			t.Fatal("concurrently-rotated current RevokedAt = nil, want revoked")
		}
		assertUnixTimeEqual(t, "concurrently-rotated current RevokedAt", *gotCurrent.RevokedAt, now)

		// The winning successor is the only fresh active row in the family.
		gotWinner, err := sessionRepo.GetByID(ctx, winner.ID)
		if err != nil {
			t.Fatalf("GetByID(winning successor) returned error: %v", err)
		}
		if gotWinner.RevokedAt != nil {
			t.Fatalf("winning successor RevokedAt = %v, want nil (active)", *gotWinner.RevokedAt)
		}
		if gotWinner.LineageID == nil || *gotWinner.LineageID != current.ID {
			t.Fatalf("winning successor LineageID = %v, want %d", gotWinner.LineageID, current.ID)
		}

		// Losers inserted nothing: none of their token hashes resolve to a row.
		for i, successor := range successors {
			if i == winnerIndex {
				continue
			}
			if _, err := sessionRepo.GetByTokenHash(ctx, successor.TokenHash); !errors.Is(err, ErrNotFound) {
				t.Fatalf("losing successor %d was inserted despite a lost rotation race: %v", i, err)
			}
		}
	})

	t.Run("RevokeFamily", func(t *testing.T) {
		// Build a family: a self-root + two successors that all share the
		// root via lineage_id, plus an unrelated single-session family.
		absolute := models.FromUnixMilli(1_900_000_000_000)
		root := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "family-root"),
			UserID:            user.ID,
			ExpiresAt:         models.FromUnixMilli(1_800_000_000_000),
			AbsoluteExpiresAt: &absolute,
		}
		if _, err := sessionRepo.Create(ctx, root); err != nil {
			t.Fatalf("Create(family root) returned error: %v", err)
		}
		memberA := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "family-member-a"),
			UserID:            user.ID,
			ExpiresAt:         models.FromUnixMilli(1_800_000_000_000),
			LineageID:         &root.ID,
			AbsoluteExpiresAt: &absolute,
		}
		memberB := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "family-member-b"),
			UserID:            user.ID,
			ExpiresAt:         models.FromUnixMilli(1_800_000_000_000),
			LineageID:         &root.ID,
			AbsoluteExpiresAt: &absolute,
		}
		for _, member := range []*models.Session{memberA, memberB} {
			if _, err := sessionRepo.Create(ctx, member); err != nil {
				t.Fatalf("Create(family member %q) returned error: %v", member.TokenHash, err)
			}
		}
		other := &models.Session{
			TokenHash:         mustSessionRefreshHash(t, "other-family-root"),
			UserID:            user.ID,
			ExpiresAt:         models.FromUnixMilli(1_800_000_000_000),
			AbsoluteExpiresAt: &absolute,
		}
		if _, err := sessionRepo.Create(ctx, other); err != nil {
			t.Fatalf("Create(other family) returned error: %v", err)
		}

		revokedAt := models.FromUnixMilli(1_700_000_910_000)
		affected, err := sessionRepo.RevokeFamily(ctx, root.ID, revokedAt)
		if err != nil {
			t.Fatalf("RevokeFamily(root) returned error: %v", err)
		}
		if affected != 3 {
			t.Fatalf("RevokeFamily(root) affected = %d, want 3 (root + 2 members)", affected)
		}
		for _, id := range []int64{root.ID, memberA.ID, memberB.ID} {
			got, err := sessionRepo.GetByID(ctx, id)
			if err != nil {
				t.Fatalf("GetByID(%d) returned error: %v", id, err)
			}
			if got.RevokedAt == nil {
				t.Fatalf("family member %d RevokedAt = nil, want revoked", id)
			}
		}

		// Other family is untouched.
		gotOther, err := sessionRepo.GetByID(ctx, other.ID)
		if err != nil {
			t.Fatalf("GetByID(other) returned error: %v", err)
		}
		if gotOther.RevokedAt != nil {
			t.Fatalf("unrelated family member RevokedAt = %v, want nil (untouched)", *gotOther.RevokedAt)
		}

		// Idempotent: a second RevokeFamily on a dead family affects 0 rows.
		secondAffected, err := sessionRepo.RevokeFamily(ctx, root.ID, revokedAt)
		if err != nil {
			t.Fatalf("RevokeFamily(dead family) returned error: %v", err)
		}
		if secondAffected != 0 {
			t.Fatalf("RevokeFamily(dead family) affected = %d, want 0 (idempotent)", secondAffected)
		}
	})
}

func mustSessionRefreshHash(t *testing.T, label string) string {
	t.Helper()
	tokenHash, err := models.HashSessionToken(sessionRefreshContractPrefix + label)
	if err != nil {
		t.Fatalf("HashSessionToken(%q) returned error: %v", label, err)
	}
	return tokenHash
}
