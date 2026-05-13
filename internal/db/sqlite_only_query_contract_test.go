package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/testutil"
)

type sqliteOnlySQLDetector struct {
	name string
	re   *regexp.Regexp
}

var sqliteOnlySQLDetectors = []sqliteOnlySQLDetector{
	{name: "fts5_match", re: regexp.MustCompile(`(?is)^(?:(?:[A-Za-z_]\w*_fts(?:\.[A-Za-z_]\w*)?|[A-Za-z_]\w*\.[A-Za-z_]\w*|"(?:""|[^"])+"|\[[^\]]+\])\s+MATCH\b|[A-Za-z_]\w*\s+MATCH\s+(?:\?|[:@$][A-Za-z_]\w*|\$[0-9]+|'|"|\())$`)},
	{name: "json_group", re: regexp.MustCompile(`(?is)^json_group_(?:array|object)\s*\($`)},
	{name: "unixepoch", re: regexp.MustCompile(`(?is)^unixepoch\s*\($`)},
	{name: "collate_nocase", re: regexp.MustCompile(`(?is)^\bCOLLATE\s+NOCASE\b$`)},
	{name: "insert_or_conflict", re: regexp.MustCompile(`(?is)^INSERT\s+OR\s+(?:ROLLBACK|ABORT|FAIL|IGNORE|REPLACE)\b$`)},
	{name: "replace_into", re: regexp.MustCompile(`(?is)^\bREPLACE\s+INTO\b$`)},
	{name: "last_insert_rowid", re: regexp.MustCompile(`(?is)^last_insert_rowid\s*\($`)},
	{name: "changes", re: regexp.MustCompile(`(?is)^\bchanges\s*\($`)},
	{name: "sqlite_catalog", re: regexp.MustCompile(`(?is)^sqlite_(?:master|schema|sequence)\b$`)},
	{name: "pragma", re: regexp.MustCompile(`(?is)^\bPRAGMA\b$`)},
	{name: "autoincrement", re: regexp.MustCompile(`(?is)^\bAUTOINCREMENT\b$`)},
	{name: "strict", re: regexp.MustCompile(`(?is)^\bSTRICT\b$`)},
	{name: "create_virtual_table", re: regexp.MustCompile(`(?is)^CREATE\s+VIRTUAL\s+TABLE$`)},
	{name: "using_fts5", re: regexp.MustCompile(`(?is)^USING\s+fts5\b$`)},
	{name: "without_rowid", re: regexp.MustCompile(`(?is)^WITHOUT\s+ROWID$`)},
	{name: "scalar_minmax"},
}

var sqliteOnlySQLPattern = regexp.MustCompile(`(?is)(?:(?:[A-Za-z_]\w*_fts(?:\.[A-Za-z_]\w*)?|[A-Za-z_]\w*\.[A-Za-z_]\w*|"(?:""|[^"])+"|\[[^\]]+\])\s+MATCH\b|[A-Za-z_]\w*\s+MATCH\s+(?:\?|[:@$][A-Za-z_]\w*|\$[0-9]+|'|"|\()|json_group_(?:array|object)\s*\(|unixepoch\s*\(|\bCOLLATE\s+NOCASE\b|INSERT\s+OR\s+(?:ROLLBACK|ABORT|FAIL|IGNORE|REPLACE)\b|\bREPLACE\s+INTO\b|last_insert_rowid\s*\(|\bchanges\s*\(|sqlite_(?:master|schema|sequence)\b|\bPRAGMA\b|\bAUTOINCREMENT\b|\bSTRICT\b|CREATE\s+VIRTUAL\s+TABLE|USING\s+fts5\b|WITHOUT\s+ROWID)`)

type sqliteOnlySQLMatch struct {
	detector string
	text     string
	start    int
	end      int
}

type sqliteOnlyQueryAllowEntry struct {
	pathSuffix  string
	snippet     string
	detector    string
	reason      string
	expectedHit int
}

