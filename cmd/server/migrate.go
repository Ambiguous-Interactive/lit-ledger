package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// databaseTarget returns the dialect and DSN that cfg selects: the SQLite
// file at DB_PATH, or the Postgres database at DATABASE_URL.
func databaseTarget(cfg *config.Config) (dialect.Dialect, string) {
	if cfg.DBDialect == config.DBDialectPostgres {
		return dialect.NewPostgres(), cfg.DatabaseURL
	}
	return dialect.NewSQLite(), cfg.DBPath
}

// openMigratedDatabase opens the database cfg selects and applies pending
// migrations, returning the names it applied.
func openMigratedDatabase(ctx context.Context, cfg *config.Config) (*db.DB, []string, error) {
	d, dsn := databaseTarget(cfg)
	database, err := db.NewDBWithDialect(d, dsn, cfg.DBReaders)
	if err != nil {
		return nil, nil, fmt.Errorf("opening %s database: %w", d.Name(), err)
	}
	applied, err := db.ApplyMigrationsWithDialect(ctx, database.Writer(), d)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("running %s migrations: %w", d.Name(), err), database.Close())
	}
	return database, applied, nil
}

// runMigrate is the one-shot `migrate` command for deploys: it applies
// pending migrations to the configured database and exits without serving.
// A second run against a current schema applies nothing.
func runMigrate(args []string, stdout io.Writer) error {
	if len(args) > 0 {
		return fmt.Errorf("migrate takes no arguments, got %q", args)
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, applied, err := openMigratedDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	opened := database.Dialect().Name()
	if err := database.Close(); err != nil {
		return fmt.Errorf("closing %s database: %w", opened, err)
	}
	if _, err := fmt.Fprintf(stdout, "migrate: %s schema is current; applied %d migrations\n", opened, len(applied)); err != nil {
		return fmt.Errorf("writing migrate summary: %w", err)
	}
	for _, name := range applied {
		if _, err := fmt.Fprintf(stdout, "migrate: applied %s\n", name); err != nil {
			return fmt.Errorf("writing migrate summary: %w", err)
		}
	}
	return nil
}
