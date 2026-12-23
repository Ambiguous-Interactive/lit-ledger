package db

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// Package-level regexes shared by the repo-walk contract test
// (TestOnlyEditionsRepositoryInsertsEditions) and the regex self-test
// (TestEditionsWriteContractRegexesMatchExpectedStatements). Hoisting these
// to package scope pins the patterns so a future refactor that accidentally
// broadens them (e.g. to match nothing) fails the self-test loudly rather
// than silently letting raw writes through.
//
// editionInsertPattern: INSERT / INSERT OR (IGNORE|REPLACE|ROLLBACK|ABORT|
// FAIL) / REPLACE INTO editions, case-insensitive, with flexible whitespace
// between tokens. The trailing \b stops false positives on tables whose
// name begins with "editions" (e.g. editions_history, editions_log).
//
// editionUpdatePattern: UPDATE editions … SET … <col>= where <col> is one
// of the three columns feeding editions_unique_bst (book_id, source_id,
// format). (?s) dotall allows the UPDATE/SET to straddle newlines; the
// [^;]* between SET and <col> tolerates arbitrary intervening
// column-assignment clauses.
//
// Note: SQL comments are NOT filtered. That's intentional — whole-file
// grep is meant to catch commented-out raw SQL that a human reviewer might
// re-enable without remembering the contract.
var (
	editionInsertPattern = regexp.MustCompile(
		`(?i)(INSERT(\s+OR\s+(IGNORE|REPLACE|ROLLBACK|ABORT|FAIL))?|REPLACE)\s+INTO\s+editions\b`,
	)
	editionUpdatePattern = regexp.MustCompile(
		`(?is)UPDATE\s+editions\b[\s\S]*?\bSET\b[^;]*\b(book_id|source_id|format)\s*=`,
	)
)

// TestOnlyEditionsRepositoryInsertsEditions is a repo-walk guardrail that
// pins the dedup-fix contract from migration 021: editions writes funnel
// through EditionsRepository.UpsertByBookSourceFormat exclusively. Raw
// `INSERT INTO editions` (any variant — `OR IGNORE`, `OR REPLACE`,
// `OR ROLLBACK`, `OR ABORT`, `OR FAIL`, or the bare SQLite `REPLACE INTO`
// alias) in production code bypasses the partial UNIQUE index
// editions_unique_bst and reintroduces the duplicate-row class of bug that
// broke migration 021 (two `(book_id, NULL, format)` rows → stamp-pass
// collision → server refuses to start).
//
// The second pattern below catches `UPDATE editions SET …` statements that
// touch any of the three columns feeding the partial UNIQUE index
// (`book_id`, `source_id`, `format`). A hypothetical future contributor
// could reintroduce the same bug via `UPDATE editions SET source_id =
// 'calibre' WHERE book_id = ?` from outside the repo — the UPDATE alone
// skips the upsert's SELECT-first guard and can collide on the UNIQUE
// index, or it can stamp a NULL that a later migration then tries to
// collapse. Centralize all three-column writes in EditionsRepository.
//
// Out of scope: string-concatenation attacks (`"INSERT INTO " + tbl`),
// template-rendered SQL, and reflection-driven writes. These rely on
// human review; the regex layer here is a cheap last-line guardrail
// against the straightforward mistake, not a formal proof of the
// invariant.
//
// Allowed authors of edition writes:
//   - internal/db/editions.go (the canonical repo, owns Create /
//     UpsertByBookSourceFormat / DeleteByBookAndSource)
//   - internal/db/migrations/*.sql (migrations backfill edition rows)
//   - *_test.go (tests legitimately seed edition rows to reproduce
//     on-disk states — tests can never leak into the migration path)
//
// Everything else is forbidden. The test fails the build if a new raw
// INSERT or UPDATE appears anywhere else in the Go or SQL tree under the
// repo root.
//
// Extending the allowlist is a deliberate act: if you need to add a new
// entry, also update invariant 9a in
// .llm/skills/source-connector-contract/SKILL.md and add a CHANGELOG entry
// under ## [Unreleased] explaining the exemption.
func TestOnlyEditionsRepositoryInsertsEditions(t *testing.T) {
	t.Parallel()

	// Locate the repo root relative to this test file: it sits at
	// internal/db/editions_write_contract_test.go, so the root is three
	// parent directories up.
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	// Sanity-check the root — look for a marker file (go.mod) to fail fast
	// on accidental relative-path breakage.
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err != nil {
		t.Fatalf("repo root %q is wrong (no go.mod): %v", repoRoot, err)
	}

	// The allowlist is a set of repo-relative paths permitted to contain
	// edition INSERTs / UPDATEs. Directory-level allowances use a
	// trailing forward slash. editions.go is the canonical repo. This
	// allowlist is intentionally narrow — if you need to extend it, also
	// update invariant 9a in source-connector-contract.md and add a
	// CHANGELOG entry.
	//
	// CROSS-PLATFORM NOTE: All allowlist keys and path comparisons in
	// THIS test use forward-slash form. filepath.Rel returns OS-native
	// separators, so every lookup must normalize via filepath.ToSlash
	// first — otherwise Windows builds with `\` paths never match
	// slash-keyed allowlists. Within this allowlist-lookup code path,
	// do NOT introduce filepath.Separator or filepath.FromSlash.
	// (This rule is scoped to the test's allowlist lookup; it is NOT a
	// repo-wide ban on filepath.Separator / filepath.FromSlash.)
	allowFile := map[string]struct{}{
		"internal/db/editions.go": {},
	}
	allowDir := []string{
		"internal/db/migrations/",
	}
	// editionInsertPattern / editionUpdatePattern are hoisted to
	// package scope so TestEditionsWriteContractRegexesMatchExpectedStatements
	// can exercise them directly. See the package-var doc comment for the
	// full contract.

	// Test files may seed editions freely — they run in isolated
	// SQLite temp DBs and cannot leak into the production ingest
	// path, so the default (tests excluded) drops them from the scan.
	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{
		Extensions: []string{".go", ".sql"},
	})

	for _, path := range files {
		rel, relErr := filepath.Rel(repoRoot, path)
		if relErr != nil {
			t.Fatalf("filepath.Rel(%q, %q): %v", repoRoot, path, relErr)
		}
		// Normalize separators to forward slash for allowlist lookup.
		// rel uses os-native separators on Windows; allowlist keys are
		// forward-slash form. Compare in forward-slash space throughout.
		relKey := filepath.ToSlash(rel)
		if _, ok := allowFile[relKey]; ok {
			continue
		}
		permitted := false
		for _, prefix := range allowDir {
			if strings.HasPrefix(relKey, prefix) {
				permitted = true
				break
			}
		}
		if permitted {
			continue
		}

		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("os.ReadFile(%q): %v", path, err)
		}
		if editionInsertPattern.Match(content) {
			t.Errorf("%s contains a raw `INSERT INTO editions` (or INSERT OR … / REPLACE INTO) statement; edition writes must go through EditionsRepository.UpsertByBookSourceFormat (see .llm/skills/source-connector-contract/SKILL.md invariant 9a)",
				relKey)
		}
		if editionUpdatePattern.Match(content) {
			t.Errorf("%s contains a raw `UPDATE editions SET {book_id|source_id|format} = …` statement; writes to the three columns feeding editions_unique_bst must go through EditionsRepository to stay idempotent (see .llm/skills/source-connector-contract/SKILL.md invariant 9a)",
				relKey)
		}
	}
}

