package db

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// TestMigrationIdentifiersWithinPostgresLimit is a class-prevention guard for
// the failure that produced this test: Postgres silently truncates any
// identifier longer than postgresMaxIdentifierBytes (NAMEDATALEN-1, 63 with the
// default build) to that length, emitting only a NOTICE. A migration that names
// a schema/table/index/constraint/sequence/trigger/function past the limit
// therefore creates an object under a different, shortened name than the source
// suggests — diverging from SQLite (which has no such limit) and risking name
// collisions (two distinct 64+ byte names can truncate to the same 63 bytes).
//
// Scope (documented precisely per the task constraints): this scans every
// embedded migration in both the SQLite and Postgres streams and extracts the
// names from these DDL forms, with comments and dollar-quoted bodies stripped
// first:
//
//	CREATE [UNIQUE] INDEX [CONCURRENTLY] [IF NOT EXISTS] <name>
//	CREATE TABLE [IF NOT EXISTS] <name>
//	CREATE SCHEMA [IF NOT EXISTS] <name>
//	CREATE SEQUENCE [IF NOT EXISTS] <name>
//	CREATE [OR REPLACE] TRIGGER <name>
//	CREATE [OR REPLACE] FUNCTION <name>(
//	[ADD] CONSTRAINT <name>
//
// It handles bare, double-quoted, and schema-qualified ("schema"."name", in
// which case only the final unqualified component must fit) names and the
// optional IF NOT EXISTS / CONCURRENTLY / OR REPLACE modifiers. DROP statements
// are intentionally ignored: dropping a name creates no object. Names assembled
// via string concatenation are out of scope (migrations are static .sql, so
// this does not arise). The Postgres limit is applied to BOTH streams because a
// SQLite-only name that later migrates to Postgres would silently truncate.
func TestMigrationIdentifiersWithinPostgresLimit(t *testing.T) {
	t.Parallel()

	for _, dir := range []string{"migrations", "migrations/postgres"} {
		dir := dir
		t.Run(dir, func(t *testing.T) {
			t.Parallel()

			names, err := migrationNames(migrationFS, dir)
			if err != nil {
				t.Fatalf("migrationNames(%q) returned error: %v", dir, err)
			}
			if len(names) == 0 {
				t.Fatalf("migrationNames(%q) returned no migrations; the guard would scan nothing", dir)
			}

			for _, name := range names {
				name := name
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					content, err := migrationFS.ReadFile(dir + "/" + name)
					if err != nil {
						t.Fatalf("reading migration %q: %v", dir+"/"+name, err)
					}

					for _, ident := range postgresCreatedIdentifiers(string(content)) {
						unqualified := unqualifiedIdentifierComponent(ident.name)
						if size := len(unqualified); size > postgresMaxIdentifierBytes {
							t.Errorf(
								"%s:%d: %s identifier %q is %d bytes, exceeding the Postgres %d-byte limit; Postgres would silently truncate it (diverging from SQLite and risking collisions). Shorten the name.",
								dir+"/"+name,
								ident.line,
								ident.kind,
								unqualified,
								size,
								postgresMaxIdentifierBytes,
							)
						}
					}
				})
			}
		})
	}
}

