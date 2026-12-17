// Package dialect declares a minimal database dialect abstraction used by
// internal/db to open connections against either SQLite or Postgres without
// scattering driver checks through service and repository code.
//
// Dialect implementations are registered explicitly by the caller (typically
// from a constructor or test setup) via Register. There is intentionally no
// init() registration: callers that need a dialect call NewSQLite() or
// NewPostgres() and pass the value where it is needed. Register exists for
// the small number of places (e.g. integration tests) that want to look up a
// dialect by string name.
package dialect

import (
	"errors"
	"fmt"
	"sync"
)

// NameSQLite is the canonical registry name returned by the SQLite
// dialect's Name method. Callers dispatching by dialect name should
// compare against this constant rather than a bare string literal.
const NameSQLite = "sqlite"

// NamePostgres is the canonical registry name returned by the Postgres
// dialect's Name method. Callers dispatching by dialect name should
// compare against this constant rather than a bare string literal.
const NamePostgres = "postgres"

// Dialect describes the surface a database back-end exposes to internal/db
// and the (future) repository layer. Methods are pure functions of their
// arguments; an implementation must not hold connection state.
type Dialect interface {
	// Name returns a stable identifier for the dialect, e.g. NameSQLite or
	// NamePostgres. Used as the registry key.
	Name() string

	// DriverName returns the database/sql driver name to pass to sql.Open.
	// SQLite uses "sqlite" (modernc.org/sqlite), Postgres uses "pgx"
	// (jackc/pgx/v5/stdlib).
	DriverName() string

	// Placeholder returns the placeholder for parameter index n (1-based).
	// SQLite returns "?" for every n; Postgres returns "$1", "$2", and so on.
	Placeholder(n int) string

	// RewritePlaceholders rewrites a query that uses "?" placeholders into
	// the dialect-appropriate form. For SQLite the implementation is the
	// identity function. For Postgres, "?" outside of single-quoted string
	// literals (including Postgres E'...' backslash-escaped strings and
	// dollar-quoted strings $tag$...$tag$), double-quoted identifiers, line
	// comments, and block comments is replaced with "$1", "$2", ... in
	// left-to-right order.
	//
	// Input MUST be standard SQL -- backtick-quoted and square-bracket-quoted
	// identifiers are not recognized and may corrupt embedded `?` characters.
	// Nested block comments are not a standard SQL feature and are not
	// recognized; the first `*/` ends a block comment.
	RewritePlaceholders(query string) string

	// QuoteIdentifier returns ident wrapped in dialect-appropriate quotes
	// with internal quotes escaped. Both SQLite and Postgres use standard
	// SQL double quotes with "" escaping.
	QuoteIdentifier(ident string) string

	// NowExpr returns a SQL expression that evaluates to the current time as
	// the integer number of milliseconds since the Unix epoch, matching the
	// shape baked into the existing schema_migrations.applied_at default.
	NowExpr() string

	// BooleanLiteral returns the dialect-appropriate literal for v. SQLite
	// stores booleans as integers ("1"/"0"); Postgres uses TRUE/FALSE.
	BooleanLiteral(v bool) string

	// SupportsSTRICT reports whether STRICT table declarations are honored.
	// True for SQLite, false for Postgres.
	SupportsSTRICT() bool

	// SupportsFTS5 reports whether the FTS5 full-text-search module is
	// available. True for SQLite (with default build flags), false for
	// Postgres.
	SupportsFTS5() bool

	// OnConflictDoNothing returns the dialect-appropriate
	// "ON CONFLICT ... DO NOTHING" fragment, given the conflict target as it
	// would appear in the SQL (e.g. " (col1, col2)" including the leading
	// space, or "" for a default catch-all). Both SQLite and Postgres
	// support this form.
	OnConflictDoNothing(conflictTarget string) string

	// OnConflictDoUpdate returns the dialect-appropriate
	// "ON CONFLICT ... DO UPDATE SET ..." fragment, given the conflict target
	// and the SET-list/tail exactly as they should appear in SQL. The
	// conflict target should include its leading space, e.g. " (col1, col2)".
	// Both SQLite and Postgres support this shared form for repository upserts.
	OnConflictDoUpdate(conflictTarget, updateClause string) string
}

// ErrUnknownDialect is returned by Get when name has not been registered.
var ErrUnknownDialect = errors.New("dialect: unknown name")

// ErrAlreadyRegistered is returned by Register when name has already been
// registered. Re-registration is rejected so the registry state is
// deterministic across tests and constructors. The registry is a single
// package-level map (no per-instance form); the bundled Dialect
// implementations are stateless value types, so callers that need to swap
// a dialect in tests must clear the registry via resetRegistryForTest
// (exposed to test code as ResetRegistryForTest in dialect_test.go) and
// re-register.
var ErrAlreadyRegistered = errors.New("dialect: already registered")

var (
	registryMu sync.RWMutex
	registry   = map[string]Dialect{}
)

// Register adds d to the package-level registry under d.Name(). It returns
// ErrAlreadyRegistered if a dialect with the same name has already been
// added. Register is safe to call from multiple goroutines.
//
// Register is deliberately separate from any init() function: dialects are
// registered by constructors (NewSQLite, NewPostgres) when the caller
// chooses to. This keeps the registry deterministic and avoids surprising
// driver-side effects from a stray blank import.
func Register(d Dialect) error {
	if d == nil {
		return errors.New("dialect: cannot register nil")
	}
	name := d.Name()
	if name == "" {
		return errors.New("dialect: cannot register dialect with empty name")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[name]; exists {
		return fmt.Errorf("%w: %q", ErrAlreadyRegistered, name)
	}
	registry[name] = d
	return nil
}

// Get returns the dialect registered under name, or ErrUnknownDialect if
// none has been registered. The returned dialect is safe for concurrent use.
func Get(name string) (Dialect, error) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	d, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownDialect, name)
	}
	return d, nil
}

// MustGet returns the dialect registered under name and panics if none has
// been registered. Intended for test helpers where the caller has already
// arranged for registration; production code paths should use Get and
// propagate the error.
func MustGet(name string) Dialect {
	d, err := Get(name)
	if err != nil {
		panic(err)
	}
	return d
}

// resetRegistryForTest empties the package-level registry. Exported only
// through the _test.go file via the access shim; production code has no
// legitimate reason to clear the registry.
func resetRegistryForTest() {
	registryMu.Lock()
	defer registryMu.Unlock()
	registry = map[string]Dialect{}
}
