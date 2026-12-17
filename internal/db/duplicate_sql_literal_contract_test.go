package db

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// sqlStatementPrefixPattern matches a SQL statement keyword ONLY at the very
// start of a literal's statement head, case-insensitively. The head is the
// trimmed literal after sqlStatementHead skips any leading SQL comments
// (`-- ...`, `/* ... */`) and `(` characters; a literal is treated as SQL only
// when that head STARTS WITH one of these keywords — not merely when it contains
// one. The leading anchor is what keeps the duplicate-literal contract
// low-false-positive: ordinary multi-line prose, doc-comment templates, regexes,
// or JSON fixtures that merely mention words like "update" or "with" mid-text
// are not classified as SQL. The trailing `\b` prevents identifier prefixes such
// as "SELECTED" or "DELETED" from matching.
var sqlStatementPrefixPattern = regexp.MustCompile(`(?i)^(SELECT|INSERT|UPDATE|DELETE|WITH)\b`)

// sqlWhitespaceRunPattern collapses any run of whitespace (spaces, tabs,
// newlines) to a single space so two literals that differ only in indentation
// or line wrapping normalize to the same key. This is what lets the contract
// catch near-verbatim duplicates that gofmt re-indented differently.
var sqlWhitespaceRunPattern = regexp.MustCompile(`\s+`)

// normalizeSQLLiteral lower-bounds two SQL literals to a single comparable form:
// internal whitespace runs collapse to one space and surrounding whitespace is
// trimmed. It is intentionally NOT case-folding or comment-stripping — keeping
// the comparison conservative means it only flags genuine textual duplicates,
// not coincidentally-similar statements.
func normalizeSQLLiteral(s string) string {
	return strings.TrimSpace(sqlWhitespaceRunPattern.ReplaceAllString(s, " "))
}

// sqlStatementHead returns the portion of a raw literal that should be tested
// against sqlStatementPrefixPattern: leading whitespace plus any leading SQL
// line comments (`-- ... \n`), SQL block comments (`/* ... */`, possibly
// multi-line), and leading `(` characters are stripped, in a loop, until none
// of those remain at the front. This lets the detector recognize real SQL whose
// literal opens with a comment banner or parenthesized sub-select
// (e.g. `(SELECT ...) UNION (SELECT ...)`) before the statement keyword.
//
// It deliberately strips ONLY SQL comments (`--`, `/* */`). Go/JS `//` line
// comments are NOT stripped, so a literal that opens with `//` (such as the
// codegen template in cmd/generate-settings-registry/gen.go) keeps its `//`
// head and stays classified as non-SQL. An unterminated `/*` block comment
// stops the loop (the head is whatever remains), which is conservative: such a
// malformed literal will not match a statement keyword and is treated as
// non-SQL.
func sqlStatementHead(raw string) string {
	head := strings.TrimLeft(raw, " \t\r\n")
	for {
		switch {
		case strings.HasPrefix(head, "--"):
			if i := strings.IndexByte(head, '\n'); i >= 0 {
				head = head[i+1:]
			} else {
				head = ""
			}
		case strings.HasPrefix(head, "/*"):
			end := strings.Index(head[2:], "*/")
			if end < 0 {
				// Unterminated block comment: stop; remaining head will not
				// match a statement keyword, so the literal stays non-SQL.
				return strings.TrimLeft(head, " \t\r\n")
			}
			head = head[2+end+2:]
		case strings.HasPrefix(head, "("):
			head = head[1:]
		default:
			return strings.TrimLeft(head, " \t\r\n")
		}
		head = strings.TrimLeft(head, " \t\r\n")
	}
}

// isMultiLineSQLLiteral reports whether a raw (already-unquoted) string literal
// is both multi-line (contains a newline) AND looks like SQL. A literal "looks
// like SQL" only when its statement head (its trimmed text after skipping any
// leading SQL comments and `(`; see sqlStatementHead) STARTS WITH a statement
// keyword (SELECT/INSERT/UPDATE/DELETE/WITH) — containing a keyword mid-prose is
// not enough. Single-line literals are ignored because the dangerous,
// drift-prone duplication this contract targets is the multi-line, logic-bearing
// kind (multi-condition guards, INSERT column lists, INSERT...SELECT).
// Single-line projections are cheap to read and low-risk, so they stay out of
// scope to avoid false positives.
func isMultiLineSQLLiteral(raw string) bool {
	if !strings.Contains(raw, "\n") {
		return false
	}
	return sqlStatementPrefixPattern.MatchString(sqlStatementHead(raw))
}

