package dialect

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"pgregory.net/rapid"
)

// ResetRegistryForTest is exposed to the test file so each subtest gets a
// clean registry without exporting the helper from the production package.
func ResetRegistryForTest() { resetRegistryForTest() }

func TestSQLiteDialect(t *testing.T) {
	t.Parallel()
	d := NewSQLite()

	t.Run("Name", func(t *testing.T) {
		if got := d.Name(); got != "sqlite" {
			t.Fatalf("Name() = %q, want %q", got, "sqlite")
		}
	})

	t.Run("DriverName", func(t *testing.T) {
		if got := d.DriverName(); got != "sqlite" {
			t.Fatalf("DriverName() = %q, want %q", got, "sqlite")
		}
	})

	t.Run("Placeholder", func(t *testing.T) {
		for _, n := range []int{1, 2, 17, 100} {
			if got := d.Placeholder(n); got != "?" {
				t.Fatalf("Placeholder(%d) = %q, want %q", n, got, "?")
			}
		}
	})

	t.Run("RewritePlaceholdersIsIdentity", func(t *testing.T) {
		cases := []string{
			"",
			"SELECT 1",
			"SELECT ? FROM t WHERE c = ?",
			"INSERT INTO t (a, b) VALUES (?, ?)",
			"SELECT '?' /* ? */ -- ?\n FROM t WHERE c = ?",
		}
		for _, q := range cases {
			if got := d.RewritePlaceholders(q); got != q {
				t.Fatalf("RewritePlaceholders(%q) = %q, want identity", q, got)
			}
		}
	})

	t.Run("QuoteIdentifier", func(t *testing.T) {
		cases := []struct{ in, want string }{
			{"id", `"id"`},
			{"books", `"books"`},
			{`weird"name`, `"weird""name"`},
		}
		for _, c := range cases {
			if got := d.QuoteIdentifier(c.in); got != c.want {
				t.Fatalf("QuoteIdentifier(%q) = %q, want %q", c.in, got, c.want)
			}
		}
	})

	t.Run("NowExpr", func(t *testing.T) {
		if got := d.NowExpr(); got != "unixepoch() * 1000" {
			t.Fatalf("NowExpr() = %q", got)
		}
	})

	t.Run("BooleanLiteral", func(t *testing.T) {
		if got := d.BooleanLiteral(true); got != "1" {
			t.Fatalf("BooleanLiteral(true) = %q, want %q", got, "1")
		}
		if got := d.BooleanLiteral(false); got != "0" {
			t.Fatalf("BooleanLiteral(false) = %q, want %q", got, "0")
		}
	})

	t.Run("Supports", func(t *testing.T) {
		if !d.SupportsSTRICT() {
			t.Fatal("SupportsSTRICT() = false, want true")
		}
		if !d.SupportsFTS5() {
			t.Fatal("SupportsFTS5() = false, want true")
		}
	})

	t.Run("OnConflictDoNothing", func(t *testing.T) {
		cases := []struct{ target, want string }{
			{"", "ON CONFLICT DO NOTHING"},
			{" (id)", "ON CONFLICT (id) DO NOTHING"},
			{" (a, b)", "ON CONFLICT (a, b) DO NOTHING"},
		}
		for _, c := range cases {
			if got := d.OnConflictDoNothing(c.target); got != c.want {
				t.Fatalf("OnConflictDoNothing(%q) = %q, want %q", c.target, got, c.want)
			}
		}
	})

	t.Run("OnConflictDoUpdate", func(t *testing.T) {
		cases := []struct{ target, updateClause, want string }{
			{" (id)", "name = excluded.name", "ON CONFLICT (id) DO UPDATE SET name = excluded.name"},
			{" (a, b)", "a = excluded.a, b = excluded.b", "ON CONFLICT (a, b) DO UPDATE SET a = excluded.a, b = excluded.b"},
		}
		for _, c := range cases {
			if got := d.OnConflictDoUpdate(c.target, c.updateClause); got != c.want {
				t.Fatalf("OnConflictDoUpdate(%q, %q) = %q, want %q", c.target, c.updateClause, got, c.want)
			}
		}
	})
}