var sqliteOnlyQueryAllowList = []sqliteOnlyQueryAllowEntry{
	{
		pathSuffix:  "internal/db/books.go",
		snippet:     "b.language COLLATE NOCASE = ?",
		detector:    "collate_nocase",
		reason:      "Known Phase 3 debt: ListBooks language filtering still relies on SQLite COLLATE NOCASE until repository SQL is routed through dialect-specific search/filter helpers.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/books.go",
		snippet:     " ORDER BY b.title COLLATE NOCASE ASC",
		detector:    "collate_nocase",
		reason:      "Known Phase 3 debt: title sorting remains SQLite-collation-specific until the Postgres catalog search/sort strategy lands.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/books.go",
		snippet:     " ORDER BY b.title COLLATE NOCASE DESC",
		detector:    "collate_nocase",
		reason:      "Known Phase 3 debt: title sorting remains SQLite-collation-specific until the Postgres catalog search/sort strategy lands.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/books.go",
		snippet:     "WHERE books_fts MATCH ?",
		detector:    "fts5_match",
		reason:      "Known Phase 3 debt: catalog search is still FTS5-backed until the Postgres full-text search implementation replaces it.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/books_enrichment_filter.go",
		snippet:     "b.title LIKE ? COLLATE NOCASE",
		detector:    "collate_nocase",
		reason:      "Known Phase 3 debt: bulk-enrichment title filtering uses SQLite case-insensitive matching until dialect-specific filters exist.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/books_enrichment_filter.go",
		snippet:     "a.name LIKE ? COLLATE NOCASE",
		detector:    "collate_nocase",
		reason:      "Known Phase 3 debt: bulk-enrichment author filtering uses SQLite case-insensitive matching until dialect-specific filters exist.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/calibre.go",
		snippet:     "last_seen_at = MAX(excluded.last_seen_at,   calibre_book_tombstones.last_seen_at)",
		detector:    "scalar_minmax",
		reason:      "Known Phase 3 debt: Calibre tombstone upsert uses SQLite scalar MAX as a GREATEST equivalent until dual-dialect repository SQL exists.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/calibre.go",
		snippet:     "last_seen_at = MAX(?, last_seen_at)",
		detector:    "scalar_minmax",
		reason:      "Known Phase 3 debt: Calibre tombstone clearing uses SQLite scalar MAX as a GREATEST equivalent until dual-dialect repository SQL exists.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/calibre.go",
		snippet:     "json_group_array(DISTINCT library_id) AS library_ids",
		detector:    "json_group",
		reason:      "Known Phase 3 debt: Calibre version aggregation uses SQLite JSON aggregation until dual-dialect repository SQL exists.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/config.go",
		snippet:     "INSERT OR REPLACE INTO app_config (key, value) VALUES (?, ?)",
		detector:    "insert_or_conflict",
		reason:      "Known Phase 3 debt: app_config upsert uses SQLite INSERT OR REPLACE until writes move to dialect upsert helpers.",
		expectedHit: 2,
	},
	{
		pathSuffix:  "internal/db/db.go",
		snippet:     "PRAGMA optimize",
		detector:    "pragma",
		reason:      "SQLite lifecycle maintenance is intentionally gated by dialect in DB.Close and is not shared repository SQL.",
		expectedHit: 3,
	},
	{
		pathSuffix:  "internal/db/editions.go",
		snippet:     "INSERT OR IGNORE INTO editions",
		detector:    "insert_or_conflict",
		reason:      "Known Phase 3 debt: edition upsert uses SQLite INSERT OR IGNORE until the repository adopts dialect upsert helpers.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/migrate.go",
		snippet:     " STRICT",
		detector:    "strict",
		reason:      "SQLite migration metadata table strictness is emitted only when the selected dialect reports STRICT support.",
		expectedHit: 1,
	},
	{
		pathSuffix:  "internal/db/source_configs.go",
		snippet:     "SET last_run = MAX(COALESCE(last_run, ''), ?)",
		detector:    "scalar_minmax",
		reason:      "Known Phase 3 debt: source schedule updates use SQLite scalar MAX as a GREATEST equivalent until dual-dialect repository SQL exists.",
		expectedHit: 1,
	},
}