type sqlLiteralOccurrence struct {
	file string
	line int
}

// collectDuplicateSQLLiterals parses each path with go/parser, collects every
// raw backtick string literal that is multi-line AND looks like SQL, normalizes
// its whitespace, and returns the map of normalized-key -> occurrences for any
// key seen two or more times. Only literal NODES are counted: a shared const
// declaration is one BasicLit, so referencing it from N call sites collapses to
// a single occurrence and is never reported. This is the single aggregation
// seam shared by both the repo-wide contract test and the detector unit test so
// a future refactor cannot drift the two apart.
func collectDuplicateSQLLiterals(paths []string) (map[string][]sqlLiteralOccurrence, error) {
	occurrences := make(map[string][]sqlLiteralOccurrence)
	for _, path := range paths {
		fset := token.NewFileSet()
		fileAST, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if parseErr != nil {
			return nil, fmt.Errorf("parser.ParseFile(%q): %w", path, parseErr)
		}

		ast.Inspect(fileAST, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			// Only raw backtick literals can carry a real newline; this also
			// skips interpreted-string escapes like "\n" that are not the
			// multi-line SQL the contract targets.
			if !strings.HasPrefix(lit.Value, "`") {
				return true
			}
			value, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if !isMultiLineSQLLiteral(value) {
				return true
			}
			key := normalizeSQLLiteral(value)
			pos := fset.Position(lit.Pos())
			occurrences[key] = append(occurrences[key], sqlLiteralOccurrence{
				file: filepath.Base(pos.Filename),
				line: pos.Line,
			})
			return true
		})
	}

	duplicates := make(map[string][]sqlLiteralOccurrence)
	for key, occ := range occurrences {
		if len(occ) < 2 {
			continue
		}
		sort.Slice(occ, func(i, j int) bool {
			if occ[i].file != occ[j].file {
				return occ[i].file < occ[j].file
			}
			return occ[i].line < occ[j].line
		})
		duplicates[key] = occ
	}
	return duplicates, nil
}

// repoRootFromTestFile walks up from this test file's directory until it finds a
// directory containing go.mod, returning that directory. This is more robust
// than a fixed `../..` hop and keeps the test correct if the file ever moves.
func repoRootFromTestFile(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(thisFile)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate repo root (no go.mod) walking up from %q", filepath.Dir(thisFile))
		}
		dir = parent
	}
}

