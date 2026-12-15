package db

import (
	"context"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestOIDCAuthStateRepositoryUsesInjectedClock(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestDBWithMigrations(t)
	now := models.FromUnixMilli(1_700_000_000_000)
	repo := NewOIDCAuthStateRepositoryWithClock(database, func() models.UnixTime {
		return now
	})

	state := &models.OIDCAuthState{
		StateHash:    mustOIDCStateHash(t, "state"),
		NonceHash:    mustOIDCStateHash(t, "nonce"),
		CodeVerifier: "verifier",
		RedirectURI:  "https://app.example.test/auth/callback",
		ExpiresAt:    models.FromUnixMilli(1_700_000_600_000),
	}
	if _, err := repo.Create(ctx, state); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if state.CreatedAt != now || state.UpdatedAt != now {
		t.Fatalf("created timestamps = (%v, %v), want injected %v", state.CreatedAt, state.UpdatedAt, now)
	}
	proofHash, err := models.HashOIDCNativeHandoffVerifier("unrelated-proof")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetWithNativeHandoffVerifierHash(ctx, state.StateHash, proofHash); err != ErrNotFound {
		t.Fatalf("reading a legacy state with a proof matched an unbound row: %v", err)
	}
	if _, err := repo.ConsumeWithNativeHandoffVerifierHash(ctx, state.StateHash, proofHash); err != ErrNotFound {
		t.Fatalf("consuming a legacy state with a proof matched an unbound row: %v", err)
	}

	// Advance the injected clock but keep it before expires_at so Consume's
	// `expires_at > now` predicate (which reads the injected clock) still
	// matches. Consume DELETEs the row on consume, so it returns verifier
	// material from the deleted row and a second Consume finds nothing.
	now = models.FromUnixMilli(1_700_000_060_000)
	consumed, err := repo.Consume(ctx, state.StateHash)
	if err != nil {
		t.Fatalf("Consume returned error: %v", err)
	}
	if consumed.CodeVerifier != state.CodeVerifier || consumed.NonceHash != state.NonceHash {
		t.Fatalf("consumed state = %+v, want verifier/nonce round-trip", consumed)
	}

	var rowCount int
	//#nosec G701 -- constant SQL; state_hash is bound as a parameter
	if err := database.Reader().QueryRowContext(ctx,
		database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM oidc_auth_states WHERE state_hash = ?"),
		state.StateHash).Scan(&rowCount); err != nil {
		t.Fatalf("counting oidc_auth_states after Consume returned error: %v", err)
	}
	if rowCount != 0 {
		t.Fatalf("oidc_auth_states rows after Consume = %d, want 0 (deleted on consume)", rowCount)
	}

	if _, err := repo.Consume(ctx, state.StateHash); err != ErrNotFound {
		t.Fatalf("second Consume error = %v, want ErrNotFound", err)
	}
}

func TestOIDCAuthStateRepositoryNativeHandoffVerifierGuardsConsume(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewOIDCAuthStateRepository(database)
	ctx := context.Background()

	stateHash, err := models.HashOIDCState("native-state")
	if err != nil {
		t.Fatalf("HashOIDCState(state): %v", err)
	}
	nonceHash, err := models.HashOIDCState("native-nonce")
	if err != nil {
		t.Fatalf("HashOIDCState(nonce): %v", err)
	}
	verifierHash, err := models.HashOIDCNativeHandoffVerifier("native-verifier")
	if err != nil {
		t.Fatalf("HashOIDCNativeHandoffVerifier: %v", err)
	}
	wrongVerifierHash, err := models.HashOIDCNativeHandoffVerifier("wrong-verifier")
	if err != nil {
		t.Fatalf("HashOIDCNativeHandoffVerifier(wrong): %v", err)
	}
	state := &models.OIDCAuthState{
		StateHash:                 stateHash,
		NonceHash:                 nonceHash,
		CodeVerifier:              "pkce-verifier",
		RedirectURI:               "litledger:///auth/callback",
		NativeHandoffVerifierHash: verifierHash,
		ExpiresAt:                 models.FromUnixMilli(4_102_444_800_000),
	}
	if _, err := repo.Create(ctx, state); err != nil {
		t.Fatalf("Create(native state): %v", err)
	}
	if _, err := repo.ConsumeWithNativeHandoffVerifierHash(ctx, stateHash, wrongVerifierHash); err != ErrNotFound {
		t.Fatalf("ConsumeWithNativeHandoffVerifierHash(wrong) error = %v, want ErrNotFound", err)
	}
	consumed, err := repo.ConsumeWithNativeHandoffVerifierHash(ctx, stateHash, verifierHash)
	if err != nil {
		t.Fatalf("ConsumeWithNativeHandoffVerifierHash(correct): %v", err)
	}
	if consumed.NativeHandoffVerifierHash != verifierHash {
		t.Fatalf("NativeHandoffVerifierHash = %q, want %q", consumed.NativeHandoffVerifierHash, verifierHash)
	}
	if _, err := repo.ConsumeWithNativeHandoffVerifierHash(ctx, stateHash, verifierHash); err != ErrNotFound {
		t.Fatalf("ConsumeWithNativeHandoffVerifierHash(replay) error = %v, want ErrNotFound", err)
	}
}

func TestOIDCAuthStateDeleteOnConsumeSchemaHasNoConsumedMarker(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestDBWithMigrations(t)

	var consumedColumnCount int
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pragma_table_info('oidc_auth_states') WHERE name = 'consumed_at'`,
	).Scan(&consumedColumnCount); err != nil {
		t.Fatalf("checking oidc_auth_states consumed_at column: %v", err)
	}
	if consumedColumnCount != 0 {
		t.Fatalf("oidc_auth_states consumed_at columns = %d, want 0 (state rows are deleted on consume)", consumedColumnCount)
	}

	var consumedIndexCount int
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_oidc_auth_states_consumed_at'`,
	).Scan(&consumedIndexCount); err != nil {
		t.Fatalf("checking oidc_auth_states consumed_at index: %v", err)
	}
	if consumedIndexCount != 0 {
		t.Fatalf("oidc_auth_states consumed_at indexes = %d, want 0 (state rows are deleted on consume)", consumedIndexCount)
	}
}

func TestOIDCAuthStateMigrationsDoNotPersistConsumedMarker(t *testing.T) {
	t.Parallel()

	for _, path := range []string{
		"migrations/028_oidc_auth_states.sql",
		"migrations/postgres/030_oidc_auth_states.sql",
	} {
		path := path
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			content, err := migrationFS.ReadFile(path)
			if err != nil {
				t.Fatalf("reading migration %s: %v", path, err)
			}
			sql := string(content)
			for _, forbidden := range []string{
				"consumed_at",
				"idx_oidc_auth_states_consumed_at",
			} {
				if strings.Contains(sql, forbidden) {
					t.Fatalf("%s contains %q, but OIDC auth states delete rows on consume instead of keeping a consumed marker", path, forbidden)
				}
			}
		})
	}
}

func mustOIDCStateHash(t *testing.T, raw string) string {
	t.Helper()

	hash, err := models.HashOIDCState(raw)
	if err != nil {
		t.Fatalf("HashOIDCState(%q): %v", raw, err)
	}
	return hash
}
