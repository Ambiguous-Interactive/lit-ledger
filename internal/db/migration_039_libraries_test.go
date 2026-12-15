package db

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const migration039Name = "039_libraries.sql"

func TestMigration039CreatesDefaultLibraryAndRehomesLegacyInvites(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	if err := createMigrationsTableWithDialect(ctx, writer, dialect.NewSQLite()); err != nil {
		t.Fatalf("createMigrationsTableWithDialect returned error: %v", err)
	}
	names, err := migrationNames(migrationFS, "migrations")
	if err != nil {
		t.Fatalf("migrationNames(sqlite) returned error: %v", err)
	}
	for _, name := range names {
		if name >= migration039Name {
			break
		}
		if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", name); err != nil {
			t.Fatalf("running migration %q returned error: %v", name, err)
		}
	}

	legacyHash, err := models.HashInvitationToken("migration-039-legacy-library-invite")
	if err != nil {
		t.Fatalf("HashInvitationToken(legacy): %v", err)
	}
	adminHash, err := models.HashInvitationToken("migration-039-admin-invite")
	if err != nil {
		t.Fatalf("HashInvitationToken(admin): %v", err)
	}
	if _, err := writer.ExecContext(ctx, `
		INSERT INTO invitations (label, library_scope, role, token_hash, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"Legacy Library Invite", "library:main", models.InvitationRoleReader,
		legacyHash, int64(4_102_444_800_000), int64(1), int64(1)); err != nil {
		t.Fatalf("seeding legacy library invitation: %v", err)
	}
	if _, err := writer.ExecContext(ctx, `
		INSERT INTO invitations (label, role, token_hash, expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		"Instance Admin Invite", models.InvitationRoleInstanceAdmin,
		adminHash, int64(4_102_444_800_000), int64(1), int64(1)); err != nil {
		t.Fatalf("seeding instance-admin invitation: %v", err)
	}

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration039Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration039Name, err)
	}

	var defaultName string
	if err := writer.QueryRowContext(ctx, `SELECT name FROM libraries WHERE id = 1`).Scan(&defaultName); err != nil {
		t.Fatalf("querying default library: %v", err)
	}
	if defaultName != "Default Library" {
		t.Fatalf("default library name = %q, want Default Library", defaultName)
	}
	var legacyScope string
	if err := writer.QueryRowContext(ctx, `SELECT library_scope FROM invitations WHERE token_hash = ?`, legacyHash).Scan(&legacyScope); err != nil {
		t.Fatalf("querying rewritten legacy invitation scope: %v", err)
	}
	if legacyScope != models.FormatLibraryScope(1) {
		t.Fatalf("legacy invitation library_scope = %q, want %q", legacyScope, models.FormatLibraryScope(1))
	}
	var adminScope sql.NullString
	if err := writer.QueryRowContext(ctx, `SELECT library_scope FROM invitations WHERE token_hash = ?`, adminHash).Scan(&adminScope); err != nil {
		t.Fatalf("querying admin invitation scope: %v", err)
	}
	if adminScope.Valid {
		t.Fatalf("instance-admin invitation library_scope = %v, want NULL", adminScope)
	}

	next := &models.Library{Name: "Post Migration Library"}
	if _, err := NewLibraryRepository(database).Create(ctx, next); err != nil {
		t.Fatalf("Create(post migration library) returned error: %v", err)
	}
	if next.ID <= 1 {
		t.Fatalf("post-migration library ID = %d, want > 1 after default library seed", next.ID)
	}
}
