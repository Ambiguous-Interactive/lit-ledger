package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/db/dialect"
)

const repositoryContractTestDatabase = "lit_ledger_test"

// runRepositoryContract runs testFunc against a freshly-created store that is never shared or
// reused across tests/subtests (a fresh t.TempDir sqlite file, or a fresh uniquely-named Postgres
// schema dropped on cleanup). That invariant is what lets the per-repository contract tests insert
// non-contract decoy rows without cleanup — sharing/reusing a store would turn those into a
// UNIQUE-constraint footgun.
func runRepositoryContract(t *testing.T, slug string, testFunc func(t *testing.T, database *DB)) {
	t.Helper()

	t.Run("sqlite", func(t *testing.T) {
		database := newRepositoryContractSQLiteDB(t, slug)
		testFunc(t, database)
	})

	t.Run("postgres", func(t *testing.T) {
		dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
		if dsn == "" {
			t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run repository contract coverage")
		}

		database := newRepositoryContractPostgresDB(t, slug, dsn)
		testFunc(t, database)
	})
}

func newRepositoryContractSQLiteDB(t *testing.T, slug string) *DB {
	t.Helper()

	d := dialect.NewSQLite()
	database, err := NewDBWithDialect(d, filepath.Join(t.TempDir(), slug+"-contract.db"), 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(sqlite) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close(sqlite) returned error during cleanup: %v", err)
		}
	})

	if err := RunMigrationsWithDialect(context.Background(), database.Writer(), d); err != nil {
		t.Fatalf("RunMigrationsWithDialect(sqlite) returned error: %v", err)
	}
	return database
}

func newRepositoryContractPostgresDB(t *testing.T, slug, dsn string) *DB {
	t.Helper()

	d := dialect.NewPostgres()
	schemaName := newRepositoryContractPostgresSchema(t, d, slug, dsn)
	schemaDSN := repositoryContractPostgresDSNWithSearchPath(t, dsn, schemaName)

	database, err := NewDBWithDialect(d, schemaDSN, 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(postgres) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close(postgres) returned error during cleanup: %v", err)
		}
	})

	assertRepositoryContractPostgresIsolation(t, database, slug, schemaName)

	if err := RunMigrationsWithDialect(context.Background(), database.Writer(), d); err != nil {
		t.Fatalf("RunMigrationsWithDialect(postgres) returned error: %v", err)
	}
	return database
}

func newRepositoryContractPostgresSchema(t *testing.T, d dialect.Dialect, slug, dsn string) string {
	t.Helper()

	admin, err := sql.Open(d.DriverName(), dsn)
	if err != nil {
		t.Fatalf("opening Postgres repository contract admin connection: %v", err)
	}
	t.Cleanup(func() {
		if err := admin.Close(); err != nil {
			t.Errorf("Close(postgres repository contract admin) returned error during cleanup: %v", err)
		}
	})

	ctx := context.Background()
	var databaseName string
	if err := admin.QueryRowContext(ctx, "SELECT current_database()").Scan(&databaseName); err != nil {
		t.Fatalf("checking Postgres repository contract database ownership: %v", err)
	}
	if databaseName != repositoryContractTestDatabase {
		t.Fatalf(
			"refusing to run destructive Postgres repository contract against database %q; want explicitly test-owned database %q",
			databaseName,
			repositoryContractTestDatabase,
		)
	}

	schemaName := repositoryContractPostgresSchemaPrefix(slug) + strconv.FormatInt(int64(os.Getpid()), 36) + "_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	quotedSchema := d.QuoteIdentifier(schemaName)
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("creating isolated Postgres repository contract schema %q: %v", schemaName, err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE"); err != nil {
			t.Errorf("dropping isolated Postgres repository contract schema %q: %v", schemaName, err)
		}
	})

	return schemaName
}

func repositoryContractPostgresSchemaPrefix(slug string) string {
	return "lit_ledger_test_" + slug + "_"
}

func repositoryContractPostgresDSNWithSearchPath(t *testing.T, dsn, schemaName string) string {
	t.Helper()

	schemaDSN, err := repositoryContractPostgresDSNWithSearchPathValue(dsn, schemaName)
	if err != nil {
		t.Fatal(err)
	}
	return schemaDSN
}