// TestNoNewSQLiteOnlyRepositorySQL walks production Go string literals under
// internal/db and fails if new shared repository SQL introduces SQLite-only
// constructs without making the debt explicit here. This is deliberately not
// a claim that the current repositories are portable; it freezes the known
// Phase 3 debt so future changes cannot add hidden SQLite assumptions while
// the Postgres migration/repository harness is still being built.
func TestNoNewSQLiteOnlyRepositorySQL(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	dbRoot := filepath.Join(repoRoot, "internal", "db")

	for i, entry := range sqliteOnlyQueryAllowList {
		if entry.pathSuffix == "" {
			t.Fatalf("allowlist entry #%d missing pathSuffix", i)
		}
		if entry.snippet == "" {
			t.Fatalf("allowlist entry for %s missing snippet", entry.pathSuffix)
		}
		if !sqliteOnlySQLDetectorExists(entry.detector) {
			t.Fatalf("allowlist entry %s %q has unknown detector %q", entry.pathSuffix, entry.snippet, entry.detector)
		}
		if entry.reason == "" {
			t.Fatalf("allowlist entry %s %q missing reason", entry.pathSuffix, entry.snippet)
		}
		if entry.expectedHit <= 0 {
			t.Fatalf("allowlist entry %s %q has non-positive expectedHit", entry.pathSuffix, entry.snippet)
		}
	}

	hits := make([]int, len(sqliteOnlyQueryAllowList))
	var violations []string

	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{
		ExtraSkipDirs: []string{"dialect"},
	})
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			t.Errorf("parser.ParseFile(%q): %v", path, parseErr)
			continue
		}

		ast.Inspect(fileAST, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}

			for _, match := range sqliteOnlySQLMatches(value) {
				exempt := false
				for i := range sqliteOnlyQueryAllowList {
					entry := sqliteOnlyQueryAllowList[i]
					if strings.HasSuffix(filepath.ToSlash(path), entry.pathSuffix) &&
						entry.detector == match.detector &&
						matchIsInsideSnippet(value, match, entry.snippet) {
						hits[i]++
						exempt = true
					}
				}
				if exempt {
					continue
				}

				pos := fset.Position(lit.Pos())
				violations = append(violations,
					pos.String()+": SQLite-only SQL outside allowlist: "+match.detector+" "+strconv.Quote(match.text)+" in "+firstLine(value))
			}
			return true
		})
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"SQLite-only repository SQL contract violations:\n%s\n\nFix: route the query through a dialect helper/implementation, or add a narrow sqliteOnlyQueryAllowList entry with a Phase 3 debt reason.",
			strings.Join(violations, "\n"),
		)
	}

	var stale []string
	for i, count := range hits {
		entry := sqliteOnlyQueryAllowList[i]
		if count != entry.expectedHit {
			stale = append(stale, entry.pathSuffix+" "+strconv.Quote(entry.snippet)+" expected hits "+strconv.Itoa(entry.expectedHit)+" got "+strconv.Itoa(count))
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf(
			"sqliteOnlyQueryAllowList entries did not match the expected number of literals:\n%s",
			strings.Join(stale, "\n"),
		)
	}
}

func TestSQLiteOnlySQLContractDetectorSmoke(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
		want bool
	}{
		{name: "fts match", sql: "SELECT rowid FROM books_fts WHERE books_fts MATCH ?", want: true},
		{name: "fts match expression rhs", sql: "SELECT rowid FROM books_fts WHERE books_fts MATCH (? || '*')", want: true},
		{name: "fts match qualified lhs", sql: "SELECT rowid FROM books_fts WHERE fts.body MATCH ?", want: true},
		{name: "fts match bare column lhs", sql: "SELECT rowid FROM books_fts WHERE title MATCH ?", want: true},
		{name: "fts match bare column expression rhs", sql: "SELECT rowid FROM books_fts WHERE title MATCH (? || '*')", want: true},
		{name: "json group array", sql: "SELECT json_group_array(id) FROM t", want: true},
		{name: "unixepoch", sql: "SELECT unixepoch() * 1000", want: true},
		{name: "collate nocase", sql: "ORDER BY title COLLATE NOCASE ASC", want: true},
		{name: "insert or rollback", sql: "INSERT OR ROLLBACK INTO t (id) VALUES (?)", want: true},
		{name: "insert or abort", sql: "INSERT OR ABORT INTO t (id) VALUES (?)", want: true},
		{name: "insert or fail", sql: "INSERT OR FAIL INTO t (id) VALUES (?)", want: true},
		{name: "insert or replace", sql: "INSERT OR REPLACE INTO app_config (key) VALUES (?)", want: true},
		{name: "insert or ignore", sql: "INSERT OR IGNORE INTO editions (id) VALUES (?)", want: true},
		{name: "replace into", sql: "REPLACE INTO app_config (key) VALUES (?)", want: true},
		{name: "last insert rowid", sql: "SELECT last_insert_rowid()", want: true},
		{name: "changes", sql: "SELECT changes()", want: true},
		{name: "sqlite schema table", sql: "SELECT name FROM sqlite_schema", want: true},
		{name: "pragma", sql: "PRAGMA optimize", want: true},
		{name: "strict table", sql: "CREATE TABLE t (id INTEGER) STRICT", want: true},
		{name: "virtual fts5", sql: "CREATE VIRTUAL TABLE t USING fts5(title)", want: true},
		{name: "without rowid", sql: "CREATE TABLE t (id INTEGER PRIMARY KEY) WITHOUT ROWID", want: true},
		{name: "scalar max", sql: "SELECT MAX(updated_at, ?) FROM t", want: true},
		{name: "nested scalar max", sql: "SELECT MAX(CAST(updated_at AS INTEGER), ?) FROM t", want: true},
		{name: "nested aggregate max", sql: "SELECT MAX(COALESCE(updated_at, '')) FROM t", want: false},
		{name: "aggregate max", sql: "SELECT MAX(updated_at) FROM t", want: false},
		{name: "english match", sql: "validation error messages must match caller-safe text", want: false},
		{name: "english and match", sql: "source and target match", want: false},
		{name: "english on match", sql: "runs on title match", want: false},
		{name: "portable parameterized select", sql: "SELECT id FROM books WHERE id = ?", want: false},
		{name: "postgres upsert", sql: "INSERT INTO t (id) VALUES ($1) ON CONFLICT (id) DO NOTHING", want: false},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := len(sqliteOnlySQLMatches(tc.sql)) > 0; got != tc.want {
				t.Fatalf("sqliteOnlySQLMatches(%q) found match = %v, want %v", tc.sql, got, tc.want)
			}
		})
	}
}