func TestPostgresDialect(t *testing.T) {
	t.Parallel()
	d := NewPostgres()

	t.Run("Name", func(t *testing.T) {
		if got := d.Name(); got != "postgres" {
			t.Fatalf("Name() = %q, want %q", got, "postgres")
		}
	})

	t.Run("DriverName", func(t *testing.T) {
		if got := d.DriverName(); got != "pgx" {
			t.Fatalf("DriverName() = %q, want %q", got, "pgx")
		}
	})

	t.Run("Placeholder", func(t *testing.T) {
		cases := []struct {
			n    int
			want string
		}{
			{1, "$1"},
			{2, "$2"},
			{10, "$10"},
			{100, "$100"},
		}
		for _, c := range cases {
			if got := d.Placeholder(c.n); got != c.want {
				t.Fatalf("Placeholder(%d) = %q, want %q", c.n, got, c.want)
			}
		}
	})

	t.Run("QuoteIdentifier", func(t *testing.T) {
		cases := []struct{ in, want string }{
			{"id", `"id"`},
			{"books", `"books"`},
			{`weird"name`, `"weird""name"`},
		}
		for _, c := range cases {
			if got := d.QuoteIdentifier(c.in); got != c.want {
				t.Fatalf("QuoteIdentifier(%q) = %q, want %q", c.in, got, c.want)
			}
		}
	})

	t.Run("NowExpr", func(t *testing.T) {
		want := "(EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT"
		if got := d.NowExpr(); got != want {
			t.Fatalf("NowExpr() = %q, want %q", got, want)
		}
	})

	t.Run("BooleanLiteral", func(t *testing.T) {
		if got := d.BooleanLiteral(true); got != "TRUE" {
			t.Fatalf("BooleanLiteral(true) = %q, want %q", got, "TRUE")
		}
		if got := d.BooleanLiteral(false); got != "FALSE" {
			t.Fatalf("BooleanLiteral(false) = %q, want %q", got, "FALSE")
		}
	})

	t.Run("Supports", func(t *testing.T) {
		if d.SupportsSTRICT() {
			t.Fatal("SupportsSTRICT() = true, want false")
		}
		if d.SupportsFTS5() {
			t.Fatal("SupportsFTS5() = true, want false")
		}
	})

	t.Run("OnConflictDoNothing", func(t *testing.T) {
		cases := []struct{ target, want string }{
			{"", "ON CONFLICT DO NOTHING"},
			{" (id)", "ON CONFLICT (id) DO NOTHING"},
			{" ON CONSTRAINT books_pk", "ON CONFLICT ON CONSTRAINT books_pk DO NOTHING"},
		}
		for _, c := range cases {
			if got := d.OnConflictDoNothing(c.target); got != c.want {
				t.Fatalf("OnConflictDoNothing(%q) = %q, want %q", c.target, got, c.want)
			}
		}
	})

	t.Run("OnConflictDoUpdate", func(t *testing.T) {
		cases := []struct{ target, updateClause, want string }{
			{" (id)", "name = excluded.name", "ON CONFLICT (id) DO UPDATE SET name = excluded.name"},
			{" ON CONSTRAINT books_pk", "name = excluded.name", "ON CONFLICT ON CONSTRAINT books_pk DO UPDATE SET name = excluded.name"},
		}
		for _, c := range cases {
			if got := d.OnConflictDoUpdate(c.target, c.updateClause); got != c.want {
				t.Fatalf("OnConflictDoUpdate(%q, %q) = %q, want %q", c.target, c.updateClause, got, c.want)
			}
		}
	})
}

