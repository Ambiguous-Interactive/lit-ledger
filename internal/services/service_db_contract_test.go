package services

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

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/db/dialect"
)

const serviceDBContractTestDatabase = "lit_ledger_test"
const serviceDBContractSchemaPrefix = "lit_ledger_service_"

func TestServiceDBContractPostgresDSNWithSearchPathValue(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		dsn     string
		wantErr string
		assert  func(t *testing.T, got string)
	}{
		{
			name: "postgres URL receives isolated search_path option",
			dsn:  "postgres://lit_ledger:lit_ledger_test@localhost:5432/lit_ledger_test?sslmode=disable",
			assert: func(t *testing.T, got string) {
				t.Helper()
				parsed, err := url.Parse(got)
				if err != nil {
					t.Fatalf("url.Parse(%q) returned error: %v", got, err)
				}
				if options := parsed.Query().Get("options"); options != "-c search_path=service_schema" {
					t.Fatalf("options = %q, want isolated service_schema search_path", options)
				}
				if sslMode := parsed.Query().Get("sslmode"); sslMode != "disable" {
					t.Fatalf("sslmode = %q, want disable", sslMode)
				}
				config, err := pgconn.ParseConfig(got)
				if err != nil {
					t.Fatalf("parse DSN with pgx: %v", err)
				}
				if options := config.RuntimeParams["options"]; options != "-c search_path=service_schema" {
					t.Fatalf("pgx options = %q, want isolated service_schema search_path", options)
				}
			},
		},
		{
			name:    "postgres URL rejects caller options regardless of case",
			dsn:     "postgres://lit_ledger:lit_ledger_test@localhost:5432/lit_ledger_test?Options=-c+search_path%3Dpublic",
			wantErr: "must not set options or search_path",
		},
		{
			name:    "postgres URL rejects caller search_path",
			dsn:     "postgres://lit_ledger:lit_ledger_test@localhost:5432/lit_ledger_test?search_path=public",
			wantErr: "must not set options or search_path",
		},
		{
			name: "keyword DSN receives isolated search_path option",
			dsn:  "host=localhost port=5432 dbname=lit_ledger_test sslmode=disable",
			assert: func(t *testing.T, got string) {
				t.Helper()
				if !strings.Contains(got, " options='-c search_path=service_schema'") {
					t.Fatalf("keyword DSN %q does not append isolated search_path option", got)
				}
			},
		},
		{
			name:    "keyword DSN rejects caller options regardless of case",
			dsn:     "host=localhost Options='-c search_path=public' dbname=lit_ledger_test",
			wantErr: "must not set options or search_path",
		},
		{
			name:    "keyword DSN rejects caller search_path regardless of case",
			dsn:     "host=localhost SEARCH_PATH=public dbname=lit_ledger_test",
			wantErr: "must not set options or search_path",
		},
		{
			name:    "malformed keyword DSN fails closed",
			dsn:     "host localhost dbname=lit_ledger_test",
			wantErr: "must be a valid Postgres URL or keyword/value string",
		},
		{
			name:    "keyword DSN with empty trailing value fails closed",
			dsn:     "host=localhost dbname=",
			wantErr: "must be a valid Postgres URL or keyword/value string",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := serviceDBContractPostgresDSNWithSearchPathValue(tc.dsn, "service_schema")
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("serviceDBContractPostgresDSNWithSearchPathValue returned nil error, want %q", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("serviceDBContractPostgresDSNWithSearchPathValue returned error: %v", err)
			}
			tc.assert(t, got)
		})
	}
}

func TestServiceDBContractPostgresSchemaNameFitsIdentifierLimit(t *testing.T) {
	t.Parallel()

	got := serviceDBContractPostgresSchemaName(strings.Repeat("Mixed-Slug.", 20), 12345, 67890)
	if len(got) > 63 {
		t.Fatalf("schema name length = %d, want <= 63: %q", len(got), got)
	}
	if !strings.HasPrefix(got, serviceDBContractSchemaPrefix) {
		t.Fatalf("schema name %q does not start with %q", got, serviceDBContractSchemaPrefix)
	}
	if strings.ContainsAny(got, "-.") {
		t.Fatalf("schema name %q contains unsanitized slug characters", got)
	}
	if !strings.HasSuffix(got, "_9ix_1gdu") {
		t.Fatalf("schema name %q does not include deterministic pid/nanos suffix", got)
	}
}