func TestSQLiteOnlySQLScalarMinMaxKeepsMatchSpan(t *testing.T) {
	t.Parallel()

	sql := "SELECT MAX(CAST(updated_at AS INTEGER), ?) FROM t"
	matches := sqliteOnlySQLMatches(sql)
	if len(matches) != 1 {
		t.Fatalf("sqliteOnlySQLMatches returned %d matches, want 1: %#v", len(matches), matches)
	}
	match := matches[0]
	if match.detector != "scalar_minmax" {
		t.Fatalf("detector = %q, want scalar_minmax", match.detector)
	}
	wantText := "MAX(CAST(updated_at AS INTEGER),"
	if match.text != wantText {
		t.Fatalf("text = %q, want %q", match.text, wantText)
	}
	if sql[match.start:match.end] != wantText {
		t.Fatalf("span [%d:%d] = %q, want %q", match.start, match.end, sql[match.start:match.end], wantText)
	}
}

func TestSQLiteOnlySQLMatchesClassifyExactMatches(t *testing.T) {
	t.Parallel()

	matches := sqliteOnlySQLMatches("INSERT OR REPLACE INTO t (id) VALUES (?); SELECT unixepoch()")
	if len(matches) != 2 {
		t.Fatalf("sqliteOnlySQLMatches returned %d matches, want 2: %#v", len(matches), matches)
	}

	want := []sqliteOnlySQLMatch{
		{detector: "insert_or_conflict", text: "INSERT OR REPLACE"},
		{detector: "unixepoch", text: "unixepoch("},
	}
	for i, expected := range want {
		if matches[i].detector != expected.detector || matches[i].text != expected.text {
			t.Fatalf("match #%d = (%q, %q), want (%q, %q)", i, matches[i].detector, matches[i].text, expected.detector, expected.text)
		}
	}
}

func TestSQLiteOnlyAllowlistSnippetDoesNotExemptWholeLiteral(t *testing.T) {
	t.Parallel()

	value := "WHERE b.language COLLATE NOCASE = ? AND created_at > unixepoch()"
	matches := sqliteOnlySQLMatches(value)
	if len(matches) != 2 {
		t.Fatalf("sqliteOnlySQLMatches returned %d matches, want 2: %#v", len(matches), matches)
	}

	snippet := "b.language COLLATE NOCASE = ?"
	if !matchIsInsideSnippet(value, matches[0], snippet) {
		t.Fatalf("first match %q should be covered by snippet %q", matches[0].text, snippet)
	}
	if matchIsInsideSnippet(value, matches[1], snippet) {
		t.Fatalf("second match %q should not be covered by snippet %q", matches[1].text, snippet)
	}
}

