package db

import (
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

// wherePattern detects a WHERE clause anywhere in the same literal.
var wherePattern = regexp.MustCompile(`(?i)\bWHERE\b`)

// stableIDOrderTermPattern matches a bare final ORDER BY term that is unique
// across the result set. Expressions such as "id % 10" must not match.
var stableIDOrderTermPattern = regexp.MustCompile(`(?i)^(([[:alpha:]_][[:alnum:]_]*)\.)?id(\s+(ASC|DESC))?$`)

// disjunctivePredicatePattern detects broadening OR predicates. The
// relationship-key exception is intentionally conservative: a parent-id
// equality plus narrowing AND predicates can prove uniqueness, but OR can make
// book_id repeat across parents under normal SQL precedence.
var disjunctivePredicatePattern = regexp.MustCompile(`(?i)\bOR\b`)

// The unique storage_key is the cursor and ordering key for the private
// staging scans. Match only the single-table queries with that ordering.
var stableUploadCursorQueryPattern = regexp.MustCompile(
	`(?i)^\s*SELECT\s+storage_key\s+FROM\s+upload_sessions\s+WHERE\s+storage_key\s*>\s*\?\s+AND\s+(?:` +
		`discarded_at\s+IS\s+NULL|` +
		`status\s*=\s*'uploaded'\s+AND\s+epub_title\s*=\s*''\s+AND\s+purge_requested_at\s+IS\s+NULL|` +
		`status\s*=\s*'uploaded'\s+AND\s+epub_title\s*<>\s*''\s+AND\s+purge_requested_at\s+IS\s+NULL\s+AND\s+scan_status\s+IN\s*\('',\s*'scanning',\s*'failed'\)\s+AND\s+\(\?\s+OR\s+scan_status\s*=\s*''\)` +
		`)\s+ORDER\s+BY\s+storage_key\s+LIMIT\s+\?\s*$`)

type stableRelationshipTieBreaker struct {
	orderTerm       *regexp.Regexp
	table           *regexp.Regexp
	parentPredicate *regexp.Regexp
}

var stableRelationshipTieBreakers = []stableRelationshipTieBreaker{
	{
		// enrichment_job_books has PRIMARY KEY (job_id, book_id), so book_id is
		// unique after filtering to one job_id.
		orderTerm:       regexp.MustCompile(`(?i)^book_id(\s+(ASC|DESC))?$`),
		table:           regexp.MustCompile(`(?i)\bFROM\s+ENRICHMENT_JOB_BOOKS\b`),
		parentPredicate: regexp.MustCompile(`(?is)^\s*(([[:alpha:]_][[:alnum:]_]*)\.)?JOB_ID\s*=\s*\?(\s+AND\b.+)?\s*$`),
	},
	{
		// collection_books has PRIMARY KEY (collection_id, book_id), so book_id
		// is unique after filtering to one collection_id.
		orderTerm:       regexp.MustCompile(`(?i)^book_id(\s+(ASC|DESC))?$`),
		table:           regexp.MustCompile(`(?i)\bFROM\s+COLLECTION_BOOKS\b`),
		parentPredicate: regexp.MustCompile(`(?is)^\s*(([[:alpha:]_][[:alnum:]_]*)\.)?COLLECTION_ID\s*=\s*\?(\s+AND\b.+)?\s*$`),
	},
}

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
		// books.go genericFuzzyTitleAuthorCandidateQueryAndArgs: title and
		// author rank expressions are assembled as dynamic fixed fragments,
		// so the trailing literal starts in the middle of the ORDER BY list.
		// The query orders by fuzzy token-rank, title-length distance,
		// author-length distance, and b.id before applying the hard candidate
		// cap.
		snippet: `ABS(LENGTH(a.name) - ?) ASC,
		         b.id ASC,
		         a.id ASC
		LIMIT ?`,
		reason: "Generic fuzzy title+author candidate prefilter assembles fixed rank fragments before this trailing ORDER BY/LIMIT literal; the final book+author id tie-breaker makes the bounded candidate order deterministic.",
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

func TestSQLLimitOrderByIncludesUniqueTieBreaker(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	internalRoot := filepath.Join(repoRoot, "internal")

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
			if !limitPattern.MatchString(value) || !orderByPattern.MatchString(value) {
				return true
			}
			if stableLimitOrderByHasTieBreaker(value) {
				return true
			}
			pos := fset.Position(lit.Pos())
			violations = append(violations,
				pos.String()+`: SQL "ORDER BY" before "LIMIT" lacks unique tie-breaker: `+firstLine(value))
			return true
		})
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"SQL LIMIT ORDER BY clauses without a unique tie-breaker:\n%s\n\nFix: add a unique final key such as id ASC/DESC so equal-rank pages stay deterministic.",
			strings.Join(violations, "\n"),
		)
	}
}