// RunServiceDBContractForTest runs repository-backed service tests on both supported databases.
func RunServiceDBContractForTest(t *testing.T, slug string, testFunc func(t *testing.T, database *db.DB)) {
	t.Helper()
	runServiceDBContract(t, slug, testFunc)
}

func runServiceDBContract(t *testing.T, slug string, testFunc func(t *testing.T, database *db.DB)) {
	t.Helper()

	t.Run("sqlite", func(t *testing.T) {
		database := newServiceDBContractSQLiteDB(t, slug)
		testFunc(t, database)
	})

	t.Run("postgres", func(t *testing.T) {
		dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
		if dsn == "" {
			t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run service DB contract coverage")
		}

		database := newServiceDBContractPostgresDB(t, slug, dsn)
		testFunc(t, database)
	})
}

func newServiceDBContractSQLiteDB(t *testing.T, slug string) *db.DB {
	t.Helper()

	d := dialect.NewSQLite()
	database, err := db.NewDBWithDialect(d, filepath.Join(t.TempDir(), slug+"-service-contract.db"), 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(sqlite) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close(sqlite) returned error during cleanup: %v", err)
		}
	})

	if err := db.RunMigrationsWithDialect(context.Background(), database.Writer(), d); err != nil {
		t.Fatalf("RunMigrationsWithDialect(sqlite) returned error: %v", err)
	}
	return database
}

func newServiceDBContractPostgresDB(t *testing.T, slug, dsn string) *db.DB {
	t.Helper()

	d := dialect.NewPostgres()
	schemaName := serviceDBContractPostgresSchemaName(slug, os.Getpid(), time.Now().UnixNano())
	createServiceDBContractPostgresSchema(t, d, dsn, schemaName)
	schemaDSN := serviceDBContractPostgresDSNWithSearchPath(t, dsn, schemaName)

	database, err := db.NewDBWithDialect(d, schemaDSN, 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(postgres) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close(postgres) returned error during cleanup: %v", err)
		}
	})

	assertServiceDBContractPostgresIsolation(t, database, schemaName)
	if err := db.RunMigrationsWithDialect(context.Background(), database.Writer(), d); err != nil {
		t.Fatalf("RunMigrationsWithDialect(postgres) returned error: %v", err)
	}
	return database
}

func createServiceDBContractPostgresSchema(t *testing.T, d dialect.Dialect, dsn, schemaName string) {
	t.Helper()

	admin, err := sql.Open(d.DriverName(), dsn)
	if err != nil {
		t.Fatalf("opening Postgres service DB contract admin connection: %v", err)
	}
	t.Cleanup(func() {
		if err := admin.Close(); err != nil {
			t.Errorf("Close(postgres service DB contract admin) returned error during cleanup: %v", err)
		}
	})

	ctx := context.Background()
	var databaseName string
	if err := admin.QueryRowContext(ctx, "SELECT current_database()").Scan(&databaseName); err != nil {
		t.Fatalf("checking Postgres service DB contract database ownership: %v", err)
	}
	if databaseName != serviceDBContractTestDatabase {
		t.Fatalf(
			"refusing to run destructive Postgres service DB contract against database %q; want explicitly test-owned database %q",
			databaseName,
			serviceDBContractTestDatabase,
		)
	}

	quotedSchema := d.QuoteIdentifier(schemaName)
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("creating isolated Postgres service DB contract schema %q: %v", schemaName, err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE"); err != nil {
			t.Errorf("dropping isolated Postgres service DB contract schema %q: %v", schemaName, err)
		}
	})
}

func serviceDBContractPostgresSchemaName(slug string, pid int, nanos int64) string {
	slug = strings.ToLower(strings.TrimSpace(slug))
	slug = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return '_'
	}, slug)
	slug = strings.Trim(slug, "_")
	if slug == "" {
		slug = "contract"
	}

	suffix := "_" + strconv.FormatInt(int64(pid), 36) + "_" + strconv.FormatInt(nanos, 36)
	const postgresIdentifierLimit = 63
	budget := postgresIdentifierLimit - len(serviceDBContractSchemaPrefix) - len(suffix)
	if budget < 1 {
		budget = 1
	}
	if len(slug) > budget {
		slug = slug[:budget]
	}
	return serviceDBContractSchemaPrefix + slug + suffix
}

