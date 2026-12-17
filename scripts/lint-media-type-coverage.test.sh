#!/usr/bin/env bash
# =============================================================================
# lint-media-type-coverage.test.sh
#
# Self-test for scripts/lint-media-type-coverage.sh. Mirrors the structure
# of lint-source-coverage.test.sh: builds tmp-repo fixtures rooted under
# mktemp and asserts the lint passes / fails per the coverage invariant.
#
# Cases:
#   1. real_repo_clean       — running against the live tree must exit 0.
#   2. dashboard_missing_testid
#                            — Dashboard.tsx drops `stat-card-media-type-` → fail.
#   3. bookcard_missing_badge
#                            — No file references <MediaTypeBadge>; the badge
#                              file is still present but BookCard/BookDetail
#                              drop the media-type-badge- testid → the badge
#                              check flags it.
#   4. new_canonical_type_missing_from_ui
#                            — Fixture's copy of the lint script adds a new
#                              canonical id ("audio"); nothing else was wired
#                              up so types.ts, FilterPanel, MediaTypeBadge,
#                              Dashboard, migration, and backend constants all
#                              miss it → fail.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
LINT_SCRIPT="$SCRIPT_DIR/lint-media-type-coverage.sh"

if [[ ! -f "$LINT_SCRIPT" ]]; then
    echo "FATAL: $LINT_SCRIPT missing" >&2
    exit 1
fi

PASS=0
FAIL=0

pass() {
    echo "PASS: $1"
    PASS=$((PASS + 1))
}
fail_case() {
    echo "FAIL: $1"
    FAIL=$((FAIL + 1))
}

# -----------------------------------------------------------------------------
# Fixture helpers. Each test builds a tmp directory that mirrors the paths
# lint-media-type-coverage.sh expects (internal/models/book.go, migrations,
# web/src/lib/types.ts, FilterPanel, Dashboard, MediaTypeBadge). The lint
# script's $REPO_ROOT is derived from $SCRIPT_DIR/.., so dropping the script
# under $fixture/scripts/ reroutes every path read to the fixture.
# -----------------------------------------------------------------------------

make_fixture_dir() {
    local tmp
    tmp="$(mktemp -d)"
    mkdir -p \
        "$tmp/scripts" \
        "$tmp/internal/models" \
        "$tmp/internal/db/migrations" \
        "$tmp/web/src/lib" \
        "$tmp/web/src/components" \
        "$tmp/web/src/pages"
    cp "$LINT_SCRIPT" "$tmp/scripts/lint-media-type-coverage.sh"
    chmod +x "$tmp/scripts/lint-media-type-coverage.sh"
    printf '%s' "$tmp"
}

cleanup_dir() {
    local dir="$1"
    [[ -n "$dir" && -d "$dir" ]] && rm -rf "$dir"
}

# Populate a passing baseline that satisfies every invariant check.
write_clean_baseline() {
    local dir="$1"
    cat > "$dir/internal/models/book.go" <<'EOF'
package models

const (
    MediaTypeUnknown  = "unknown"
    MediaTypeDigital  = "digital"
    MediaTypePhysical = "physical"
    MediaTypeBoth     = "both"
)
EOF
    cat > "$dir/internal/db/migrations/020_book_media_type.sql" <<'EOF'
ALTER TABLE books ADD COLUMN media_type TEXT NOT NULL DEFAULT 'unknown'
    CHECK (media_type IN ('unknown','digital','physical','both'));
EOF
    cat > "$dir/web/src/lib/types.ts" <<'EOF'
export type MediaType = "digital" | "physical" | "both" | "unknown";
export const CANONICAL_MEDIA_TYPES = ["digital", "physical", "both", "unknown"] as const;
EOF
    cat > "$dir/web/src/components/FilterPanel.tsx" <<'EOF'
import { CANONICAL_MEDIA_TYPES } from "@/lib/types";
export function FilterPanel() {
  return CANONICAL_MEDIA_TYPES.map(mt => (
    <input key={mt} data-testid={`filter-media-${mt}`} />
  ));
}
EOF
    cat > "$dir/web/src/pages/Dashboard.tsx" <<'EOF'
import { CANONICAL_MEDIA_TYPES } from "@/lib/types";
export function Dashboard() {
  return (
    <div data-testid="dashboard-media-type-strip">
      {CANONICAL_MEDIA_TYPES.map(mt => (
        <div key={mt} data-testid={`stat-card-media-type-${mt}`} />
      ))}
    </div>
  );
}
EOF
    cat > "$dir/web/src/components/MediaTypeBadge.tsx" <<'EOF'
import type { MediaType } from "@/lib/types";
const MEDIA_TYPE_META: Record<MediaType, { label: string }> = {
  digital: { label: "Digital" },
  physical: { label: "Physical" },
  both: { label: "Both" },
  unknown: { label: "Unknown" },
};
export function MediaTypeBadge({ mediaType }: { mediaType: MediaType }) {
  return (
    <span data-testid={`media-type-badge-${mediaType}`}>
      {MEDIA_TYPE_META[mediaType].label}
    </span>
  );
}
EOF
}