func TestPostgresRewritePlaceholders(t *testing.T) {
	t.Parallel()
	d := NewPostgres()

	cases := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"noPlaceholders", "SELECT 1 FROM t", "SELECT 1 FROM t"},
		{"single", "SELECT ?", "SELECT $1"},
		{"multiple", "INSERT INTO t (a, b, c) VALUES (?, ?, ?)", "INSERT INTO t (a, b, c) VALUES ($1, $2, $3)"},
		{"adjacent", "SELECT ??", "SELECT $1$2"},
		{"insideSingleQuoted", "SELECT '?' WHERE c = ?", "SELECT '?' WHERE c = $1"},
		{"insideDoubleQuoted", `SELECT "we?ird" FROM t WHERE c = ?`, `SELECT "we?ird" FROM t WHERE c = $1`},
		{"afterEscapedSingleQuote", "SELECT 'it''s ?' , ?", "SELECT 'it''s ?' , $1"},
		{"afterEscapedDoubleQuote", `SELECT "we""?" , ?`, `SELECT "we""?" , $1`},
		{"insideLineComment", "SELECT 1 -- ? not a placeholder\n , ?", "SELECT 1 -- ? not a placeholder\n , $1"},
		{"insideBlockComment", "SELECT 1 /* ? still no */ , ?", "SELECT 1 /* ? still no */ , $1"},
		{"blockCommentMultiLine", "SELECT 1 /* one\ntwo ?\nthree */ FROM t WHERE c = ?", "SELECT 1 /* one\ntwo ?\nthree */ FROM t WHERE c = $1"},
		{"singleHyphenIsNotComment", "SELECT a-?", "SELECT a-$1"},
		{"singleSlashIsNotComment", "SELECT a/?", "SELECT a/$1"},
		{
			name: "mixedEverything",
			in:   "SELECT 'a?b', \"c?d\" /* e?f */ -- g?h\n , ? , ? FROM t",
			want: "SELECT 'a?b', \"c?d\" /* e?f */ -- g?h\n , $1 , $2 FROM t",
		},
		{
			name: "pureBlockComment",
			in:   "/* one ? two ? three */",
			want: "/* one ? two ? three */",
		},
		{
			name: "pureLineComment",
			in:   "-- only ? here",
			want: "-- only ? here",
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := d.RewritePlaceholders(c.in)
			if got != c.want {
				t.Fatalf("RewritePlaceholders(%q)\n got: %q\nwant: %q", c.in, got, c.want)
			}
		})
	}
}

func TestPostgresRewritePlaceholdersRoundTrip(t *testing.T) {
	t.Parallel()
	d := NewPostgres()

	for _, n := range []int{1, 2, 5, 17, 100} {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = "?"
		}
		query := strings.Join(parts, " ")

		wantParts := make([]string, n)
		for i := range wantParts {
			wantParts[i] = fmt.Sprintf("$%d", i+1)
		}
		want := strings.Join(wantParts, " ")

		if got := d.RewritePlaceholders(query); got != want {
			t.Fatalf("n=%d: got %q, want %q", n, got, want)
		}
	}
}

func TestPostgresRewritePlaceholdersProperty(t *testing.T) {
	t.Parallel()
	d := NewPostgres()

	rapid.Check(t, func(rt *rapid.T) {
		// Generate a sequence of "tokens" that are either a placeholder, a
		// literal containing a "?", or plain text. The expected rewrite is
		// the same sequence with each placeholder token replaced by $N.
		const (
			tokPlaceholder = 0
			tokLineComment = 1
			tokBlockCmt    = 2
			tokSingleQ     = 3
			tokDoubleQ     = 4
			tokPlain       = 5
		)

		tokens := rapid.SliceOfN(rapid.IntRange(tokPlaceholder, tokPlain), 1, 12).Draw(rt, "tokens")
		var queryParts []string
		var wantParts []string
		idx := 1
		for _, tk := range tokens {
			switch tk {
			case tokPlaceholder:
				queryParts = append(queryParts, "?")
				wantParts = append(wantParts, fmt.Sprintf("$%d", idx))
				idx++
			case tokLineComment:
				lit := "-- contains ? marker\n"
				queryParts = append(queryParts, lit)
				wantParts = append(wantParts, lit)
			case tokBlockCmt:
				lit := "/* block with ? */"
				queryParts = append(queryParts, lit)
				wantParts = append(wantParts, lit)
			case tokSingleQ:
				lit := "'lit ? string'"
				queryParts = append(queryParts, lit)
				wantParts = append(wantParts, lit)
			case tokDoubleQ:
				lit := `"id?ent"`
				queryParts = append(queryParts, lit)
				wantParts = append(wantParts, lit)
			case tokPlain:
				lit := " SELECT a, b "
				queryParts = append(queryParts, lit)
				wantParts = append(wantParts, lit)
			}
		}
		query := strings.Join(queryParts, "")
		want := strings.Join(wantParts, "")

		got := d.RewritePlaceholders(query)
		if got != want {
			rt.Fatalf("RewritePlaceholders mismatch\nquery: %q\n got: %q\nwant: %q", query, got, want)
		}
	})
}