// TestMigrationIdentifierScannerSelfCheck pins the SQL identifier scanner's
// behaviour with crafted fixtures so a future refactor cannot silently neuter
// the class guard. It runs without a database.
func TestMigrationIdentifierScannerSelfCheck(t *testing.T) {
	t.Parallel()

	const sixtyFour = "abcdefghijklmnopqrstuvwxyz_abcdefghijklmnopqrstuvwxyz_abcdefghij64" // 64 bytes

	for _, tc := range []struct {
		name string
		sql  string
		want []migrationIdentifier
	}{
		{
			name: "create table and index",
			sql:  "CREATE TABLE widgets (id BIGINT);\nCREATE UNIQUE INDEX idx_widgets_id ON widgets(id);",
			want: []migrationIdentifier{
				{kind: "table", name: "widgets", line: 1},
				{kind: "index", name: "idx_widgets_id", line: 2},
			},
		},
		{
			name: "if not exists and concurrently modifiers",
			sql:  "CREATE TABLE IF NOT EXISTS gadgets (id BIGINT);\nCREATE INDEX CONCURRENTLY IF NOT EXISTS idx_gadgets ON gadgets(id);",
			want: []migrationIdentifier{
				{kind: "table", name: "gadgets", line: 1},
				{kind: "index", name: "idx_gadgets", line: 2},
			},
		},
		{
			name: "quoted and schema qualified",
			sql:  "CREATE TABLE app.\"My Table\" (id BIGINT);",
			want: []migrationIdentifier{
				{kind: "table", name: "app.\"My Table\"", line: 1},
			},
		},
		{
			name: "add constraint trigger function sequence schema",
			sql: strings.Join([]string{
				"CREATE SCHEMA reporting;",
				"CREATE SEQUENCE order_seq;",
				"ALTER TABLE orders ADD CONSTRAINT orders_total_chk CHECK (total >= 0);",
				"CREATE OR REPLACE FUNCTION touch_fn() RETURNS trigger AS $$ BEGIN RETURN NEW; END; $$;",
				"CREATE TRIGGER orders_touch BEFORE UPDATE ON orders FOR EACH ROW EXECUTE FUNCTION touch_fn();",
			}, "\n"),
			want: []migrationIdentifier{
				{kind: "schema", name: "reporting", line: 1},
				{kind: "sequence", name: "order_seq", line: 2},
				{kind: "constraint", name: "orders_total_chk", line: 3},
				{kind: "function", name: "touch_fn", line: 4},
				{kind: "trigger", name: "orders_touch", line: 5},
			},
		},
		{
			name: "drop statements ignored",
			sql:  "DROP TABLE widgets;\nALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_total_chk;",
			want: nil,
		},
		{
			name: "comments and dollar quoted bodies ignored",
			sql: strings.Join([]string{
				"-- CREATE TABLE commented_out (id BIGINT);",
				"/* CREATE INDEX block_comment ON t(x); */",
				"CREATE FUNCTION f() RETURNS trigger AS $$",
				"BEGIN CREATE TABLE not_a_real_table (); RETURN NEW; END;",
				"$$;",
			}, "\n"),
			want: []migrationIdentifier{
				{kind: "function", name: "f", line: 3},
			},
		},
		{
			name: "over-limit name detected",
			sql:  "CREATE INDEX " + sixtyFour + " ON t(x);",
			want: []migrationIdentifier{
				{kind: "index", name: sixtyFour, line: 1},
			},
		},
		{
			name: "multiline create table",
			sql:  "CREATE TABLE\n  widgets (id BIGINT);",
			want: []migrationIdentifier{
				{kind: "table", name: "widgets", line: 2},
			},
		},
		{
			name: "multiline create unique index on",
			sql:  "CREATE UNIQUE INDEX\n\tidx_widgets_id\n\tON widgets(id);",
			want: []migrationIdentifier{
				{kind: "index", name: "idx_widgets_id", line: 2},
			},
		},
		{
			name: "multiline over-limit name detected",
			sql:  "CREATE INDEX\n" + sixtyFour + "\nON t(x);",
			want: []migrationIdentifier{
				{kind: "index", name: sixtyFour, line: 2},
			},
		},
		{
			name: "create then table split across lines",
			sql:  "CREATE\nTABLE\nwidgets (id BIGINT);",
			want: []migrationIdentifier{
				{kind: "table", name: "widgets", line: 3},
			},
		},
		{
			name: "table name glued to open paren",
			sql:  "CREATE TABLE widgets(id BIGINT);",
			want: []migrationIdentifier{
				{kind: "table", name: "widgets", line: 1},
			},
		},
		{
			name: "inline constraint glued to open paren detected",
			sql:  "CREATE TABLE t (CONSTRAINT " + sixtyFour + " UNIQUE (id));",
			want: []migrationIdentifier{
				{kind: "table", name: "t", line: 1},
				{kind: "constraint", name: sixtyFour, line: 1},
			},
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := postgresCreatedIdentifiers(tc.sql)
			if len(got) != len(tc.want) {
				t.Fatalf("scanned %d identifiers, want %d\ngot:  %+v\nwant: %+v", len(got), len(tc.want), got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("identifier[%d] = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}

	t.Run("over-limit name exceeds postgresMaxIdentifierBytes", func(t *testing.T) {
		if len(sixtyFour) <= postgresMaxIdentifierBytes {
			t.Fatalf("fixture %q is %d bytes, want > %d so the guard would flag it", sixtyFour, len(sixtyFour), postgresMaxIdentifierBytes)
		}
	})
}

// TestPostgresMaxIdentifierBytesMatchesNamedatalen documents the single source
// of truth for the limit shared by the schema-name builder and this guard.
func TestPostgresMaxIdentifierBytesMatchesNamedatalen(t *testing.T) {
	if postgresMaxIdentifierBytes != 63 {
		t.Fatalf("postgresMaxIdentifierBytes = %d, want 63 (NAMEDATALEN-1 with the default NAMEDATALEN of 64)", postgresMaxIdentifierBytes)
	}
	// The guard is dialect-agnostic but the limit is a Postgres property; assert
	// the Postgres dialect is the one whose identifiers it protects.
	if dialect.NewPostgres().Name() != dialect.NamePostgres {
		t.Fatalf("unexpected Postgres dialect name %q", dialect.NewPostgres().Name())
	}
}

// migrationIdentifier is one DDL-created Postgres object name found in a
// migration, with the keyword kind and 1-based source line for diagnostics.
type migrationIdentifier struct {
	kind string
	name string
	line int
}

// postgresCreatedIdentifiers extracts the names of Postgres objects created by
// the migration SQL. See TestMigrationIdentifiersWithinPostgresLimit for the
// documented scope. Comments and dollar-quoted bodies are stripped first so
// keywords inside them never produce false positives.
//
// The SQL is tokenized as ONE stream across line boundaries (not line by line),
// so DDL split across multiple lines — e.g. CREATE TABLE\n  <name>, or
// CREATE UNIQUE INDEX\n <name>\n ON ... — is detected. Each token carries its
// 1-based source line; the reported `line` is the line of the NAME token (where
// the over-limit identifier actually lives), which is the most actionable
// diagnostic when a name straddles lines.
func postgresCreatedIdentifiers(sql string) []migrationIdentifier {
	tokens := tokenizeMigrationSQL(stripSQLNoise(sql))

	var out []migrationIdentifier
	for i := 0; i < len(tokens); i++ {
		kind, nameIndex, ok := migrationIdentifierAt(tokens, i)
		if !ok {
			continue
		}
		name := trimNameArgumentList(tokens[nameIndex].text) // CREATE FUNCTION f(...) form
		if name == "" {
			continue
		}
		out = append(out, migrationIdentifier{kind: kind, name: name, line: tokens[nameIndex].line})
	}
	return out
}

// migrationSQLToken is one tokenized SQL word with the 1-based source line on which it
// begins, so identifiers split across line boundaries still report an accurate
// diagnostic line.
type migrationSQLToken struct {
	text string
	line int
}

// migrationIdentifierAt reports whether the token at index i begins a
// recognised name-creating DDL form, returning the object kind and the index of
// the name token. It deliberately skips DROP forms (no object is created) and
// the OR REPLACE / IF NOT EXISTS / CONCURRENTLY / UNIQUE modifiers.
func migrationIdentifierAt(tokens []migrationSQLToken, i int) (kind string, nameIndex int, ok bool) {
	upper := strings.ToUpper(tokens[i].text)
	switch upper {
	case "CONSTRAINT":
		// DROP CONSTRAINT removes a name; only ADD / inline CONSTRAINT create one.
		if i > 0 && strings.EqualFold(tokens[i-1].text, "DROP") {
			return "", 0, false
		}
		if idx, found := nextNameToken(tokens, i+1); found {
			return "constraint", idx, true
		}
		return "", 0, false
	case "CREATE":
		return migrationCreateIdentifierAt(tokens, i)
	default:
		return "", 0, false
	}
}

func migrationCreateIdentifierAt(tokens []migrationSQLToken, createIndex int) (kind string, nameIndex int, ok bool) {
	j := createIndex + 1
	skipModifier := func(words ...string) {
		for j < len(tokens) {
			cur := strings.ToUpper(tokens[j].text)
			matched := false
			for _, w := range words {
				if cur == w {
					matched = true
					break
				}
			}
			if !matched {
				return
			}
			j++
		}
	}

	// CREATE [OR REPLACE] [UNIQUE] <kind> ...
	skipModifier("OR", "REPLACE", "UNIQUE")
	if j >= len(tokens) {
		return "", 0, false
	}

	switch strings.ToUpper(tokens[j].text) {
	case "TABLE":
		kind = "table"
	case "INDEX":
		kind = "index"
	case "SCHEMA":
		kind = "schema"
	case "SEQUENCE":
		kind = "sequence"
	case "TRIGGER":
		kind = "trigger"
	case "FUNCTION":
		kind = "function"
	default:
		return "", 0, false
	}
	j++

	// CREATE INDEX CONCURRENTLY ... and CREATE ... IF NOT EXISTS ...
	skipModifier("CONCURRENTLY", "IF", "NOT", "EXISTS")
	if idx, found := nextNameToken(tokens, j); found {
		return kind, idx, true
	}
	return "", 0, false
}

// nextNameToken returns the index of the next non-empty token that is not the
// open paren of an empty argument list, treating it as the identifier name.
func nextNameToken(tokens []migrationSQLToken, from int) (int, bool) {
	for j := from; j < len(tokens); j++ {
		if tokens[j].text == "" || tokens[j].text == "(" {
			continue
		}
		return j, true
	}
	return 0, false
}

// tokenizeMigrationSQL splits the whole noise-stripped SQL into whitespace- and
// paren-delimited tokens across line boundaries, recording each token's 1-based
// starting line. Parentheses are token boundaries (and discarded), so a name or
// keyword glued to a paren is still isolated — "touch_fn(" yields "touch_fn" and
// "(CONSTRAINT" yields "CONSTRAINT". Double-quoted spans (which may contain
// spaces, parens, and even newlines) survive as one token so quoted identifiers
// like "My Table" are not split.
func tokenizeMigrationSQL(sql string) []migrationSQLToken {
	var tokens []migrationSQLToken
	var b strings.Builder
	inQuote := false
	line := 1
	tokenLine := 1
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, migrationSQLToken{text: b.String(), line: tokenLine})
			b.Reset()
		}
	}
	for _, r := range sql {
		switch {
		case r == '"':
			if b.Len() == 0 {
				tokenLine = line
			}
			inQuote = !inQuote
			b.WriteRune(r)
		case inQuote:
			b.WriteRune(r)
			if r == '\n' {
				line++
			}
		case r == ' ' || r == '\t' || r == ',' || r == ';' || r == '\n' || r == '\r' || r == '(' || r == ')':
			flush()
			if r == '\n' {
				line++
			}
		default:
			if b.Len() == 0 {
				tokenLine = line
			}
			b.WriteRune(r)
		}
	}
	flush()
	return tokens
}

// trimNameArgumentList drops a function/argument open-paren and everything
// after it from a name token (e.g. "touch_fn()" -> "touch_fn"), without cutting
// a paren that lives inside a double-quoted span.
func trimNameArgumentList(token string) string {
	inQuote := false
	for i := 0; i < len(token); i++ {
		switch token[i] {
		case '"':
			inQuote = !inQuote
		case '(':
			if !inQuote {
				return token[:i]
			}
		}
	}
	return token
}

// unqualifiedIdentifierComponent returns the final, unquoted component of a
// possibly schema-qualified, possibly double-quoted identifier. Only this
// component counts against the Postgres byte limit. A dot inside a quoted span
// is part of the name, not a qualifier separator.
func unqualifiedIdentifierComponent(ident string) string {
	component := lastDotSeparatedComponent(ident)
	if strings.HasPrefix(component, "\"") && strings.HasSuffix(component, "\"") && len(component) >= 2 {
		inner := component[1 : len(component)-1]
		return strings.ReplaceAll(inner, "\"\"", "\"") // un-double escaped quotes
	}
	return component
}

func lastDotSeparatedComponent(ident string) string {
	inQuote := false
	last := 0
	for i := 0; i < len(ident); i++ {
		switch ident[i] {
		case '"':
			inQuote = !inQuote
		case '.':
			if !inQuote {
				last = i + 1
			}
		}
	}
	return ident[last:]
}

// stripSQLNoise blanks out -- line comments, /* */ block comments, and
// $$/$tag$ dollar-quoted bodies, replacing them with spaces so original line
// counts are preserved while their contents cannot match DDL keywords.
func stripSQLNoise(sql string) string {
	var b strings.Builder
	b.Grow(len(sql))

	i := 0
	for i < len(sql) {
		switch {
		case strings.HasPrefix(sql[i:], "--"):
			for i < len(sql) && sql[i] != '\n' {
				b.WriteByte(' ')
				i++
			}
		case strings.HasPrefix(sql[i:], "/*"):
			end := strings.Index(sql[i+2:], "*/")
			stop := len(sql)
			if end >= 0 {
				stop = i + 2 + end + 2
			}
			blankPreservingNewlines(&b, sql[i:stop])
			i = stop
		default:
			if tag, ok := dollarQuoteTag(sql[i:]); ok {
				closeIdx := strings.Index(sql[i+len(tag):], tag)
				stop := len(sql)
				if closeIdx >= 0 {
					stop = i + len(tag) + closeIdx + len(tag)
				}
				blankPreservingNewlines(&b, sql[i:stop])
				i = stop
				continue
			}
			b.WriteByte(sql[i])
			i++
		}
	}
	return b.String()
}

// dollarQuoteTag returns the opening dollar-quote tag ($$ or $name$) at the
// start of s, if any.
func dollarQuoteTag(s string) (string, bool) {
	if len(s) == 0 || s[0] != '$' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '$' {
			return s[:i+1], true
		}
		if !(c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return "", false
		}
	}
	return "", false
}

func blankPreservingNewlines(b *strings.Builder, span string) {
	for _, r := range span {
		if r == '\n' {
			b.WriteByte('\n')
			continue
		}
		for k := 0; k < utf8.RuneLen(r); k++ {
			b.WriteByte(' ')
		}
	}
}