func repositoryContractPostgresDSNWithSearchPathValue(dsn, schemaName string) (string, error) {
	trimmedDSN := strings.TrimSpace(dsn)
	if strings.HasPrefix(trimmedDSN, "postgres://") || strings.HasPrefix(trimmedDSN, "postgresql://") {
		parsed, err := url.Parse(trimmedDSN)
		if err != nil {
			return "", fmt.Errorf("Postgres repository contract DSN must be a valid Postgres URL: %w", err)
		}
		query, err := url.ParseQuery(parsed.RawQuery)
		if err != nil {
			return "", fmt.Errorf("Postgres repository contract DSN has invalid query string: %w", err)
		}
		// Postgres GUC names are case-insensitive and pgx forwards unknown query keys as startup RuntimeParams, so an exact-case map lookup is bypassable; the key is also whitespace-trimmed so padding cannot smuggle it past the guard.
		for key := range query {
			trimmedKey := strings.TrimSpace(key)
			if strings.EqualFold(trimmedKey, "options") || strings.EqualFold(trimmedKey, "search_path") {
				return "", errors.New("Postgres repository contract DSN must not set options or search_path; test adds isolated search_path itself")
			}
		}
		query.Set("options", "-c search_path="+schemaName)
		parsed.RawQuery = query.Encode()
		return parsed.String(), nil
	}

	hasForbiddenKey, err := repositoryContractPostgresKeywordValueDSNHasCallerSearchPath(trimmedDSN)
	if err != nil {
		return "", fmt.Errorf("Postgres repository contract DSN must be a valid Postgres URL or keyword/value string: %w", err)
	}
	if hasForbiddenKey {
		return "", errors.New("Postgres repository contract DSN must not set options or search_path; test adds isolated search_path itself")
	}
	return fmt.Sprintf("%s options='-c search_path=%s'", trimmedDSN, schemaName), nil
}

func repositoryContractPostgresKeywordValueDSNHasCallerSearchPath(dsn string) (bool, error) {
	// pgx's public parser also merges PG* environment and service-file values;
	// this guard needs to inspect only the caller-supplied DSN.
	for len(dsn) > 0 {
		dsn = strings.TrimLeft(dsn, " \t\n\r\v\f")
		if dsn == "" {
			return false, nil
		}

		eq := strings.IndexByte(dsn, '=')
		if eq < 0 {
			return false, errors.New("invalid keyword/value DSN: missing '='")
		}

		key := strings.Trim(dsn[:eq], " \t\n\r\v\f")
		if key == "" {
			return false, errors.New("invalid keyword/value DSN: empty key")
		}
		// Postgres GUC names are case-insensitive and pgx forwards unknown keys as startup RuntimeParams, so an exact-case compare is bypassable.
		if strings.EqualFold(key, "options") || strings.EqualFold(key, "search_path") {
			return true, nil
		}

		remainder := strings.TrimLeft(dsn[eq+1:], " \t\n\r\v\f")
		if remainder == "" {
			return false, nil
		}
		if remainder[0] == '\'' {
			next, err := consumeRepositoryContractPostgresQuotedKeywordValue(remainder)
			if err != nil {
				return false, err
			}
			dsn = next
			continue
		}
		next, err := consumeRepositoryContractPostgresUnquotedKeywordValue(remainder)
		if err != nil {
			return false, err
		}
		dsn = next
	}
	return false, nil
}

func consumeRepositoryContractPostgresQuotedKeywordValue(value string) (string, error) {
	for i := 1; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == '\'' {
			return value[i+1:], nil
		}
	}
	return "", errors.New("invalid keyword/value DSN: unterminated quoted value")
}

func consumeRepositoryContractPostgresUnquotedKeywordValue(value string) (string, error) {
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			if i == len(value) {
				return "", errors.New("invalid keyword/value DSN: trailing backslash")
			}
			continue
		}
		if isRepositoryContractPostgresKeywordValueSpace(value[i]) {
			return value[i+1:], nil
		}
	}
	return "", nil
}

func isRepositoryContractPostgresKeywordValueSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}

func assertRepositoryContractPostgresIsolation(t *testing.T, database *DB, slug, wantSchema string) {
	t.Helper()

	if database.Dialect().Name() != dialect.NamePostgres {
		return
	}

	var databaseName, currentSchema string
	if err := database.Writer().QueryRowContext(context.Background(), "SELECT current_database(), current_schema()").Scan(&databaseName, &currentSchema); err != nil {
		t.Fatalf("checking Postgres repository contract isolation: %v", err)
	}
	if databaseName != repositoryContractTestDatabase {
		t.Fatalf(
			"refusing to run Postgres repository contract in database %q; want explicitly test-owned database %q",
			databaseName,
			repositoryContractTestDatabase,
		)
	}
	if wantSchema != "" && currentSchema != wantSchema {
		t.Fatalf("Postgres repository contract connected to schema %q, want isolated test schema %q", currentSchema, wantSchema)
	}
	if wantSchema == "" && !strings.HasPrefix(currentSchema, repositoryContractPostgresSchemaPrefix(slug)) {
		t.Fatalf("refusing to run Postgres repository contract in non-test schema %q", currentSchema)
	}
}