func TestRegistry(t *testing.T) {
	// Sequential to avoid races on the global registry. Reset the registry
	// before each subtest where we mutate it.
	t.Run("RegisterAndGet", func(t *testing.T) {
		ResetRegistryForTest()
		sqlite := NewSQLite()
		pg := NewPostgres()
		if err := Register(sqlite); err != nil {
			t.Fatalf("Register(sqlite) returned error: %v", err)
		}
		if err := Register(pg); err != nil {
			t.Fatalf("Register(postgres) returned error: %v", err)
		}
		gotSqlite, err := Get("sqlite")
		if err != nil {
			t.Fatalf("Get(sqlite) returned error: %v", err)
		}
		if gotSqlite.Name() != "sqlite" {
			t.Fatalf("Get(sqlite).Name() = %q", gotSqlite.Name())
		}
		gotPg, err := Get("postgres")
		if err != nil {
			t.Fatalf("Get(postgres) returned error: %v", err)
		}
		if gotPg.Name() != "postgres" {
			t.Fatalf("Get(postgres).Name() = %q", gotPg.Name())
		}
	})

	t.Run("GetUnknownReturnsTypedError", func(t *testing.T) {
		ResetRegistryForTest()
		_, err := Get("oracle")
		if err == nil {
			t.Fatal("Get(unknown) returned nil error")
		}
		if !errors.Is(err, ErrUnknownDialect) {
			t.Fatalf("Get(unknown) err = %v, want ErrUnknownDialect", err)
		}
	})

	t.Run("DoubleRegisterReturnsError", func(t *testing.T) {
		ResetRegistryForTest()
		if err := Register(NewSQLite()); err != nil {
			t.Fatalf("first Register returned error: %v", err)
		}
		err := Register(NewSQLite())
		if err == nil {
			t.Fatal("second Register returned nil error")
		}
		if !errors.Is(err, ErrAlreadyRegistered) {
			t.Fatalf("second Register err = %v, want ErrAlreadyRegistered", err)
		}
	})

	t.Run("RegisterNilRejected", func(t *testing.T) {
		ResetRegistryForTest()
		if err := Register(nil); err == nil {
			t.Fatal("Register(nil) returned nil error")
		}
	})

	t.Run("RegisterEmptyNameRejected", func(t *testing.T) {
		ResetRegistryForTest()
		err := Register(emptyNameDialect{})
		if err == nil {
			t.Fatal("Register(emptyName) returned nil error")
		}
	})

	t.Run("MustGetPanicsOnUnknown", func(t *testing.T) {
		ResetRegistryForTest()
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("MustGet(unknown) did not panic")
			}
		}()
		_ = MustGet("oracle")
	})

	t.Run("MustGetReturnsRegistered", func(t *testing.T) {
		ResetRegistryForTest()
		if err := Register(NewSQLite()); err != nil {
			t.Fatalf("Register: %v", err)
		}
		d := MustGet("sqlite")
		if d.Name() != "sqlite" {
			t.Fatalf("MustGet(sqlite).Name() = %q", d.Name())
		}
	})
}

