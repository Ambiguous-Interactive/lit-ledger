package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"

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

	schemaName, truncated := repositoryContractPostgresSchemaName(slug, os.Getpid(), time.Now().UnixNano())
	if truncated {
		t.Logf(
			"Postgres repository contract slug %q truncated to fit schema name %q within %d bytes (len=%d); uniqueness suffix preserved",
			slug,
			schemaName,
			postgresMaxIdentifierBytes,
			len(schemaName),
		)
	}
	quotedSchema := d.QuoteIdentifier(schemaName)
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("creating isolated Postgres repository contract schema %q (len=%d bytes): %v", schemaName, len(schemaName), err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE"); err != nil {
			t.Errorf("dropping isolated Postgres repository contract schema %q: %v", schemaName, err)
		}
	})

	return schemaName
}

// postgresMaxIdentifierBytes is the maximum byte length of a Postgres
// identifier. Postgres truncates any identifier longer than NAMEDATALEN-1
// (63 with the default NAMEDATALEN of 64) to that many bytes, emitting only a
// NOTICE rather than an error. A CREATE SCHEMA with an over-long name therefore
// succeeds against a silently shortened name, so current_schema() reports the
// truncated form while a caller comparing against the full name sees a
// mismatch. SQLite has no such limit, so an over-long name diverges across
// dialects. The schema-name builder and the migration identifier-length guard
// share this single source of truth.
const postgresMaxIdentifierBytes = 63

// repositoryContractPostgresSchemaName builds the isolated Postgres schema name
// for a repository contract run from slug, the OS process id, and a nanosecond
// timestamp. It guarantees the result is at most postgresMaxIdentifierBytes
// long so Postgres never silently truncates it (which would desync the created
// name from the asserted name and the search_path). The fixed safety prefix
// repositoryContractTestSchemaPrefix and the full uniqueness suffix
// ("_" + base36(pid) + "_" + base36(nanos)) are always preserved; only the
// human-readable slug is shortened, on a byte boundary that never splits a
// multibyte rune. The boolean reports whether the slug was truncated.
//
// Collision-proofing: when (and only when) the slug must be truncated, a short
// deterministic base36 FNV-32a hash of the FULL slug is woven in as
// "_" + base36(fnv32a(slug)) between the (shortened) slug and the suffix, so two
// distinct full slugs sharing a truncated prefix can never produce the same name
// even with identical pid+nanos. The hash segment is counted against the byte
// budget, so the result still fits within postgresMaxIdentifierBytes. (Real
// contract slugs are <= repositoryContractPostgresMaxSlugBytes and never
// truncate, so this path is defensive — but it closes the latent hole.) The
// function is pure: identical inputs always yield the identical name.
func repositoryContractPostgresSchemaName(slug string, pid int, nanos int64) (string, bool) {
	// Strip any leading '-' so a (theoretical) negative pid still yields a valid
	// Postgres identifier; real os.Getpid() values are positive, and nanos is
	// always positive (time.Now().UnixNano()).
	pidToken := strings.TrimPrefix(strconv.FormatInt(int64(pid), 36), "-")
	suffix := "_" + pidToken + "_" + strconv.FormatInt(nanos, 36)
	budget := postgresMaxIdentifierBytes - len(repositoryContractTestSchemaPrefix) - len(suffix)
	if budget < 0 {
		budget = 0
	}

	if len(slug) <= budget {
		return repositoryContractTestSchemaPrefix + slug + suffix, false
	}

	hashSegment := "_" + repositoryContractSlugHash(slug)
	budget -= len(hashSegment)
	if budget < 0 {
		budget = 0
	}
	truncatedSlug, _ := truncateUTF8Bytes(slug, budget)
	return repositoryContractTestSchemaPrefix + truncatedSlug + hashSegment + suffix, true
}

// repositoryContractSlugHash returns a short lowercase base36 FNV-32a digest of
// slug, used to keep truncated schema names collision-proof. base36 of a uint32
// is at most 7 bytes ("1z141z3").
func repositoryContractSlugHash(slug string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(slug)) // hash.Hash.Write never returns an error
	return strconv.FormatUint(uint64(h.Sum32()), 36)
}