// TestEditionsWriteContractRegexesMatchExpectedStatements pins the correctness
// of editionInsertPattern and editionUpdatePattern themselves. The repo-walk
// contract test above is only as strong as its regexes; a future refactor that
// accidentally broadens or narrows these patterns (e.g. one that makes them
// match nothing) would let the walk pass silently. This sibling test exercises
// both regexes against a table of synthetic SQL strings that cover each
// accepted variant, each boundary case, and each known false-positive to
// reject.
//
// The SQL below is never executed — it's pure input to Match(). SQL comments
// are intentionally NOT filtered by the regexes; the whole-file grep model
// treats commented-out raw SQL as a risk (a reviewer could re-enable it
// without remembering the contract), so the self-test does not assert on
// comment-style inputs.
func TestEditionsWriteContractRegexesMatchExpectedStatements(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		sql        string
		wantInsert bool
		wantUpdate bool
	}{
		// INSERT-family matches.
		{"plain insert", `INSERT INTO editions (col) VALUES (?)`, true, false},
		{"lower-case insert", `insert into editions (col) values (?)`, true, false},
		{"or ignore", `INSERT OR IGNORE INTO editions (...) SELECT ...`, true, false},
		{"or replace", `INSERT OR REPLACE INTO editions (col) VALUES (?)`, true, false},
		{"or rollback", `INSERT OR ROLLBACK INTO editions (col) VALUES (?)`, true, false},
		{"or abort", `INSERT OR ABORT INTO editions (col) VALUES (?)`, true, false},
		{"or fail", `INSERT OR FAIL INTO editions (col) VALUES (?)`, true, false},
		{"replace alias", `REPLACE INTO editions (col) VALUES (?)`, true, false},
		{"extra whitespace", "INSERT    OR    IGNORE    INTO    editions\n(col) VALUES (?)", true, false},

		// INSERT-family non-matches: word-boundary \b must stop
		// lookalike table names.
		{"editions_history not matched", `INSERT INTO editions_history (col) VALUES (?)`, false, false},
		{"book_editions not matched", `INSERT INTO book_editions (col) VALUES (?)`, false, false},

		// UPDATE-family matches.
		{"update source_id", `UPDATE editions SET source_id = 'calibre' WHERE book_id = 1`, false, true},
		{"update book_id", `UPDATE editions SET book_id = 2 WHERE id = 1`, false, true},
		{"update format", `UPDATE editions SET format = 'epub' WHERE id = 1`, false, true},
		{"update multi-line", "UPDATE editions\n   SET source_id = 'x'\n WHERE id = 1", false, true},

		// UPDATE-family non-matches: columns outside the UNIQUE-index
		// constraint set, and different tables.
		{"update is_physical allowed", `UPDATE editions SET is_physical = 1 WHERE id = 1`, false, false},
		{"update created_at allowed", `UPDATE editions SET created_at = 0 WHERE id = 1`, false, false},
		{"editions_log different table", `UPDATE editions_log SET source_id = 'x'`, false, false},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := editionInsertPattern.MatchString(tc.sql); got != tc.wantInsert {
				t.Errorf("editionInsertPattern.MatchString(%q) = %v, want %v", tc.sql, got, tc.wantInsert)
			}
			if got := editionUpdatePattern.MatchString(tc.sql); got != tc.wantUpdate {
				t.Errorf("editionUpdatePattern.MatchString(%q) = %v, want %v", tc.sql, got, tc.wantUpdate)
			}
		})
	}
}