// emptyNameDialect is a stub for testing the empty-name rejection path. It
// is intentionally invalid: Name returns "".
type emptyNameDialect struct{}

func (emptyNameDialect) Name() string                             { return "" }
func (emptyNameDialect) DriverName() string                       { return "" }
func (emptyNameDialect) Placeholder(int) string                   { return "?" }
func (emptyNameDialect) RewritePlaceholders(q string) string      { return q }
func (emptyNameDialect) QuoteIdentifier(s string) string          { return s }
func (emptyNameDialect) NowExpr() string                          { return "" }
func (emptyNameDialect) BooleanLiteral(bool) string               { return "" }
func (emptyNameDialect) SupportsSTRICT() bool                     { return false }
func (emptyNameDialect) SupportsFTS5() bool                       { return false }
func (emptyNameDialect) OnConflictDoNothing(target string) string { return "" }
func (emptyNameDialect) OnConflictDoUpdate(target, clause string) string {
	return ""
}

// raceNameDialect is a fixed-name stub used by TestRegistryConcurrentRegister.
// All instances share the same Name so concurrent Register attempts contend
// on a single registry key.
type raceNameDialect struct{ name string }

func (r raceNameDialect) Name() string                           { return r.name }
func (raceNameDialect) DriverName() string                       { return "race" }
func (raceNameDialect) Placeholder(int) string                   { return "?" }
func (raceNameDialect) RewritePlaceholders(q string) string      { return q }
func (raceNameDialect) QuoteIdentifier(s string) string          { return s }
func (raceNameDialect) NowExpr() string                          { return "" }
func (raceNameDialect) BooleanLiteral(bool) string               { return "" }
func (raceNameDialect) SupportsSTRICT() bool                     { return false }
func (raceNameDialect) SupportsFTS5() bool                       { return false }
func (raceNameDialect) OnConflictDoNothing(target string) string { return "" }
func (raceNameDialect) OnConflictDoUpdate(target, clause string) string {
	return ""
}

// TestDialectNameConstantsMatchImplementations is a contract test that
// pins the package-level Name constants to the values the dialect
// implementations return. A regression in either constant or
// implementation here would break the dispatch in db.NewDBWithDialect.
func TestDialectNameConstantsMatchImplementations(t *testing.T) {
	t.Parallel()
	if got, want := NewSQLite().Name(), NameSQLite; got != want {
		t.Fatalf("NewSQLite().Name() = %q, NameSQLite = %q", got, want)
	}
	if got, want := NewPostgres().Name(), NamePostgres; got != want {
		t.Fatalf("NewPostgres().Name() = %q, NamePostgres = %q", got, want)
	}
	// Pin the constant values themselves so a renamed constant cannot
	// silently break callers that depend on the lowercase short form.
	if NameSQLite != "sqlite" {
		t.Fatalf("NameSQLite = %q, want %q", NameSQLite, "sqlite")
	}
	if NamePostgres != "postgres" {
		t.Fatalf("NamePostgres = %q, want %q", NamePostgres, "postgres")
	}
}

