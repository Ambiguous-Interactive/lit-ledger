#!/usr/bin/env bash
# =============================================================================
# lint-source-coverage.test.sh
#
# Self-test for scripts/lint-source-coverage.sh. Creates temp repo fixtures
# that violate each enforced rule and asserts the lint fails; also runs the
# clean-case positive against the real repo tree.
#
# Each fixture is a minimal Go module rooted at tmp/ so the lint script's
# `go run ./internal/sources/cmd/dump-registry` invocation compiles against
# the fixture's registry rather than the real one.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
LINT_SCRIPT="$SCRIPT_DIR/lint-source-coverage.sh"

if [[ ! -x "$LINT_SCRIPT" ]]; then
    echo "FATAL: $LINT_SCRIPT is not executable" >&2
    exit 1
fi

PASS=0
FAIL=0

pass() {
    echo "PASS: $1"
    PASS=$((PASS + 1))
}
fail() {
    echo "FAIL: $1"
    FAIL=$((FAIL + 1))
}

# -----------------------------------------------------------------------------
# Fixture helpers. Each test builds a tmp directory that mirrors the real
# repo layout closely enough for the lint script to operate on it, including
# a standalone go.mod so the dump-registry helper can compile.
# -----------------------------------------------------------------------------

make_fixture_dir() {
    local tmp
    tmp="$(mktemp -d)"
    mkdir -p \
        "$tmp/scripts" \
        "$tmp/internal/sources/cmd/dump-registry" \
        "$tmp/internal/db/migrations" \
        "$tmp/internal/api" \
        "$tmp/internal/calibre" \
        "$tmp/internal/services" \
        "$tmp/web/src/components" \
        "$tmp/web/src/components/ui" \
        "$tmp/web/src/pages"
    cp "$LINT_SCRIPT" "$tmp/scripts/lint-source-coverage.sh"
    chmod +x "$tmp/scripts/lint-source-coverage.sh"

    # Minimal go.mod so `go run ./internal/sources/cmd/dump-registry` works.
    # Pin to a conservative Go version understood by every supported toolchain.
    local goline
    goline="$(awk '/^go / {print $2; exit}' "$REPO_ROOT/go.mod")"
    cat > "$tmp/go.mod" <<EOF
module fixture/lint-source-coverage

go ${goline}
EOF

    # Source package that the dump-registry helper will import.
    cat > "$tmp/internal/sources/types.go" <<'EOF'
package sources

type Source struct {
    ID          string
    DisplayName string
    Icon        string
    RouteSlug   string
    Surfaced    bool
}

func All() []Source {
    out := make([]Source, len(registry))
    copy(out, registry)
    return out
}
EOF

    cat > "$tmp/internal/sources/cmd/dump-registry/main.go" <<'EOF'
package main

import (
    "fmt"
    "os"

    "fixture/lint-source-coverage/internal/sources"
)

func main() {
    for _, s := range sources.All() {
        if _, err := fmt.Fprintf(os.Stdout, "%s\t%t\n", s.ID, s.Surfaced); err != nil {
            fmt.Fprintf(os.Stderr, "dump-registry: write failed: %v\n", err)
            os.Exit(1)
        }
    }
}
EOF

    printf '%s' "$tmp"
}

cleanup_dir() {
    local dir="$1"
    [[ -n "$dir" && -d "$dir" ]] && rm -rf "$dir"
}