func TestBookRepositoryListSortFragmentsIncludeTieBreakers(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	booksPath := filepath.Join(filepath.Dir(thisFile), "books.go")
	content, err := os.ReadFile(booksPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) returned unexpected error: %v", booksPath, err)
	}

	required := []string{
		`query.WriteString(" ORDER BY LOWER(b.title) ASC, b.title ASC, b.id ASC")`,
		`query.WriteString(" ORDER BY LOWER(b.title) DESC, b.title DESC, b.id DESC")`,
		`query.WriteString(" ORDER BY b.created_at ASC, b.id ASC")`,
		`query.WriteString(" ORDER BY b.created_at DESC, b.id DESC")`,
		`query.WriteString(" ORDER BY b.updated_at ASC, b.id ASC")`,
		`query.WriteString(" ORDER BY b.updated_at DESC, b.id DESC")`,
		`query.WriteString(" ORDER BY b.id ASC")`,
	}
	for _, want := range required {
		if !strings.Contains(string(content), want) {
			t.Fatalf("%s missing deterministic BookRepository.List sort fragment %q", booksPath, want)
		}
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

func TestSQLLimitOrderTieBreakerRegexSmoke(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
		want bool
	}{
		{
			name: "timestamp only order is unstable",
			sql:  "SELECT id FROM t ORDER BY created_at DESC LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "standalone id tie-breaker",
			sql:  "SELECT id FROM t ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?",
			want: true,
		},
		{
			name: "qualified id tie-breaker",
			sql:  "SELECT b.id FROM books b ORDER BY rank, b.id ASC LIMIT ? OFFSET ?",
			want: true,
		},
		{
			name: "book_id relationship key",
			sql:  "SELECT job_id, book_id FROM enrichment_job_books WHERE job_id=? ORDER BY book_id ASC LIMIT ? OFFSET ?",
			want: true,
		},
		{
			name: "collection book relationship key",
			sql:  "SELECT collection_id, book_id FROM collection_books WHERE collection_id=? ORDER BY created_at ASC, book_id ASC LIMIT ? OFFSET ?",
			want: true,
		},
		{
			name: "collection book relationship key with narrowing predicate",
			sql:  "SELECT collection_id, book_id FROM collection_books WHERE collection_id=? AND created_at >= ? ORDER BY created_at ASC, book_id ASC LIMIT ? OFFSET ?",
			want: true,
		},
		{
			name: "book_id without parent filter is not unique",
			sql:  "SELECT book_id FROM books ORDER BY book_id ASC LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "collection book relationship key with OR parent predicate is not unique",
			sql:  "SELECT book_id FROM collection_books WHERE collection_id=? OR created_at >= ? ORDER BY book_id ASC LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "collection book relationship key with AND plus OR parent predicate is not unique",
			sql:  "SELECT book_id FROM collection_books WHERE collection_id=? AND created_at >= ? OR book_id > ? ORDER BY book_id ASC LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "collection book relationship key with broad parent predicate is not unique",
			sql:  "SELECT book_id FROM collection_books WHERE collection_id IS NOT NULL ORDER BY book_id ASC LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "book_id with broad parent predicate is not unique",
			sql:  "SELECT book_id FROM enrichment_job_books WHERE job_id IS NOT NULL ORDER BY book_id ASC LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "book_id suffix table is not allowlisted",
			sql:  "SELECT book_id FROM enrichment_job_books_archive WHERE job_id=? ORDER BY book_id ASC LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "id expression is not a unique tie-breaker",
			sql:  "SELECT id FROM t ORDER BY id % 10 LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "identifier suffix is not standalone id",
			sql:  "SELECT id FROM t ORDER BY grid DESC LIMIT ? OFFSET ?",
			want: false,
		},
		{
			name: "staging cleanup cursor is unique",
			sql:  "SELECT storage_key FROM upload_sessions WHERE storage_key > ? AND discarded_at IS NULL ORDER BY storage_key LIMIT ?",
			want: true,
		},
		{
			name: "staging validation cursor is unique",
			sql:  "SELECT storage_key FROM upload_sessions WHERE storage_key > ? AND status = 'uploaded' AND epub_title = '' AND purge_requested_at IS NULL ORDER BY storage_key LIMIT ?",
			want: true,
		},
		{
			name: "staging scan cursor is unique",
			sql:  "SELECT storage_key FROM upload_sessions WHERE storage_key > ? AND status = 'uploaded' AND epub_title <> '' AND purge_requested_at IS NULL AND scan_status IN ('', 'scanning', 'failed') AND (? OR scan_status = '') ORDER BY storage_key LIMIT ?",
			want: true,
		},
		{
			name: "other storage keys need their own uniqueness proof",
			sql:  "SELECT storage_key FROM t WHERE storage_key > ? AND discarded_at IS NULL ORDER BY storage_key LIMIT ?",
			want: false,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := stableLimitOrderByHasTieBreaker(tc.sql)
			if got != tc.want {
				t.Fatalf("stableLimitOrderByHasTieBreaker(%q) = %v, want %v", tc.sql, got, tc.want)
			}
		})
	}
}

