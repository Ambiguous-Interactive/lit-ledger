package services

import (
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

func TestIdentityServiceOIDCEnabled(t *testing.T) {
	t.Parallel()

	svc := newTestIdentityService(t)
	if svc.OIDCEnabled() {
		t.Fatal("OIDCEnabled() = true before WithOIDC, want false")
	}

	database := newTestIdentityDB(t)
	svc = svc.WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		&fakeOIDCProvider{},
	)
	if !svc.OIDCEnabled() {
		t.Fatal("OIDCEnabled() = false after WithOIDC, want true")
	}
}