// TestNoDuplicateMultiLineSQLLiterals walks EVERY non-test Go file in the
// repository, collects raw backtick string literals that are multi-line AND
// look like SQL (statement head starting with SELECT/INSERT/UPDATE/DELETE/WITH,
// where the head is the trimmed literal after skipping any leading SQL comments
// `-- ...`/`/* ... */` and `(` characters; Go/JS `//` comments are NOT skipped,
// so a `//`-prefixed literal stays non-SQL), normalizes their whitespace, and
// fails when any normalized literal appears two or more times across the
// codebase. A verbatim (modulo formatting) duplicate of
// a logic-bearing SQL statement is a drift hazard: a fix to one copy can
// silently miss the others. The remedy is the single-source-of-truth pattern
// already used in internal/db — a shared const (e.g. identity.go's
// insertSessionReturningIDSQL) or a private helper (e.g.
// UserRepository.deactivateGuardingLastActiveAdmin) that both call sites share.
//
// Scope and limits (kept honest so the contract does not over-promise):
//   - ENFORCED: byte-identical (whitespace-normalized) MULTI-LINE backtick SQL
//     STATEMENT literals — those whose statement head starts with a statement
//     keyword (the head skips leading SQL comments `-- ...`/`/* ... */` and `(`
//     before testing the keyword) — in non-test production .go files MUST have a
//     single source of truth; duplicates fail.
//   - OUT OF SCOPE: (1) SQL assembled via string concatenation or fmt.Sprintf
//     (only standalone backtick literals are inspected); (2) near-duplicate
//     column projections that differ only by a WHERE clause (those are guarded
//     at runtime by scan column-count mismatches, not by this contract);
//     (3) _test.go fixtures, which legitimately duplicate SQL and would be
//     fragile to scan.
//
// Why this is robust rather than fragile: it parses with go/parser + AST and
// reads token positions (per repo rule 17) instead of lexically scanning braces
// or strings, so comments and string contents cannot confuse it; it walks via
// testutil.WalkGoSourceFiles (per rule 23) so the canonical skip list (vendor,
// web/node_modules, dotfile dirs, …) stays authoritative; and it considers ONLY
// raw backtick literals that are both multi-line and SQL-statement-prefixed,
// which keeps the surface small and the false-positive rate near zero. Only
// literal NODES are counted, so a shared const referenced from N call sites
// collapses N copies to one.
func TestNoDuplicateMultiLineSQLLiterals(t *testing.T) {
	t.Parallel()

	repoRoot := repoRootFromTestFile(t)
	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{})

	duplicates, err := collectDuplicateSQLLiterals(files)
	if err != nil {
		t.Fatal(err)
	}

	var violations []string
	for key, occ := range duplicates {
		locs := make([]string, 0, len(occ))
		for _, o := range occ {
			locs = append(locs, o.file+":"+strconv.Itoa(o.line))
		}
		violations = append(violations,
			"duplicated SQL literal ("+strconv.Itoa(len(occ))+" copies) at "+
				strings.Join(locs, ", ")+": "+firstLine(key))
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"multi-line SQL statement literals duplicated across non-test Go files:\n%s\n\n"+
				"Fix: hoist the SQL into a single source of truth and reference it from every "+
				"call site — a shared const (see identity.go insertSessionReturningIDSQL) or a "+
				"private helper that owns the SQL plus its bound-parameter order (see "+
				"UserRepository.deactivateGuardingLastActiveAdmin). A verbatim duplicate is a "+
				"drift hazard: a future fix can land on one copy but not the other.",
			strings.Join(violations, "\n"),
		)
	}
}