func stableLimitOrderByHasTieBreaker(sql string) bool {
	orderClause, ok := orderByClause(sql)
	if !ok {
		return false
	}
	term := finalOrderTerm(orderClause)
	if stableIDOrderTermPattern.MatchString(term) || stableUploadCursorQueryPattern.MatchString(sql) {
		return true
	}
	whereClause, ok := whereClauseBeforeOrderBy(sql)
	if !ok {
		return false
	}
	if disjunctivePredicatePattern.MatchString(whereClause) {
		return false
	}
	for _, tieBreaker := range stableRelationshipTieBreakers {
		if tieBreaker.orderTerm.MatchString(term) &&
			tieBreaker.table.MatchString(sql) &&
			tieBreaker.parentPredicate.MatchString(whereClause) {
			return true
		}
	}
	return false
}

func finalOrderTerm(orderClause string) string {
	parts := strings.Split(orderClause, ",")
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(parts[len(parts)-1])
}

func orderByClause(sql string) (string, bool) {
	orderMatch := orderByPattern.FindStringIndex(sql)
	if orderMatch == nil {
		return "", false
	}
	limitMatch := limitPattern.FindStringIndex(sql[orderMatch[1]:])
	if limitMatch == nil {
		return sql[orderMatch[1]:], true
	}
	return sql[orderMatch[1] : orderMatch[1]+limitMatch[0]], true
}

func whereClauseBeforeOrderBy(sql string) (string, bool) {
	whereMatch := wherePattern.FindStringIndex(sql)
	if whereMatch == nil {
		return "", false
	}
	orderMatch := orderByPattern.FindStringIndex(sql[whereMatch[1]:])
	if orderMatch == nil {
		return sql[whereMatch[1]:], true
	}
	return sql[whereMatch[1] : whereMatch[1]+orderMatch[0]], true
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