// TestPostgresRewritePlaceholdersEStrings covers Postgres E'...' strings
// where a backslash escapes the next byte, and verifies that an `e`/`E`
// glued to an identifier prefix is NOT treated as an E-string introducer.
func TestPostgresRewritePlaceholdersEStrings(t *testing.T) {
	t.Parallel()
	d := NewPostgres()

	cases := []struct {
		name, in, want string
	}{
		{
			name: "EStringWithEscapedApostrophe",
			in:   `E'a\'b\'', ?`,
			want: `E'a\'b\'', $1`,
		},
		{
			name: "NonEStringBackslashIsLiteral",
			// 'a\' closes after the backslash (literal `\`). Then `b` is
			// plain text, and the trailing `'` opens a new single-quoted
			// string that runs to end of input -- so the trailing `?` is
			// inside that newly opened string and must NOT be rewritten.
			in:   `'a\'b'?`,
			want: `'a\'b'?`,
		},
		{
			name: "EStringNoEscapes",
			in:   `E'no escapes', ?`,
			want: `E'no escapes', $1`,
		},
		{
			name: "LowercaseEStringPrefix",
			in:   `e'lowercase E prefix', ?`,
			want: `e'lowercase E prefix', $1`,
		},
		{
			name: "EGluedToIdentifierIsNotEString",
			// ABCe'not an E-string' -- the `e` belongs to identifier
			// `ABCe`. The string is a plain SQL literal; the `'` after `e`
			// opens, the `'` after `string` closes, and any `?` after the
			// close should still rewrite.
			in:   `ABCe'not an E-string', ?`,
			want: `ABCe'not an E-string', $1`,
		},
		{
			name: "EStringWithEscapedBackslash",
			// E'a\\b' -- the `\\` is an escaped backslash; the closing
			// quote after `b` ends the string normally.
			in:   `E'a\\b', ?`,
			want: `E'a\\b', $1`,
		},
		{
			name: "EStringFollowedByDoubledQuote",
			// E'it''s' -- doubled quote still applies inside E-strings.
			in:   `E'it''s', ?`,
			want: `E'it''s', $1`,
		},
		{
			name: "EmptyEString",
			// E'' is a zero-length E-string. The closing `'` immediately
			// after the opening `'` exits string state, and the trailing
			// `?` must rewrite to $1.
			in:   `E'', ?`,
			want: `E'', $1`,
		},
		{
			name: "GluedEAfterIdentifier",
			// Ee'...' -- the leading `E` is an identifier character
			// preceding `e`, so the `e'...'` is NOT an E-string. It's the
			// identifier `Ee` followed by an ordinary single-quoted
			// string. The trailing `?` must still rewrite to $1.
			in:   `Ee'glued', ?`,
			want: `Ee'glued', $1`,
		},
		{
			name: "EStringAfterClosingSingleQuote",
			// 'foo'E'bar', ? -- the closing `'` of `'foo'` is a
			// non-identifier byte, so the next `E` is at the start of an
			// identifier token and `E'bar'` is a valid E-string. The
			// scanner must close both strings cleanly and rewrite the
			// trailing `?` to $1.
			in:   `'foo'E'bar', ?`,
			want: `'foo'E'bar', $1`,
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := d.RewritePlaceholders(c.in)
			if got != c.want {
				t.Fatalf("RewritePlaceholders(%q)\n got: %q\nwant: %q", c.in, got, c.want)
			}
		})
	}
}

// TestPostgresRewritePlaceholdersDollarQuoted covers $tag$...$tag$
// dollar-quoted strings, mismatched tags, and ensures pre-existing $N
// placeholder syntax is left alone.
func TestPostgresRewritePlaceholdersDollarQuoted(t *testing.T) {
	t.Parallel()
	d := NewPostgres()

	cases := []struct {
		name, in, want string
	}{
		{
			name: "EmptyTagBlock",
			in:   "$$ ? $$, ?",
			want: "$$ ? $$, $1",
		},
		{
			name: "NamedTagBlock",
			in:   "$tag$ ? $tag$, ?",
			want: "$tag$ ? $tag$, $1",
		},
		{
			name: "MultiCharTagBlock",
			in:   "$Func1$ ? $Func1$, ?",
			want: "$Func1$ ? $Func1$, $1",
		},
		{
			name: "MismatchedClosingTagStaysInside",
			// $a$ opens, $b$ does NOT close, so the rest of the input is
			// inside the dollar-quoted block and the trailing `?` is left
			// alone.
			in:   "$a$ ? $b$, ?",
			want: "$a$ ? $b$, ?",
		},
		{
			name: "UnderscorePrefixedDollarTag",
			// $_tag$ ? $_tag$, ? -- the dollar-quote tag is a valid
			// PostgreSQL identifier starting with `_`. The inner `?` is
			// inside the dollar-quoted block and MUST stay literal; the
			// trailing `?` MUST become $1.
			in:   "$_tag$ ? $_tag$, ?",
			want: "$_tag$ ? $_tag$, $1",
		},
		{
			name: "DollarOneIsNotADollarQuote",
			// $1 is an existing Postgres placeholder, not a dollar-quote
			// opener (no closing `$` between `$` and the next non-ident).
			// The rewriter therefore leaves $1 alone. The placeholder
			// counter is independent of existing $N tokens: `?` rewrites
			// to $1 regardless of any pre-existing $1 in the input. This
			// is the documented, non-regressing behavior; callers must
			// not mix `?` and `$N` in the same query.
			in:   "SELECT $1, ?",
			want: "SELECT $1, $1",
		},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := d.RewritePlaceholders(c.in)
			if got != c.want {
				t.Fatalf("RewritePlaceholders(%q)\n got: %q\nwant: %q", c.in, got, c.want)
			}
		})
	}
}

