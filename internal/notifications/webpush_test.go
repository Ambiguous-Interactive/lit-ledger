package notifications

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	webpush "github.com/SherClockHolmes/webpush-go"
)

func newTestWebPushService(t *testing.T) (*WebPushService, *db.ConfigRepository) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "webpush-test.db")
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

	subRepo := db.NewPushSubscriptionRepository(database)
	configRepo := db.NewConfigRepository(database)

	return NewWebPushService(subRepo, configRepo), configRepo
}

func TestEnsureVAPIDKeysGeneratesAndReuses(t *testing.T) {
	t.Parallel()

	svc, _ := newTestWebPushService(t)
	ctx := context.Background()

	first, err := svc.EnsureVAPIDKeys(ctx)
	if err != nil {
		t.Fatalf("EnsureVAPIDKeys() first call returned unexpected error: %v", err)
	}
	if first.PublicKey == "" || first.PrivateKey == "" {
		t.Fatal("EnsureVAPIDKeys() returned empty key material")
	}

	second, err := svc.EnsureVAPIDKeys(ctx)
	if err != nil {
		t.Fatalf("EnsureVAPIDKeys() second call returned unexpected error: %v", err)
	}
	if first.PublicKey != second.PublicKey || first.PrivateKey != second.PrivateKey {
		t.Fatal("EnsureVAPIDKeys() should return persisted keys on repeated calls")
	}

	tests := []struct {
		name    string
		encoded string
		parse   func([]byte) error
	}{
		{
			name:    "public key",
			encoded: first.PublicKey,
			parse: func(decoded []byte) error {
				_, err := ecdh.P256().NewPublicKey(decoded)
				return err
			},
		},
		{
			name:    "private key",
			encoded: first.PrivateKey,
			parse: func(decoded []byte) error {
				_, err := ecdh.P256().NewPrivateKey(decoded)
				return err
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			decoded, err := base64.RawURLEncoding.DecodeString(tc.encoded)
			if err != nil {
				t.Fatalf("DecodeString() returned unexpected error: %v", err)
			}
			if err := tc.parse(decoded); err != nil {
				t.Fatalf("parsed key is not valid P-256 key material: %v", err)
			}
		})
	}
}

func TestEnsureVAPIDKeysReturnsStoredPair(t *testing.T) {
	t.Parallel()

	svc, configRepo := newTestWebPushService(t)
	ctx := context.Background()

	privateKey, publicKey, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("GenerateVAPIDKeys() returned unexpected error: %v", err)
	}

	if err := configRepo.Set(ctx, vapidPublicKeyConfig, publicKey); err != nil {
		t.Fatalf("Set(public key) returned unexpected error: %v", err)
	}
	if err := configRepo.Set(ctx, vapidPrivateKeyConfig, privateKey); err != nil {
		t.Fatalf("Set(private key) returned unexpected error: %v", err)
	}

	keys, err := svc.EnsureVAPIDKeys(ctx)
	if err != nil {
		t.Fatalf("EnsureVAPIDKeys() returned unexpected error: %v", err)
	}
	if keys.PublicKey != publicKey {
		t.Fatalf("PublicKey = %q, want stored %q", keys.PublicKey, publicKey)
	}
	if keys.PrivateKey != privateKey {
		t.Fatalf("PrivateKey = %q, want stored %q", keys.PrivateKey, privateKey)
	}
}
