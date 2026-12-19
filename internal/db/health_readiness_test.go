package db

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

func TestPingReadinessAnswersOnLiveDatabase(t *testing.T) {
	database := newRepositoryContractSQLiteDB(t, "ping_readiness")
	if err := database.PingReadiness(context.Background()); err != nil {
		t.Fatalf("PingReadiness() on a live SQLite store returned error: %v", err)
	}
}

func TestPingReadinessFailsOnClosedDatabase(t *testing.T) {
	database := newRepositoryContractSQLiteDB(t, "ping_readiness_closed")
	if err := database.Close(); err != nil {
		t.Fatalf("Close() returned error: %v", err)
	}
	if err := database.PingReadiness(context.Background()); err == nil {
		t.Fatal("PingReadiness() on a closed store returned nil, want an error")
	}
}

func TestPingReadinessHonorsCancelledContext(t *testing.T) {
	database := newRepositoryContractSQLiteDB(t, "ping_readiness_cancelled")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := database.PingReadiness(ctx); err == nil {
		t.Fatal("PingReadiness() with a cancelled context returned nil, want an error")
	}
}

// TestPingReadinessPostgres runs the same probe against a real Postgres
// reader pool in CI's repository-contracts step; without the DSN it skips.
func TestPingReadinessPostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run readiness probe coverage")
	}
	d := dialect.NewPostgres()
	schemaName := newRepositoryContractPostgresSchema(t, d, "ping_readiness", dsn)
	schemaDSN := repositoryContractPostgresDSNWithSearchPath(t, dsn, schemaName)
	database, err := NewDBWithDialect(d, schemaDSN, 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(postgres) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close(postgres) returned error: %v", err)
		}
	})
	if err := RunMigrationsWithDialect(context.Background(), database.Writer(), d); err != nil {
		t.Fatalf("RunMigrationsWithDialect(postgres) returned error: %v", err)
	}
	if err := database.PingReadiness(context.Background()); err != nil {
		t.Fatalf("PingReadiness() on a live Postgres store returned error: %v", err)
	}
}