func sqliteOnlySQLMatches(sql string) []sqliteOnlySQLMatch {
	indexes := sqliteOnlySQLPattern.FindAllStringIndex(sql, -1)
	matches := make([]sqliteOnlySQLMatch, 0, len(indexes))
	for _, index := range indexes {
		text := sql[index[0]:index[1]]
		matches = append(matches, sqliteOnlySQLMatch{
			detector: sqliteOnlySQLDetectorName(text),
			text:     text,
			start:    index[0],
			end:      index[1],
		})
	}
	matches = append(matches, sqliteOnlyScalarMinMaxMatches(sql)...)
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].start < matches[j].start
	})
	return matches
}

func sqliteOnlySQLDetectorName(match string) string {
	for _, detector := range sqliteOnlySQLDetectors {
		if detector.re == nil {
			continue
		}
		if detector.re.MatchString(match) {
			return detector.name
		}
	}
	return "unknown"
}

func sqliteOnlySQLDetectorExists(name string) bool {
	for _, detector := range sqliteOnlySQLDetectors {
		if detector.name == name {
			return true
		}
	}
	return false
}

func sqliteOnlyScalarMinMaxMatches(sql string) []sqliteOnlySQLMatch {
	matches := []sqliteOnlySQLMatch{}
	for i := 0; i < len(sql); i++ {
		nameEnd, ok := sqliteMinMaxCallNameEnd(sql, i)
		if !ok {
			continue
		}
		open := skipSQLSpace(sql, nameEnd)
		if open >= len(sql) || sql[open] != '(' {
			continue
		}
		comma, ok := topLevelSQLCommaInCall(sql, open)
		if !ok {
			continue
		}
		matches = append(matches, sqliteOnlySQLMatch{
			detector: "scalar_minmax",
			text:     sql[i : comma+1],
			start:    i,
			end:      comma + 1,
		})
		i = comma
	}
	return matches
}

func sqliteMinMaxCallNameEnd(sql string, start int) (int, bool) {
	if start > 0 && isSQLIdentifierByte(sql[start-1]) {
		return 0, false
	}
	if start+3 > len(sql) {
		return 0, false
	}
	name := sql[start : start+3]
	if !strings.EqualFold(name, "MAX") && !strings.EqualFold(name, "MIN") {
		return 0, false
	}
	if start+3 < len(sql) && isSQLIdentifierByte(sql[start+3]) {
		return 0, false
	}
	return start + 3, true
}

func topLevelSQLCommaInCall(sql string, open int) (int, bool) {
	depth := 0
	for i := open; i < len(sql); i++ {
		switch sql[i] {
		case '\'':
			i = skipSQLSingleQuoted(sql, i)
		case '"':
			i = skipSQLDoubleQuoted(sql, i)
		case '[':
			i = skipSQLBracketQuoted(sql, i)
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return 0, false
			}
		case ',':
			if depth == 1 {
				return i, true
			}
		}
	}
	return 0, false
}

func skipSQLSingleQuoted(sql string, start int) int {
	for i := start + 1; i < len(sql); i++ {
		if sql[i] != '\'' {
			continue
		}
		if i+1 < len(sql) && sql[i+1] == '\'' {
			i++
			continue
		}
		return i
	}
	return len(sql) - 1
}

func skipSQLDoubleQuoted(sql string, start int) int {
	for i := start + 1; i < len(sql); i++ {
		if sql[i] != '"' {
			continue
		}
		if i+1 < len(sql) && sql[i+1] == '"' {
			i++
			continue
		}
		return i
	}
	return len(sql) - 1
}

func skipSQLBracketQuoted(sql string, start int) int {
	for i := start + 1; i < len(sql); i++ {
		if sql[i] == ']' {
			return i
		}
	}
	return len(sql) - 1
}

func skipSQLSpace(sql string, start int) int {
	for start < len(sql) {
		switch sql[start] {
		case ' ', '\t', '\n', '\r', '\f':
			start++
		default:
			return start
		}
	}
	return start
}

func isSQLIdentifierByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

func matchIsInsideSnippet(value string, match sqliteOnlySQLMatch, snippet string) bool {
	for start := strings.Index(value, snippet); start >= 0; {
		end := start + len(snippet)
		if start <= match.start && match.end <= end {
			return true
		}

		next := strings.Index(value[start+1:], snippet)
		if next < 0 {
			return false
		}
		start += 1 + next
	}
	return false
}
