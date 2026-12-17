package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// clearDatabaseEnv isolates DATA_DIR and DB_PATH and unsets every database
// selector so a test inherits nothing from the developer's shell.
func clearDatabaseEnv(t *testing.T) {
	t.Helper()
	isolateDataEnv(t)
	for _, key := range []string{"DB_DIALECT", "DATABASE_URL", "PGOPTIONS"} {
		t.Setenv(key, "")
	}
}

func TestLoadDatabaseDialectDefaultsToSQLite(t *testing.T) {
	clearDatabaseEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DBDialect != DBDialectSQLite {
		t.Errorf("DBDialect = %q, want %q", cfg.DBDialect, DBDialectSQLite)
	}
	if cfg.DatabaseURL != "" {
		t.Errorf("DatabaseURL = %q, want empty", cfg.DatabaseURL)
	}
}

func TestLoadDatabaseDialectPostgres(t *testing.T) {
	for _, dsn := range []string{
		"postgres://lit_ledger:secret@db.internal:5432/lit_ledger?sslmode=require",
		"host=db.internal dbname=lit_ledger user=lit_ledger sslmode=require",
	} {
		t.Run(dsn, func(t *testing.T) {
			clearDatabaseEnv(t)
			dbPath := filepath.Join(t.TempDir(), "unused", "lit-ledger.db")
			t.Setenv("DB_PATH", dbPath)
			t.Setenv("DB_DIALECT", " postgres ")
			t.Setenv("DATABASE_URL", "  "+dsn+"  ")

			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.DBDialect != DBDialectPostgres {
				t.Errorf("DBDialect = %q, want %q", cfg.DBDialect, DBDialectPostgres)
			}
			if cfg.DatabaseURL != dsn {
				t.Errorf("DatabaseURL = %q, want trimmed %q", cfg.DatabaseURL, dsn)
			}
			if _, err := os.Stat(filepath.Dir(dbPath)); !os.IsNotExist(err) {
				t.Errorf("Load() under Postgres created the SQLite DB_PATH directory (stat err = %v)", err)
			}
		})
	}
}

func TestLoadDatabaseDialectRejectsInvalidSettings(t *testing.T) {
	const secret = "hunter2"
	for _, tc := range []struct {
		name      string
		dialect   string
		url       string
		pgOptions string
		want      string
	}{
		{name: "unknown dialect", dialect: "mysql", want: `DB_DIALECT must be "sqlite" or "postgres"`},
		{name: "uppercase dialect", dialect: "POSTGRES", url: "postgres://db/lit", want: `DB_DIALECT must be "sqlite" or "postgres"`},
		{name: "postgres without url", dialect: "postgres", want: "DATABASE_URL is required when DB_DIALECT=postgres"},
		{name: "url without postgres dialect", url: "postgres://db/lit", want: "DATABASE_URL is set but DB_DIALECT is not postgres"},
		{name: "url with sqlite dialect", dialect: "sqlite", url: "postgres://db/lit", want: "DATABASE_URL is set but DB_DIALECT is not postgres"},
		{name: "url search_path", dialect: "postgres", url: "postgres://app:" + secret + "@db/lit?search_path=evil", want: "DATABASE_URL must not set options or search_path"},
		{name: "url mixed case options", dialect: "postgres", url: "postgres://app:" + secret + "@db/lit?Options=-c%20search_path%3Devil", want: "DATABASE_URL must not set options or search_path"},
		{name: "keyword uppercase search_path", dialect: "postgres", url: "host=db password=" + secret + " SEARCH_PATH=evil", want: "DATABASE_URL must not set options or search_path"},
		{name: "malformed url", dialect: "postgres", url: "postgres://app:" + secret + "@db/lit?sslmode=%", want: "parsing DATABASE_URL"},
		{name: "malformed keyword value", dialect: "postgres", url: "host=db password='" + secret, want: "parsing DATABASE_URL"},
		{name: "PGOPTIONS environment", dialect: "postgres", url: "postgres://db/lit", pgOptions: "-c search_path=evil", want: "PGOPTIONS must be unset when DB_DIALECT=postgres"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearDatabaseEnv(t)
			t.Setenv("DB_DIALECT", tc.dialect)
			t.Setenv("DATABASE_URL", tc.url)
			t.Setenv("PGOPTIONS", tc.pgOptions)

			_, err := Load()
			if err == nil {
				t.Fatalf("Load() error = nil, want %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load() error = %q, want it to contain %q", err, tc.want)
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("Load() error %q echoes the DATABASE_URL secret", err)
			}
		})
	}
}