// repositoryContractTestSchemaPrefix is the stable, test-owned prefix every
// isolated repository contract schema carries. The isolation assertion's
// HasPrefix fallback and the destructive DROP guard rely on recognising it.
const repositoryContractTestSchemaPrefix = "lit_ledger_test_"

// truncateUTF8Bytes returns the longest prefix of s whose UTF-8 encoding is at
// most maxBytes long without splitting a multibyte rune, and whether any bytes
// were dropped.
func truncateUTF8Bytes(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// repositoryContractPostgresSchemaPrefix returns the recognizable prefix every
// isolated repository contract schema for slug carries, used by the isolation
// assertion's HasPrefix fallback and the destructive DROP guard. The result is
// guaranteed to be a true prefix of any name repositoryContractPostgresSchemaName
// produces for slug: when slug fits in any name unchanged it includes the full
// "<prefix><slug>_"; when slug would be truncated (its cut point depends on the
// variable uniqueness suffix) it falls back to the stable test-owned prefix
// alone, which still proves test ownership.
func repositoryContractPostgresSchemaPrefix(slug string) string {
	// repositoryContractPostgresMaxSlugBytes is the largest slug that can never
	// be truncated: it leaves room for the longest possible uniqueness suffix
	// ("_" + base36(maxint) + "_" + base36(maxint)).
	if len(slug) <= repositoryContractPostgresMaxSlugBytes {
		return repositoryContractTestSchemaPrefix + slug + "_"
	}
	return repositoryContractTestSchemaPrefix
}

// repositoryContractPostgresMaxSlugBytes is the slug byte length below which
// repositoryContractPostgresSchemaName never truncates, regardless of pid or
// nanos. A base36-encoded int64 is at most 13 bytes, so the worst-case
// uniqueness suffix is "_" + 13 + "_" + 13 = 28 bytes.
const repositoryContractPostgresMaxSlugBytes = postgresMaxIdentifierBytes - len(repositoryContractTestSchemaPrefix) - (1 + 13 + 1 + 13)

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
		// libpq treats '+' as a literal. Encode only the added option so
		// existing parameters retain their caller-supplied encoding.
		parsed.RawQuery = strings.TrimRight(parsed.RawQuery, "&")
		if parsed.RawQuery != "" {
			parsed.RawQuery += "&"
		}
		parsed.RawQuery += "options=" + strings.ReplaceAll(url.QueryEscape("-c search_path="+schemaName), "+", "%20")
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
		t.Fatalf(
			"Postgres repository contract connected to schema %q (len=%d bytes), want isolated test schema %q (len=%d bytes); a length of %d means Postgres silently truncated an over-long identifier (max %d bytes)",
			currentSchema,
			len(currentSchema),
			wantSchema,
			len(wantSchema),
			postgresMaxIdentifierBytes,
			postgresMaxIdentifierBytes,
		)
	}
	if wantSchema == "" && !strings.HasPrefix(currentSchema, repositoryContractPostgresSchemaPrefix(slug)) {
		t.Fatalf("refusing to run Postgres repository contract in non-test schema %q", currentSchema)
	}
}

func TestRepositoryContractPostgresDSNWithSearchPathGuard(t *testing.T) {
	const schemaName = "lit_ledger_test_repository_contract"

	t.Run("accepts URL DSN without caller search path controls", func(t *testing.T) {
		got, err := repositoryContractPostgresDSNWithSearchPathValue(
			"postgres://lit_ledger:secret@localhost:5432/lit_ledger_test?sslmode=disable&application_name=repo+contract%2Btest",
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
		config, err := pgconn.ParseConfig(got)
		if err != nil {
			t.Fatalf("parse DSN with pgx: %v", err)
		}
		if gotOptions := config.RuntimeParams["options"]; gotOptions != "-c search_path="+schemaName {
			t.Fatalf("pgx options = %q, want isolated search_path", gotOptions)
		}
		if appName := config.RuntimeParams["application_name"]; appName != "repo+contract+test" {
			t.Fatalf("application name = %q, want caller's literal plus characters", appName)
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
