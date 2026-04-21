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

// Limitation: this check operates on a single string-literal node at a
// time. SQL built by concatenating multiple literals (via strings.Builder,
// fmt.Sprintf, or "..."+"...") can smuggle a LIMIT past the check if the
// LIMIT lives in a literal that does not also carry ORDER BY. The codebase
// does not currently build SQL that way for LIMIT queries (verified: only
// dynamic ORDER BY is appended before LIMIT in books.go:282, and that
// literal is explicitly allowlisted below). Extend this check if that
// pattern is ever introduced — for example by hashing the concatenated
// SQL produced by a given builder and checking the hashed form as a
// whole — rather than trusting the single-literal scan to prove
// determinism on its own.

// limitPattern matches a bare SQL LIMIT clause: "LIMIT <number>" or "LIMIT ?".
// Case-insensitive and anchored with a leading \b on LIMIT so identifiers like
// LIMITLESS or SLIMIT do not trip the check. The `?` placeholder branch omits
// a trailing \b because `?` is itself a non-word character and the regex word
// boundary would require a word character on one side. Paired with
// orderByPattern to decide whether a query result order is deterministic.
var limitPattern = regexp.MustCompile(`(?i)\bLIMIT\s+\d+\b|\bLIMIT\s+\?`)

// orderByPattern detects an ORDER BY clause anywhere in the same literal.
var orderByPattern = regexp.MustCompile(`(?i)\bORDER\s+BY\b`)

// limitOrderAllowEntry matches a string literal where LIMIT without ORDER BY
// is provably deterministic (for example, a lookup by a UNIQUE key). The
// canonical form is a unique substring of the exempt literal; matching on
// substring (rather than "file:line") survives any edit that shifts line
// numbers and makes the exemption describe the SQL itself instead of its
// address. Entries are matched case-sensitively against the raw literal.
type limitOrderAllowEntry struct {
	snippet string
	reason  string
}

// limitOrderAllowList enumerates every string literal that contains a LIMIT
// clause without an ORDER BY clause but is nevertheless deterministic. Keep
// this list small: if adding ORDER BY is free (index-backed) prefer that over
// adding an allowlist entry. Every entry is matched by substring against the
// raw literal text and must carry a short reason. Keep the substring as
// specific as possible so a future literal with a similar prefix cannot
// accidentally become exempt. If after scanning any entry matched zero
// literals, the test fails so stale entries cannot linger.
var limitOrderAllowList = []limitOrderAllowEntry{
	{
		// books.go: the ListBooks query builder writes " LIMIT ? OFFSET ?"
		// as a standalone literal because the ORDER BY has already been
		// appended to the same strings.Builder on a prior WriteString call.
		// Matching on the exact literal text keeps the exemption narrow:
		// every other LIMIT-bearing literal in the tree embeds ORDER BY
		// in the same literal (and therefore does not even reach the
		// allowlist).
		snippet: ` LIMIT ? OFFSET ?`,
		reason:  "ListBooks query builder: ORDER BY is appended to the same strings.Builder earlier in the query construction; the trailing standalone literal carries only the LIMIT clause.",
	},
	{
		// editions.go UpsertByBookSourceFormat: the lookup filters on the
		// (book_id, source_id, canonical-format) key set enforced by the
		// partial UNIQUE index from migration 022, so the LIMIT 1 is
		// deterministic by construction. The COALESCE(NULLIF(TRIM(format),
		// ''), 'other') expression is unique to this query and will not
		// collide with any other LIMIT-bearing literal in the tree.
		snippet: `COALESCE(NULLIF(TRIM(format), ''), 'other') = ?`,
		reason:  "UpsertByBookSourceFormat lookup uses the (book_id, source_id, format) partial UNIQUE index from migration 022, so LIMIT 1 is deterministic by construction.",
	},
}