// TestPostgresRewritePlaceholdersBacktickDocumented locks in the
// documented (broken-but-defined) behavior for backtick identifiers so a
// future regression is caught. The rewriter does NOT recognize
// backticks; the `?` inside the backtick pair is rewritten as if it were
// in default state. This test exists for F3 and is intentional.
func TestPostgresRewritePlaceholdersBacktickDocumented(t *testing.T) {
	t.Parallel()
	d := NewPostgres()
	in := "SELECT `we?ird`, ?"
	// `?` inside the backticks IS rewritten because backticks are not
	// recognized as quoting; documented limitation.
	want := "SELECT `we$1ird`, $2"
	got := d.RewritePlaceholders(in)
	if got != want {
		t.Fatalf("RewritePlaceholders(%q)\n got: %q\nwant: %q", in, got, want)
	}
}

// TestRegistryConcurrentRegister verifies the registry is safe under
// concurrent Register calls: exactly one of N attempts on a single name
// wins, the rest observe ErrAlreadyRegistered, and a Get racing with the
// Register does not panic. The race detector (`go test -race`) is
// expected to find any unguarded map access.
func TestRegistryConcurrentRegister(t *testing.T) {
	ResetRegistryForTest()

	const goroutines = 32
	const name = "race"

	var successes int64
	var alreadyRegistered int64
	var otherErrors int64

	var wg sync.WaitGroup
	wg.Add(goroutines)
	start := make(chan struct{})
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			<-start
			err := Register(raceNameDialect{name: name})
			switch {
			case err == nil:
				atomic.AddInt64(&successes, 1)
			case errors.Is(err, ErrAlreadyRegistered):
				atomic.AddInt64(&alreadyRegistered, 1)
			default:
				atomic.AddInt64(&otherErrors, 1)
			}
		}()
	}

	// Spawn concurrent Get callers that should never panic and should
	// either see the registered dialect or ErrUnknownDialect -- never a
	// data race detected by `go test -race`.
	const getters = 8
	var getWG sync.WaitGroup
	getWG.Add(getters)
	for i := 0; i < getters; i++ {
		go func() {
			defer getWG.Done()
			<-start
			for j := 0; j < 64; j++ {
				_, _ = Get(name)
			}
		}()
	}

	close(start)
	wg.Wait()
	getWG.Wait()

	if got := atomic.LoadInt64(&successes); got != 1 {
		t.Fatalf("Register successes = %d, want 1", got)
	}
	if got := atomic.LoadInt64(&alreadyRegistered); got != goroutines-1 {
		t.Fatalf("ErrAlreadyRegistered count = %d, want %d", got, goroutines-1)
	}
	if got := atomic.LoadInt64(&otherErrors); got != 0 {
		t.Fatalf("unexpected non-ErrAlreadyRegistered errors = %d", got)
	}

	// Sanity-check the winner is retrievable.
	d, err := Get(name)
	if err != nil {
		t.Fatalf("post-race Get returned error: %v", err)
	}
	if d.Name() != name {
		t.Fatalf("post-race Get returned Name=%q, want %q", d.Name(), name)
	}
}