run_lint() {
    local dir="$1"
    local want_rc="${2:-}"
    local log rc=0
    log="$(mktemp)"
    (cd "$dir" && bash scripts/lint-media-type-coverage.sh) >"$log" 2>&1 || rc=$?
    if [[ -n "$want_rc" && "$rc" != "$want_rc" ]]; then
        echo "--- lint output (rc=$rc, want=$want_rc) ---" >&2
        sed 's/^/    /' "$log" >&2
        echo "--- end ---" >&2
    fi
    rm -f "$log"
    echo "$rc"
}

# -----------------------------------------------------------------------------
# Test 1: real repo smoke — live tree must be invariant-clean.
# -----------------------------------------------------------------------------
test_real_repo_clean() {
    local rc
    rc="$(run_lint "$REPO_ROOT" 0)"
    if [[ "$rc" == "0" ]]; then
        pass "real_repo_clean"
    else
        fail_case "real_repo_clean (expected rc=0, got rc=$rc)"
    fi
}

# -----------------------------------------------------------------------------
# Test 2: Dashboard missing stat-card-media-type-<id> testid → fail.
# -----------------------------------------------------------------------------
test_dashboard_missing_testid() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/pages/Dashboard.tsx" <<'EOF'
export function Dashboard() {
  return <div data-testid="dashboard-media-type-strip">no stat cards here</div>;
}
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "dashboard_missing_testid"
    else
        fail_case "dashboard_missing_testid (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 3: MediaTypeBadge.tsx present but drops the media-type-badge- testid.
# This surfaces the "MediaTypeBadge missing per-id rendering" class of drift.
# -----------------------------------------------------------------------------
test_bookcard_missing_badge() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    cat > "$tmp/web/src/components/MediaTypeBadge.tsx" <<'EOF'
import type { MediaType } from "@/lib/types";
export function MediaTypeBadge({ mediaType }: { mediaType: MediaType }) {
  return <span>{mediaType}</span>;
}
EOF
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "bookcard_missing_badge"
    else
        fail_case "bookcard_missing_badge (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

# -----------------------------------------------------------------------------
# Test 4: new canonical id added to the lint script but NOT wired through
# types / FilterPanel / Dashboard / MediaTypeBadge / migration / backend
# constants. Mutates the fixture's copy of the lint script to append
# "audio" to CANONICAL_IDS so the script demands coverage that does not
# exist. Asserts the invariant failure surfaces.
# -----------------------------------------------------------------------------
test_new_canonical_type_missing_from_ui() {
    local tmp
    tmp="$(make_fixture_dir)"
    write_clean_baseline "$tmp"
    # Rewrite CANONICAL_IDS=(digital physical both unknown) →
    #          CANONICAL_IDS=(digital physical both unknown audio)
    # Anchor on the exact literal so a future re-order in the real script
    # does not silently skip the mutation.
    local script="$tmp/scripts/lint-media-type-coverage.sh"
    python3 - "$script" <<'PY'
import pathlib
import sys
path = pathlib.Path(sys.argv[1])
text = path.read_text()
marker = "CANONICAL_IDS=(digital physical both unknown)"
if marker not in text:
    sys.stderr.write(f"FATAL: marker {marker!r} not found in {path}\n")
    sys.exit(1)
path.write_text(text.replace(marker, "CANONICAL_IDS=(digital physical both unknown audio)", 1))
PY
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ "$rc" != "0" ]]; then
        pass "new_canonical_type_missing_from_ui"
    else
        fail_case "new_canonical_type_missing_from_ui (expected non-zero rc)"
    fi
    cleanup_dir "$tmp"
}

test_real_repo_clean
test_dashboard_missing_testid
test_bookcard_missing_badge
test_new_canonical_type_missing_from_ui

echo ""
echo "Results: $PASS passed, $FAIL failed"
if [[ $FAIL -gt 0 ]]; then
    exit 1
fi
exit 0
