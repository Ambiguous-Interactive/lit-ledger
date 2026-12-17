package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// DBDialectSQLite selects the embedded SQLite database at DB_PATH.
const DBDialectSQLite = dialect.NameSQLite

// DBDialectPostgres selects the Postgres database at DATABASE_URL.
const DBDialectPostgres = dialect.NamePostgres

// loadDatabaseConfig reads DB_DIALECT and DATABASE_URL. It fails closed:
// a DATABASE_URL without DB_DIALECT=postgres is an error rather than a silent
// fall back to SQLite on local disk, and errors never echo the connection
// string because it may carry a password.
func loadDatabaseConfig(cfg *Config) error {
	cfg.DBDialect = DBDialectSQLite
	if v := strings.TrimSpace(os.Getenv("DB_DIALECT")); v != "" {
		cfg.DBDialect = v
	}
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))

	switch cfg.DBDialect {
	case DBDialectSQLite:
		if databaseURL != "" {
			return errors.New("DATABASE_URL is set but DB_DIALECT is not postgres; set DB_DIALECT=postgres to use it")
		}
		return nil
	case DBDialectPostgres:
	default:
		return fmt.Errorf("DB_DIALECT must be %q or %q, got %q", DBDialectSQLite, DBDialectPostgres, cfg.DBDialect)
	}

	if databaseURL == "" {
		return errors.New("DATABASE_URL is required when DB_DIALECT=postgres")
	}
	overrides, err := dialect.PostgresDSNOverridesSearchPath(databaseURL)
	if err != nil {
		return fmt.Errorf("parsing DATABASE_URL: %w", err)
	}
	if overrides {
		return errors.New("DATABASE_URL must not set options or search_path; the server uses the database's default schema")
	}
	// pgx merges PGOPTIONS into the connection, which would bypass the check above.
	if strings.TrimSpace(os.Getenv("PGOPTIONS")) != "" {
		return errors.New("PGOPTIONS must be unset when DB_DIALECT=postgres; the server uses the database's default schema")
	}
	cfg.DatabaseURL = databaseURL
	return nil
}