func TestRepositoryContractPostgresDSNWithSearchPathGuard(t *testing.T) {
	const schemaName = "lit_ledger_test_repository_contract"

	t.Run("accepts URL DSN without caller search path controls", func(t *testing.T) {
		got, err := repositoryContractPostgresDSNWithSearchPathValue(
			"postgres://lit_ledger:secret@localhost:5432/lit_ledger_test?sslmode=disable",
			schemaName,
		)
		if err != nil {
			t.Fatalf("repositoryContractPostgresDSNWithSearchPathValue returned error: %v", err)
		}
		parsed, err := url.Parse(got)
		if err != nil {
			t.Fatalf("result is not a valid URL: %v", err)
		}
		if gotOptions := parsed.Query().Get("options"); gotOptions != "-c search_path="+schemaName {
			t.Fatalf("options query value = %q, want isolated search_path", gotOptions)
		}
	})

	t.Run("accepts keyword value DSN without caller search path controls", func(t *testing.T) {
		got, err := repositoryContractPostgresDSNWithSearchPathValue(
			"host = localhost dbname = 'lit_ledger_test' user = lit_ledger sslmode = disable",
			schemaName,
		)
		if err != nil {
			t.Fatalf("repositoryContractPostgresDSNWithSearchPathValue returned error: %v", err)
		}
		if !strings.HasSuffix(got, " options='-c search_path="+schemaName+"'") {
			t.Fatalf("keyword/value DSN = %q, want appended isolated search_path options", got)
		}
	})

	for _, tc := range []struct {
		name string
		dsn  string
	}{
		{
			name: "url empty options key",
			dsn:  "postgres://lit_ledger@localhost/lit_ledger_test?sslmode=disable&options=",
		},
		{
			name: "url duplicated options key with first value empty",
			dsn:  "postgres://lit_ledger@localhost/lit_ledger_test?options=&options=-c+search_path%3Dpublic",
		},
		{
			name: "url empty search_path key",
			dsn:  "postgres://lit_ledger@localhost/lit_ledger_test?search_path=",
		},
		{
			name: "url duplicated search_path key",
			dsn:  "postgres://lit_ledger@localhost/lit_ledger_test?search_path=&search_path=public",
		},
		{
			name: "keyword spaced options key",
			dsn:  "host=localhost dbname=lit_ledger_test options = '-c search_path=public'",
		},
		{
			name: "keyword empty quoted options key",
			dsn:  "host=localhost dbname=lit_ledger_test options = ''",
		},
		{
			name: "keyword spaced search_path key",
			dsn:  "host=localhost dbname=lit_ledger_test search_path = public",
		},
		{
			name: "keyword duplicated search_path key",
			dsn:  "host=localhost search_path = public search_path = private",
		},
		{
			name: "url mixed case options key",
			dsn:  "postgres://lit_ledger@localhost/lit_ledger_test?Options=-c+search_path%3Dpublic",
		},
		{
			name: "url uppercase search_path key",
			dsn:  "postgres://lit_ledger@localhost/lit_ledger_test?SEARCH_PATH=public",
		},
		{
			name: "url mixed case search_path key",
			dsn:  "postgres://lit_ledger@localhost/lit_ledger_test?Search_Path=public",
		},
		{
			name: "keyword uppercase options key",
			dsn:  "host=localhost dbname=lit_ledger_test OPTIONS='-c search_path=public'",
		},
		{
			name: "keyword mixed case search_path key",
			dsn:  "host=localhost Search_Path=public",
		},
		{
			name: "url whitespace-padded options key",
			dsn:  "postgres://lit_ledger@localhost/lit_ledger_test?options%20=public",
		},
	} {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			if got, err := repositoryContractPostgresDSNWithSearchPathValue(tc.dsn, schemaName); err == nil {
				t.Fatalf("repositoryContractPostgresDSNWithSearchPathValue returned DSN %q, want error", got)
			}
		})
	}

	t.Run("rejects invalid keyword value DSN before appending options", func(t *testing.T) {
		if got, err := repositoryContractPostgresDSNWithSearchPathValue("host=localhost password='unterminated", schemaName); err == nil {
			t.Fatalf("repositoryContractPostgresDSNWithSearchPathValue returned DSN %q, want error", got)
		}
	})

	t.Run("rejects invalid URL DSN before keyword fallback", func(t *testing.T) {
		if got, err := repositoryContractPostgresDSNWithSearchPathValue("postgres://lit_ledger@localhost/lit_ledger_test?options=%", schemaName); err == nil {
			t.Fatalf("repositoryContractPostgresDSNWithSearchPathValue returned DSN %q, want error", got)
		}
	})
}