# Write a canonical single-line registry + migration/UI baseline.
write_clean_baseline() {
    local dir="$1"
    cat > "$dir/internal/sources/registry.go" <<'EOF'
package sources
var registry = []Source{
    {ID: "calibre", DisplayName: "Calibre", Icon: "book-open", RouteSlug: "calibre", Surfaced: true},
    {ID: "manual", DisplayName: "Manual", Icon: "pencil", RouteSlug: "manual", Surfaced: true},
}
EOF
    cat > "$dir/internal/db/migrations/012_book_source.sql" <<'EOF'
ALTER TABLE books ADD COLUMN source TEXT NOT NULL DEFAULT 'manual'
    CHECK (source IN ('calibre','manual'));
EOF
    cat > "$dir/web/src/components/BookCard.tsx" <<'EOF'
import SourceBadge from "@/components/SourceBadge";
export default function BookCard({book}) { return <><h3>{book.title}</h3><SourceBadge source={book.source}/></>; }
EOF
    cat > "$dir/web/src/pages/BookDetail.tsx" <<'EOF'
import SourceBadge from "@/components/SourceBadge";
export default function BookDetail({book}) { return <><h1>{book.title}</h1><SourceBadge source={book.source}/></>; }
EOF
    cat > "$dir/web/src/components/FilterPanel.tsx" <<'EOF'
import { useSources } from "@/lib/sources";
export function FilterPanel() {
  const { surfaced } = useSources();
  return surfaced.map(s => <input data-testid={`filter-source-${s.id}`} />);
}
EOF
    cat > "$dir/web/src/pages/Dashboard.tsx" <<'EOF'
import { useSources } from "@/lib/sources";
export function Dashboard() {
  const { surfaced } = useSources();
  return surfaced.map(s => <div data-testid={`stat-card-source-${s.id}`} />);
}
EOF
    cat > "$dir/web/src/pages/Library.tsx" <<'EOF'
import SourceBadge from "@/components/SourceBadge";
export default function Library({books}) {
  return books.map(b => <tr key={b.id}><td>{b.title}</td><td><SourceBadge source={b.source}/></td></tr>);
}
EOF
    cat > "$dir/internal/api/books.go" <<'EOF'
package api
import "lit-ledger/internal/sources"
func create() string {
    if sources.Valid("calibre") { return sources.DefaultID }
    return "manual"
}
EOF
    cat > "$dir/internal/calibre/mapper.go" <<'EOF'
package calibre
// stamp calibre source
var srcCalibre = "calibre"
EOF
}

# Write a registry whose entries are gofmt-split across multiple lines.
# Used to assert the Go-helper parser does not regress to the awk-era
# single-line-only behavior.
write_multiline_registry() {
    local dir="$1"
    cat > "$dir/internal/sources/registry.go" <<'EOF'
package sources

var registry = []Source{
    {
        ID:          "calibre",
        DisplayName: "Calibre",
        Icon:        "book-open",
        RouteSlug:   "calibre",
        Surfaced:    true,
    },
    {
        ID:          "manual",
        DisplayName: "Manual",
        Icon:        "pencil",
        RouteSlug:   "manual",
        Surfaced:    true,
    },
}
EOF
}

run_lint() {
    local dir="$1"
    local want_rc="${2:-}"
    # Capture combined output to a mktemp log. When the resulting rc
    # does NOT match $2 (the expected rc), echo the log to stderr so the
    # CI investigator sees WHY the lint failed instead of just an opaque
    # `rc=1`. When $2 is omitted, no surfacing occurs (back-compat).
    #
    # The log lives under $(mktemp) rather than "$dir/lint.log" so callers
    # that pass $REPO_ROOT (test_real_repo_clean) do not leak the tmpfile
    # into the working tree. Every exit path explicitly removes the tmpfile
    # instead of using a RETURN trap, which bash scopes to the nearest
    # function frame with `set -o functrace` and can otherwise leak into
    # the caller's context.
    local log rc=0
    log="$(mktemp)"
    (cd "$dir" && bash scripts/lint-source-coverage.sh) >"$log" 2>&1 || rc=$?
    if [[ -n "$want_rc" && "$rc" != "$want_rc" ]]; then
        echo "--- lint output (rc=$rc, want=$want_rc) ---" >&2
        sed 's/^/    /' "$log" >&2
        echo "--- end ---" >&2
    fi
    rm -f "$log"
    echo "$rc"
}

# -----------------------------------------------------------------------------
# Test 1: clean baseline — exits 0
# -----------------------------------------------------------------------------
test_clean_baseline() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ "$rc" == "0" ]]; then
        pass "clean_baseline"
    else
        fail "clean_baseline (expected rc=0, got rc=$rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 2: missing migration CHECK entry — exits non-zero
# -----------------------------------------------------------------------------
test_missing_from_migration() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/internal/db/migrations/012_book_source.sql" <<'EOF'
ALTER TABLE books ADD COLUMN source TEXT NOT NULL DEFAULT 'manual'
    CHECK (source IN ('manual'));
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "missing_from_migration"
    else
        fail "missing_from_migration (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 3: BookCard missing SourceBadge marker — exits non-zero
