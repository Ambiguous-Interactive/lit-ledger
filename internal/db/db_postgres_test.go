package db

import (
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// TestNewDBWithDialectPostgresEmptyDSN exercises the openPostgres error
// path for an empty DSN. The pgx driver rejects an empty connection
// string at sql.Open time (or, in some versions, at the first
// PingContext); either way NewDBWithDialect must return a non-nil error
// and must NOT leak an open *sql.DB.
//
// The test asserts the shape, not the exact error text: pgx's failure
// message varies by version, so it is enough that the wrapped error
// mentions the writer-open or writer-ping step.
func TestNewDBWithDialectPostgresEmptyDSN(t *testing.T) {
	t.Parallel()

	db, err := NewDBWithDialect(dialect.NewPostgres(), "", 4)
	if err == nil {
		if db != nil {
			_ = db.Close()
		}
		t.Fatal("NewDBWithDialect(postgres, \"\") returned nil error")
	}
	if db != nil {
		t.Fatal("NewDBWithDialect returned non-nil DB alongside error")
	}
	msg := err.Error()
	if !(strings.Contains(msg, "writer db") || strings.Contains(msg, "reader db")) {
		t.Fatalf("error %q does not name the writer/reader step", msg)
	}
}

// TestNewDBWithDialectPostgresUnresolvableHost exercises the bounded
// PingContext timeout in openPostgres. The host name is in the reserved
// `.invalid` TLD (RFC 6761) so DNS resolution is guaranteed to fail and
// the open must return a non-nil error within roughly
// postgresOpenTimeout. No live Postgres is required.
func TestNewDBWithDialectPostgresUnresolvableHost(t *testing.T) {
	t.Parallel()

	dsn := "postgres://nonexistent-host-that-does-not-resolve.invalid:5432/db"
	db, err := NewDBWithDialect(dialect.NewPostgres(), dsn, 4)
	if err == nil {
		if db != nil {
			_ = db.Close()
		}
		t.Fatal("NewDBWithDialect with unresolvable host returned nil error")
	}
	if db != nil {
		t.Fatal("NewDBWithDialect returned non-nil DB alongside error")
	}
	msg := err.Error()
	if !(strings.Contains(msg, "writer db") || strings.Contains(msg, "reader db")) {
		t.Fatalf("error %q does not name the writer/reader step", msg)
	}
}

// TestNewDBWithDialectUnknownDialectTypedError verifies that a dialect
// whose Name is neither dialect.NameSQLite nor dialect.NamePostgres is
// dispatched to a typed error (string-matched here because the error is
// fmt.Errorf-wrapped) and that no DB is returned.
func TestNewDBWithDialectUnknownDialectTypedError(t *testing.T) {
	t.Parallel()

	db, err := NewDBWithDialect(unsupportedDialectStub{}, "", 4)
	if err == nil {
		if db != nil {
			_ = db.Close()
		}
		t.Fatal("NewDBWithDialect(unsupported) returned nil error")
	}
	if db != nil {
		t.Fatal("NewDBWithDialect returned non-nil DB alongside error")
	}
	if !strings.Contains(err.Error(), "unsupported dialect") {
		t.Fatalf("error %q does not mention unsupported dialect", err.Error())
	}
}

// TestNewDBWithDialectNilDialect verifies the explicit nil-dialect guard.
func TestNewDBWithDialectNilDialect(t *testing.T) {
	t.Parallel()

	db, err := NewDBWithDialect(nil, "", 4)
	if err == nil {
		if db != nil {
			_ = db.Close()
		}
		t.Fatal("NewDBWithDialect(nil, ...) returned nil error")
	}
	if !strings.Contains(err.Error(), "dialect is nil") {
		t.Fatalf("error %q does not mention nil dialect", err.Error())
	}
	if db != nil {
		t.Fatal("NewDBWithDialect returned non-nil DB alongside error")
	}
}

// unsupportedDialectStub satisfies dialect.Dialect but reports a Name
// that does not match the dispatch table in NewDBWithDialect, so the
// "unsupported dialect" error path is exercised without registering
// anything.
type unsupportedDialectStub struct{}

func (unsupportedDialectStub) Name() string                             { return "oracle" }
func (unsupportedDialectStub) DriverName() string                       { return "oracle" }
func (unsupportedDialectStub) Placeholder(int) string                   { return "?" }
func (unsupportedDialectStub) RewritePlaceholders(q string) string      { return q }
func (unsupportedDialectStub) QuoteIdentifier(s string) string          { return s }
func (unsupportedDialectStub) NowExpr() string                          { return "" }
func (unsupportedDialectStub) BooleanLiteral(bool) string               { return "" }
func (unsupportedDialectStub) SupportsSTRICT() bool                     { return false }
func (unsupportedDialectStub) SupportsFTS5() bool                       { return false }
func (unsupportedDialectStub) OnConflictDoNothing(target string) string { return "" }
func (unsupportedDialectStub) OnConflictDoUpdate(target, clause string) string {
	return ""
}