// TestSQLLimitRequiresOrderBy walks every non-test Go file under internal/,
// extracts every backtick and double-quoted string literal, and fails the
// test when it finds a SQL "LIMIT" clause that is not paired with an
// "ORDER BY" clause in the same literal (absent an allowlist entry).
// Prevents a future query from shipping a non-deterministic pagination or
// single-row lookup by forgetting the ORDER BY clause.
func TestSQLLimitRequiresOrderBy(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	internalRoot := filepath.Join(repoRoot, "internal")

	for i, entry := range limitOrderAllowList {
		if entry.snippet == "" {
			t.Fatalf("allowlist entry #%d missing snippet", i)
		}
		if entry.reason == "" {
			t.Fatalf("allowlist entry %q missing reason", entry.snippet)
		}
	}
	// hits tracks which allowlist entries were actually consulted. After
	// the scan, any entry with zero hits is stale — the exempt literal
	// has been edited away — and must be removed from the allowlist so
	// the file does not accumulate dead exemptions.
	hits := make([]int, len(limitOrderAllowList))

	var violations []string

	files := testutil.WalkGoSourceFiles(t, []string{internalRoot}, testutil.WalkOptions{})
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, parseErr := parser.ParseFile(fset, path, nil, parser.ParseComments)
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
			if !limitPattern.MatchString(value) {
				return true
			}
			if orderByPattern.MatchString(value) {
				return true
			}
			// Substring match against the allowlist: if any entry's snippet
			// appears in this literal, the literal is exempt. Walking every
			// entry (rather than returning on first match) keeps hit-counting
			// honest when two entries would both cover the same literal.
			exempt := false
			for i := range limitOrderAllowList {
				if strings.Contains(value, limitOrderAllowList[i].snippet) {
					hits[i]++
					exempt = true
				}
			}
			if exempt {
				return true
			}
			pos := fset.Position(lit.Pos())
			snippet := firstLine(value)
			violations = append(violations,
				pos.String()+`: SQL "LIMIT" without "ORDER BY": `+snippet)
			return true
		})
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"SQL LIMIT-without-ORDER-BY contract violations:\n%s\n\nFix: add a deterministic ORDER BY clause to the query, or add the file to limitOrderAllowList with a reason.",
			strings.Join(violations, "\n"),
		)
	}

	var stale []string
	for i, count := range hits {
		if count == 0 {
			stale = append(stale, limitOrderAllowList[i].snippet)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf(
			"limitOrderAllowList entries matched zero literals (allowlist entry stale — remove it):\n%s",
			strings.Join(stale, "\n"),
		)
	}
}

// TestSQLLimitContractRegexSmoke keeps the detector regexes honest against a
// few in-line fixtures so a future regex refactor cannot silently disarm the
// contract test. Kept alongside the main test so the intent is immediate.
func TestSQLLimitContractRegexSmoke(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		sql        string
		wantLimit  bool
		wantOrder  bool
		wantCaught bool // true when the lint should flag this snippet
	}{
		{
			name:       "LIMIT with number, no ORDER BY",
			sql:        "SELECT id FROM t WHERE x = ? LIMIT 1",
			wantLimit:  true,
			wantOrder:  false,
			wantCaught: true,
		},
		{
			name:       "LIMIT with ? placeholder, no ORDER BY",
			sql:        "SELECT id FROM t WHERE x = ? LIMIT ?",
			wantLimit:  true,
			wantOrder:  false,
			wantCaught: true,
		},
		{
			name:       "LIMIT with ORDER BY (same literal)",
			sql:        "SELECT id FROM t WHERE x = ? ORDER BY id ASC LIMIT 1",
			wantLimit:  true,
			wantOrder:  true,
			wantCaught: false,
		},
		{
			name:       "multi-line LIMIT with multi-line ORDER BY",
			sql:        "SELECT id\n  FROM t\n WHERE x = ?\n ORDER BY\n       id ASC\n LIMIT 1",
			wantLimit:  true,
			wantOrder:  true,
			wantCaught: false,
		},
		{
			name:       "no LIMIT",
			sql:        "SELECT id FROM t ORDER BY id",
			wantLimit:  false,
			wantOrder:  true,
			wantCaught: false,
		},
		{
			name:       "LIMIT as identifier substring must not match",
			sql:        "SELECT id FROM LIMITLESS WHERE x = 1",
			wantLimit:  false,
			wantOrder:  false,
			wantCaught: false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotLimit := limitPattern.MatchString(tc.sql)
			if gotLimit != tc.wantLimit {
				t.Fatalf("limitPattern.MatchString(%q) = %v, want %v", tc.sql, gotLimit, tc.wantLimit)
			}
			gotOrder := orderByPattern.MatchString(tc.sql)
			if gotOrder != tc.wantOrder {
				t.Fatalf("orderByPattern.MatchString(%q) = %v, want %v", tc.sql, gotOrder, tc.wantOrder)
			}
			gotCaught := gotLimit && !gotOrder
			if gotCaught != tc.wantCaught {
				t.Fatalf("contract caught = %v, want %v for %q", gotCaught, tc.wantCaught, tc.sql)
			}
		})
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i]) + " ..."
	}
	if len(s) > 120 {
		return s[:120] + "..."
	}
	return s
}