# -----------------------------------------------------------------------------
test_bookcard_missing_badge() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/components/BookCard.tsx" <<'EOF'
export default function BookCard({book}) { return <h3>{book.title}</h3>; }
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "bookcard_missing_badge"
    else
        fail "bookcard_missing_badge (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 3b: BookCard wrapper with implementation file marker — exits zero
# -----------------------------------------------------------------------------
test_bookcard_wrapper_with_ui_implementation_passes() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/components/BookCard.tsx" <<'EOF'
export { BookCard as default } from "@/components/ui/book-card";
EOF
    cat > "$tmp/web/src/components/ui/book-card.tsx" <<'EOF'
import SourceBadge from "@/components/SourceBadge";
export function BookCard({book}) {
    return <><h3>{book.title}</h3><SourceBadge source={book.source}/></>;
}
EOF
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ "$rc" == "0" ]]; then
        pass "bookcard_wrapper_with_ui_implementation_passes"
    else
        fail "bookcard_wrapper_with_ui_implementation_passes (expected rc=0, got rc=$rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 4: FilterPanel missing useSources — exits non-zero
# -----------------------------------------------------------------------------
test_filterpanel_missing_usesources() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/components/FilterPanel.tsx" <<'EOF'
export function FilterPanel() { return <div>filters</div>; }
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "filterpanel_missing_usesources"
    else
        fail "filterpanel_missing_usesources (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 5: Dashboard missing source-stat testid — exits non-zero
# -----------------------------------------------------------------------------
test_dashboard_missing_statcard() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/pages/Dashboard.tsx" <<'EOF'
import { useSources } from "@/lib/sources";
export function Dashboard() { useSources(); return <div>dashboard</div>; }
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "dashboard_missing_statcard"
    else
        fail "dashboard_missing_statcard (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 6: surfaced id not stamped in ingestion layer — exits non-zero
# -----------------------------------------------------------------------------
test_surfaced_id_not_stamped() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    # Add a new surfaced id that appears in registry + migration but has no
    # ingestion stamping site.
    cat > "$tmp/internal/sources/registry.go" <<'EOF'
package sources
var registry = []Source{
    {ID: "calibre", DisplayName: "Calibre", Icon: "book-open", RouteSlug: "calibre", Surfaced: true},
    {ID: "manual", DisplayName: "Manual", Icon: "pencil", RouteSlug: "manual", Surfaced: true},
    {ID: "newwire", DisplayName: "Newwire", Icon: "zap", RouteSlug: "newwire", Surfaced: true},
}
EOF
    cat > "$tmp/internal/db/migrations/012_book_source.sql" <<'EOF'
ALTER TABLE books ADD COLUMN source TEXT NOT NULL DEFAULT 'manual'
    CHECK (source IN ('calibre','manual','newwire'));
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "surfaced_id_not_stamped"
    else
        fail "surfaced_id_not_stamped (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 7: real repo smoke — must be clean on current tree
# -----------------------------------------------------------------------------
test_real_repo_clean() {
    local rc
    rc="$(run_lint "$REPO_ROOT" 0)"
    if [[ "$rc" == "0" ]]; then
        pass "real_repo_clean"
    else
        fail "real_repo_clean (expected rc=0, got rc=$rc)"
    fi
}

# -----------------------------------------------------------------------------
# Test 8: multi-line registry literal — Go helper must still enumerate both
# ids. Regression guard for the awk-era parser that only matched single-line
# entries.
# -----------------------------------------------------------------------------
test_multiline_registry_parses() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    write_multiline_registry "$tmp"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ "$rc" == "0" ]]; then
        pass "multiline_registry_parses"
    else
        fail "multiline_registry_parses (expected rc=0, got rc=$rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 9: escape hatch satisfies BookCard SourceBadge requirement.
# Positive: a file that omits <SourceBadge> but carries the override marker
# MUST pass. Negative: no override + no SourceBadge still fails (already
# covered by test 3, repeated inline for regression symmetry).
# -----------------------------------------------------------------------------
test_escape_hatch_allows_missing_badge() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/components/BookCard.tsx" <<'EOF'
// Intentional opt-out: this surface lives in a printable flow.
export default function BookCard({book}) {
    return (
        <article data-source-badge-override="allowed">
            <h3>{book.title}</h3>
            <span>{book.source}</span>
        </article>
    );
}
EOF
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ "$rc" == "0" ]]; then
        pass "escape_hatch_allows_missing_badge_positive"
    else
        fail "escape_hatch_allows_missing_badge_positive (expected rc=0, got rc=$rc)"
    fi
    cleanup_dir "$tmp"
}