func serviceDBContractPostgresDSNWithSearchPath(t *testing.T, dsn, schemaName string) string {
	t.Helper()

	schemaDSN, err := serviceDBContractPostgresDSNWithSearchPathValue(dsn, schemaName)
	if err != nil {
		t.Fatal(err)
	}
	return schemaDSN
}

func serviceDBContractPostgresDSNWithSearchPathValue(dsn, schemaName string) (string, error) {
	trimmedDSN := strings.TrimSpace(dsn)
	if strings.HasPrefix(trimmedDSN, "postgres://") || strings.HasPrefix(trimmedDSN, "postgresql://") {
		parsed, err := url.Parse(trimmedDSN)
		if err != nil {
			return "", fmt.Errorf("Postgres service DB contract DSN must be a valid Postgres URL: %w", err)
		}
		query, err := url.ParseQuery(parsed.RawQuery)
		if err != nil {
			return "", fmt.Errorf("Postgres service DB contract DSN has invalid query string: %w", err)
		}
		for key := range query {
			trimmedKey := strings.TrimSpace(key)
			if strings.EqualFold(trimmedKey, "options") || strings.EqualFold(trimmedKey, "search_path") {
				return "", errors.New("Postgres service DB contract DSN must not set options or search_path; test adds isolated search_path itself")
			}
		}
		// libpq treats '+' as a literal. Encode only the added option so
		// existing parameters retain their caller-supplied encoding.
		parsed.RawQuery = strings.TrimRight(parsed.RawQuery, "&")
		if parsed.RawQuery != "" {
			parsed.RawQuery += "&"
		}
		parsed.RawQuery += "options=" + strings.ReplaceAll(url.QueryEscape("-c search_path="+schemaName), "+", "%20")
		return parsed.String(), nil
	}

	hasForbiddenKey, err := serviceDBContractKeywordDSNHasSearchPath(trimmedDSN)
	if err != nil {
		return "", fmt.Errorf("Postgres service DB contract DSN must be a valid Postgres URL or keyword/value string: %w", err)
	}
	if hasForbiddenKey {
		return "", errors.New("Postgres service DB contract DSN must not set options or search_path; test adds isolated search_path itself")
	}
	return fmt.Sprintf("%s options='-c search_path=%s'", trimmedDSN, schemaName), nil
}

func serviceDBContractKeywordDSNHasSearchPath(dsn string) (bool, error) {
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
		if strings.ContainsAny(key, " \t\n\r\v\f") {
			return false, errors.New("invalid keyword/value DSN: keyword contains whitespace")
		}
		if strings.EqualFold(strings.TrimSpace(key), "options") || strings.EqualFold(strings.TrimSpace(key), "search_path") {
			return true, nil
		}

		remainder := strings.TrimLeft(dsn[eq+1:], " \t\n\r\v\f")
		if remainder == "" {
			return false, errors.New("invalid keyword/value DSN: empty value")
		}
		if remainder[0] == '\'' {
			next, err := consumeServiceDBContractQuotedKeywordValue(remainder)
			if err != nil {
				return false, err
			}
			dsn = next
			continue
		}
		next, err := consumeServiceDBContractUnquotedKeywordValue(remainder)
		if err != nil {
			return false, err
		}
		dsn = next
	}
	return false, nil
}

func consumeServiceDBContractQuotedKeywordValue(value string) (string, error) {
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

func consumeServiceDBContractUnquotedKeywordValue(value string) (string, error) {
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			if i == len(value) {
				return "", errors.New("invalid keyword/value DSN: trailing backslash")
			}
			continue
		}
		if isServiceDBContractKeywordValueSpace(value[i]) {
			return value[i+1:], nil
		}
	}
	return "", nil
}

func isServiceDBContractKeywordValueSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}

func assertServiceDBContractPostgresIsolation(t *testing.T, database *db.DB, wantSchema string) {
	t.Helper()

	var databaseName, currentSchema string
	if err := database.Writer().QueryRowContext(context.Background(), "SELECT current_database(), current_schema()").Scan(&databaseName, &currentSchema); err != nil {
		t.Fatalf("checking Postgres service DB contract isolation: %v", err)
	}
	if databaseName != serviceDBContractTestDatabase {
		t.Fatalf("Postgres service DB contract database = %q, want %q", databaseName, serviceDBContractTestDatabase)
	}
	if currentSchema != wantSchema {
		t.Fatalf("Postgres service DB contract current_schema = %q, want %q", currentSchema, wantSchema)
	}
}
