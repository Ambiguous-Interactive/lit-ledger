package dialect

import "strings"

// sqliteDialect is the dialect baked into the rest of the lit-ledger
// codebase today: modernc.org/sqlite via database/sql driver "sqlite", "?"
// placeholders, STRICT tables, FTS5, unixepoch(), and integer booleans.
// Repository SQL is not yet routed through the dialect's helpers; this
// implementation exists so a single boundary can describe the runtime when
// Postgres support lands.
type sqliteDialect struct{}

// NewSQLite returns the SQLite dialect implementation. Calling NewSQLite
// does NOT register the dialect; callers that want registry-by-name access
// must additionally call Register.
func NewSQLite() Dialect {
	return sqliteDialect{}
}

// Name returns the stable identifier NameSQLite ("sqlite").
func (sqliteDialect) Name() string { return NameSQLite }

// DriverName returns "sqlite", matching the database/sql driver registered
// by modernc.org/sqlite and the value used by internal/db.driverName.
func (sqliteDialect) DriverName() string { return "sqlite" }

// Placeholder returns "?" for every positional index. SQLite numbers
// positional parameters by occurrence order and does not require an index
// in the placeholder syntax.
func (sqliteDialect) Placeholder(int) string { return "?" }

// RewritePlaceholders is the identity function: SQLite consumes "?"
// placeholders directly.
func (sqliteDialect) RewritePlaceholders(query string) string { return query }

// QuoteIdentifier wraps ident in standard SQL double quotes with internal
// double quotes doubled (""). SQLite also accepts backticks and square
// brackets, but the standard form is portable.
func (sqliteDialect) QuoteIdentifier(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// NowExpr returns "unixepoch() * 1000", matching the schema_migrations
// applied_at default and other SQLite-side defaults in this repository.
func (sqliteDialect) NowExpr() string { return "unixepoch() * 1000" }

// BooleanLiteral returns "1" for true and "0" for false. SQLite stores
// booleans as integers, so the integer literal is the canonical
// representation that round-trips through the type system.
func (sqliteDialect) BooleanLiteral(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// SupportsSTRICT reports true: SQLite 3.37+ honors STRICT table
// declarations, and the existing schema relies on them.
func (sqliteDialect) SupportsSTRICT() bool { return true }

// SupportsFTS5 reports true: modernc.org/sqlite is built with FTS5
// enabled and the existing schema uses fts5 virtual tables and MATCH.
func (sqliteDialect) SupportsFTS5() bool { return true }

// OnConflictDoNothing returns "ON CONFLICT<target> DO NOTHING". target
// is appended verbatim so callers control whitespace and the conflict
// target shape (column list, ON CONSTRAINT name, or empty).
func (sqliteDialect) OnConflictDoNothing(conflictTarget string) string {
	return "ON CONFLICT" + conflictTarget + " DO NOTHING"
}

// OnConflictDoUpdate returns "ON CONFLICT<target> DO UPDATE SET <clause>".
// target and clause are appended verbatim so callers control whitespace,
// assignment shape, and optional WHERE/RETURNING tails.
func (sqliteDialect) OnConflictDoUpdate(conflictTarget, updateClause string) string {
	return "ON CONFLICT" + conflictTarget + " DO UPDATE SET " + updateClause
}