test_escape_hatch_absent_still_fails() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    # No override attribute, no SourceBadge — must still fail.
    cat > "$tmp/web/src/components/BookCard.tsx" <<'EOF'
export default function BookCard({book}) {
    return <h3>{book.title}</h3>;
}
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "escape_hatch_absent_still_fails_negative"
    else
        fail "escape_hatch_absent_still_fails_negative (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 10: BookDetail missing SourceBadge marker — exits non-zero
# -----------------------------------------------------------------------------
test_bookdetail_missing_badge() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/pages/BookDetail.tsx" <<'EOF'
export default function BookDetail({book}) { return <h1>{book.title}</h1>; }
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "bookdetail_missing_badge"
    else
        fail "bookdetail_missing_badge (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 11: Dashboard missing useSources subscription — exits non-zero
# -----------------------------------------------------------------------------
test_dashboard_missing_usesources() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/pages/Dashboard.tsx" <<'EOF'
export function Dashboard() { return <div data-testid="stat-card-source-manual">ok</div>; }
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "dashboard_missing_usesources"
    else
        fail "dashboard_missing_usesources (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 12: FilterPanel missing filter-source-* testid prefix — exits non-zero
# -----------------------------------------------------------------------------
test_filterpanel_missing_testid() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/components/FilterPanel.tsx" <<'EOF'
import { useSources } from "@/lib/sources";
export function FilterPanel() {
  const { surfaced } = useSources();
  return surfaced.map(s => <input data-testid={`other-${s.id}`} />);
}
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "filterpanel_missing_testid"
    else
        fail "filterpanel_missing_testid (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 13: unsurfaced-only id missing from migration CHECK list — exits
# non-zero. The invariant applies to ALL registry ids, surfaced or not.
# -----------------------------------------------------------------------------
test_unsurfaced_id_missing_from_migration() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/internal/sources/registry.go" <<'EOF'
package sources
var registry = []Source{
    {ID: "calibre", DisplayName: "Calibre", Icon: "book-open", RouteSlug: "calibre", Surfaced: true},
    {ID: "manual", DisplayName: "Manual", Icon: "pencil", RouteSlug: "manual", Surfaced: true},
    {ID: "csv", DisplayName: "CSV Import", Icon: "file-text", RouteSlug: "csv", Surfaced: false},
}
EOF
    # Migration CHECK list deliberately omits 'csv'.
    cat > "$tmp/internal/db/migrations/012_book_source.sql" <<'EOF'
ALTER TABLE books ADD COLUMN source TEXT NOT NULL DEFAULT 'manual'
    CHECK (source IN ('calibre','manual'));
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "unsurfaced_id_missing_from_migration"
    else
        fail "unsurfaced_id_missing_from_migration (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 14: Library.tsx missing SourceBadge marker — exits non-zero. The
# table/list view must render a badge so source-filtered rows have a
# visible indicator even outside grid mode.
# -----------------------------------------------------------------------------
test_library_missing_badge() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/pages/Library.tsx" <<'EOF'
export default function Library({books}) {
    return books.map(b => <tr key={b.id}><td>{b.title}</td></tr>);
}
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "library_missing_badge"
    else
        fail "library_missing_badge (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

test_clean_baseline
test_missing_from_migration
test_bookcard_missing_badge
test_bookcard_wrapper_with_ui_implementation_passes
test_filterpanel_missing_usesources
test_dashboard_missing_statcard
test_surfaced_id_not_stamped
test_real_repo_clean
test_multiline_registry_parses
test_escape_hatch_allows_missing_badge
test_escape_hatch_absent_still_fails
test_bookdetail_missing_badge
test_dashboard_missing_usesources
test_filterpanel_missing_testid
test_unsurfaced_id_missing_from_migration
test_library_missing_badge

echo ""
echo "Results: $PASS passed, $FAIL failed"
if [[ $FAIL -gt 0 ]]; then
    exit 1
fi
exit 0