// TestDuplicateSQLLiteralDetectorLogic proves the detector's own predicate,
// normalizer, and aggregation behave as designed: it classifies a literal as SQL
// only when its statement head STARTS WITH a statement keyword — where the head
// skips leading SQL comments (`-- ...`, `/* ... */`) and `(` but NOT Go/JS `//`
// comments (so a `//`-prefixed literal stays non-SQL), and so prose merely
// containing "update"/"with" is not SQL — ignores single-line literals, treats
// whitespace-only formatting differences as the same literal while keeping
// genuinely-distinct statements distinct, and — exercising the SAME
// collectDuplicateSQLLiterals seam the contract uses — reports duplicated
// multi-line SQL while leaving unique literals and identifier references (a
// shared const used from N sites is one literal node) alone. Per repo rule 19,
// contract tests carry their own unit coverage so a future refactor of the
// predicate cannot silently disarm the contract.
func TestDuplicateSQLLiteralDetectorLogic(t *testing.T) {
	t.Parallel()

	t.Run("isMultiLineSQLLiteral", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name string
			raw  string
			want bool
		}{
			{
				name: "multi-line SELECT is SQL",
				raw:  "\n\t\tSELECT id\n\t\tFROM users\n\t\tWHERE id = ?",
				want: true,
			},
			{
				name: "multi-line INSERT is SQL",
				raw:  "\n\t\tINSERT INTO users (id)\n\t\tVALUES (?)",
				want: true,
			},
			{
				name: "multi-line WITH CTE is SQL",
				raw:  "\n\t\tWITH ranked AS (SELECT id FROM t)\n\t\tSELECT * FROM ranked",
				want: true,
			},
			{
				name: "leading SQL line comment before SELECT is SQL",
				raw:  "-- pick active users\nSELECT id\nFROM users\nWHERE active = ?",
				want: true,
			},
			{
				name: "leading SQL block comment before UPDATE is SQL",
				raw:  "/* bump status */\nUPDATE users\nSET status = ?\nWHERE id = ?",
				want: true,
			},
			{
				name: "leading multi-line SQL block comment before INSERT is SQL",
				raw:  "/* multi\n   line\n   note */\nINSERT INTO users (id)\nVALUES (?)",
				want: true,
			},
			{
				name: "leading parens before SELECT is SQL",
				raw:  "(SELECT id FROM a)\nUNION\n(SELECT id FROM b)",
				want: true,
			},
			{
				name: "mixed leading comment and parens before SELECT is SQL",
				raw:  "-- union of both\n( (SELECT id FROM a)\nUNION (SELECT id FROM b) )",
				want: true,
			},
			{
				name: "leading Go-style // comment is NOT SQL",
				raw:  "// AUTO-GENERATED — do not edit\n// regenerate via make gen\nexport const x = 1",
				want: false,
			},
			{
				name: "// comment then non-SQL body stays non-SQL even with keywords later",
				raw:  "// notes about update and with\nconst banner = \"x\"\nreturn banner",
				want: false,
			},
			{
				name: "unterminated block comment is NOT SQL",
				raw:  "/* never closed\nSELECT id FROM users\nWHERE id = ?",
				want: false,
			},
			{
				name: "single-line SQL is ignored",
				raw:  "SELECT id FROM users WHERE id = ?",
				want: false,
			},
			{
				name: "multi-line non-SQL prose is ignored",
				raw:  "this is a\nmulti-line string\nthat has no statement keyword",
				want: false,
			},
			{
				name: "prose merely containing UPDATE mid-text is not SQL",
				raw:  "we will\nUPDATE the cache and reconcile WITH the source\nlater on",
				want: false,
			},
			{
				name: "prose merely containing WITH mid-text is not SQL",
				raw:  "reconcile the rows\nWITH the upstream provider\nbefore returning",
				want: false,
			},
			{
				name: "keyword as identifier substring does not match",
				raw:  "the rows were\nSELECTED and DELETED\nby the operator",
				want: false,
			},
			{
				name: "leading SELECTED prefix does not match",
				raw:  "SELECTED rows are\nlogged here\nfor auditing",
				want: false,
			},
			{
				name: "empty string is ignored",
				raw:  "",
				want: false,
			},
		}
		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				if got := isMultiLineSQLLiteral(tc.raw); got != tc.want {
					t.Fatalf("isMultiLineSQLLiteral(%q) = %v, want %v", tc.raw, got, tc.want)
				}
			})
		}
	})

	t.Run("normalizeSQLLiteral collapses whitespace", func(t *testing.T) {
		t.Parallel()
		a := "\n\t\tUPDATE users\n\t\tSET status = ?\n\t\tWHERE id = ?"
		b := "UPDATE users   SET status = ?\n WHERE id = ?"
		if normalizeSQLLiteral(a) != normalizeSQLLiteral(b) {
			t.Fatalf("normalizeSQLLiteral did not collapse formatting difference:\n  %q\n  %q",
				normalizeSQLLiteral(a), normalizeSQLLiteral(b))
		}
		distinct := "UPDATE users SET status = ? WHERE id = ? AND status = ?"
		if normalizeSQLLiteral(a) == normalizeSQLLiteral(distinct) {
			t.Fatalf("normalizeSQLLiteral collapsed two genuinely different statements")
		}
	})

	t.Run("collectDuplicateSQLLiterals over synthetic source files", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			// src is a complete Go source file body written to a temp dir and
			// parsed by the SAME aggregation code the contract test uses.
			src string
			// wantDupFirstLines is the set of firstLine(key) values expected to
			// be reported as duplicate groups (order-independent).
			wantDupFirstLines []string
		}{
			{
				name: "duplicated multi-line SQL literal IS reported",
				src: "package x\n" +
					"const a = `\n\tUPDATE users\n\tSET status = ?\n\tWHERE id = ?`\n" +
					"const b = `UPDATE users SET status = ?   WHERE id = ?\n`\n",
				wantDupFirstLines: []string{"UPDATE users SET status = ? WHERE id = ?"},
			},
			{
				name: "unique multi-line SQL literal is NOT reported",
				src: "package x\n" +
					"const a = `\n\tSELECT id FROM users\n\tWHERE id = ?`\n" +
					"const b = `\n\tSELECT name FROM authors\n\tWHERE id = ?`\n",
				wantDupFirstLines: nil,
			},
			{
				name: "shared const referenced from N sites counts as ONE occurrence",
				src: "package x\n" +
					"const shared = `\n\tUPDATE users\n\tSET status = ?\n\tWHERE id = ?`\n" +
					"func f() string { return shared }\n" +
					"func g() string { return shared }\n" +
					"func h() string { return shared }\n",
				wantDupFirstLines: nil,
			},
			{
				name: "single-line SQL duplicated is out of scope",
				src: "package x\n" +
					"const a = `SELECT 1 FROM users WHERE id = ?`\n" +
					"const b = `SELECT 1 FROM users WHERE id = ?`\n",
				wantDupFirstLines: nil,
			},
			{
				name: "multi-line non-SQL prose duplicated is out of scope",
				src: "package x\n" +
					"const a = `a multi-line\nnon-sql string`\n" +
					"const b = `a multi-line\nnon-sql string`\n",
				wantDupFirstLines: nil,
			},
			{
				name: "prose containing UPDATE mid-text duplicated is out of scope",
				src: "package x\n" +
					"const a = `we will\nUPDATE the cache WITH the source\nlater`\n" +
					"const b = `we will\nUPDATE the cache WITH the source\nlater`\n",
				wantDupFirstLines: nil,
			},
			{
				name: "duplicated SQL behind leading line comment IS reported",
				src: "package x\n" +
					"const a = `-- pick active\n\tSELECT id FROM users\n\tWHERE active = ?`\n" +
					"const b = `-- pick active\nSELECT id FROM users WHERE active = ?`\n",
				wantDupFirstLines: []string{"-- pick active SELECT id FROM users WHERE active = ?"},
			},
			{
				name: "duplicated SQL behind leading block comment IS reported",
				src: "package x\n" +
					"const a = `/* c */\n\tUPDATE users\n\tSET status = ?\n\tWHERE id = ?`\n" +
					"const b = `/* c */\nUPDATE users SET status = ? WHERE id = ?`\n",
				wantDupFirstLines: []string{"/* c */ UPDATE users SET status = ? WHERE id = ?"},
			},
			{
				name: "duplicated parenthesized UNION select IS reported",
				src: "package x\n" +
					"const a = `(SELECT id FROM a)\n\tUNION\n\t(SELECT id FROM b)`\n" +
					"const b = `(SELECT id FROM a) UNION (SELECT id FROM b)\n`\n",
				wantDupFirstLines: []string{"(SELECT id FROM a) UNION (SELECT id FROM b)"},
			},
			{
				name: "duplicated // Go-comment non-SQL literal is out of scope",
				src: "package x\n" +
					"const a = `// AUTO-GENERATED\n// do not edit\nexport const x = 1`\n" +
					"const b = `// AUTO-GENERATED\n// do not edit\nexport const x = 1`\n",
				wantDupFirstLines: nil,
			},
		}

		for _, tc := range cases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				path := filepath.Join(dir, "src.go")
				if err := os.WriteFile(path, []byte(tc.src), 0o600); err != nil {
					t.Fatalf("writing synthetic source: %v", err)
				}
				dups, err := collectDuplicateSQLLiterals([]string{path})
				if err != nil {
					t.Fatalf("collectDuplicateSQLLiterals: %v", err)
				}
				got := make([]string, 0, len(dups))
				for key := range dups {
					got = append(got, firstLine(key))
				}
				sort.Strings(got)
				want := append([]string(nil), tc.wantDupFirstLines...)
				sort.Strings(want)
				if len(got) != len(want) {
					t.Fatalf("duplicate groups = %q, want %q", got, want)
				}
				for i := range got {
					if got[i] != want[i] {
						t.Fatalf("duplicate groups = %q, want %q", got, want)
					}
				}
			})
		}
	})
}
