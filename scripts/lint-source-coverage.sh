#!/usr/bin/env bash
# =============================================================================
# lint-source-coverage.sh
#
# Guardrail enforcing the media-source coverage invariant: every entry in
# internal/sources/registry.go whose Surfaced=true MUST appear in the UI
# surfaces (BookCard badge, BookDetail badge, FilterPanel option, Dashboard
# stat strip, ingestion stamping site), and every entry (surfaced or not)
# MUST appear in the migration CHECK list. See
# .llm/skills/media-source-coverage/SKILL.md for the full invariant.
#
# Exits:
#   0 — no violations
#   1 — at least one violation (details on stderr)
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

REGISTRY_FILE="$REPO_ROOT/internal/sources/registry.go"
MIGRATION_FILE="$REPO_ROOT/internal/db/migrations/012_book_source.sql"

# Ingestion stamping sites — at least ONE must mention the id (some sources
# are stamped from multiple files, and the contract is simply "somewhere in
# the ingestion layer"). The list is intentionally a little permissive so
# that factoring a call site into a helper doesn't trip the lint.
INGESTION_FILES=(
    "internal/api/books.go"
    "internal/calibre/mapper.go"
    "internal/services/calibre_sync_service.go"
    "internal/services/import_service.go"
    "internal/services/ingest_service.go"
)

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-source-coverage] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-source-coverage] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

if [[ ! -f "$REGISTRY_FILE" ]]; then
    fail "registry file missing: $REGISTRY_FILE"
    exit 1
fi
if [[ ! -f "$MIGRATION_FILE" ]]; then
    fail "migration file missing: $MIGRATION_FILE"
    exit 1
fi

# -----------------------------------------------------------------------------
# Enumerate registry entries by invoking a tiny Go helper that imports the
# sources package and prints "ID<TAB>Surfaced" per row. This is robust
# against gofmt reflowing a registry literal across multiple lines — the
# helper compiles against real Go, so any source representation the Go
# toolchain accepts yields correct output.
#
# The helper path is resolved relative to REPO_ROOT so fixture tests (which
# mount a throwaway repo tree with its own go.mod) exercise the same code
# path as the real repo.
# -----------------------------------------------------------------------------
ALL_IDS=()
SURFACED_IDS=()
# Separate stdout from stderr. `go run` may emit toolchain chatter
# ("go: downloading ...", "go: finding ...") to stderr on a fresh CI sandbox;
# parsing combined output as TSV would surface those lines as bogus
# registry ids.
#
# Register the cleanup trap BEFORE the mktemp calls so a failure of the
# second mktemp under `set -e` still cleans the first tmpfile. The function
# tolerates unset / empty variables.
dump_stdout=""
dump_stderr=""
# shellcheck disable=SC2317,SC2329  # Invoked indirectly via `trap ... EXIT` below.
cleanup_dump_files() {
    [[ -n "$dump_stdout" ]] && rm -f "$dump_stdout"
    [[ -n "$dump_stderr" ]] && rm -f "$dump_stderr"
}
trap cleanup_dump_files EXIT
dump_stdout="$(mktemp)"
dump_stderr="$(mktemp)"
if ! (cd "$REPO_ROOT" && go run ./internal/sources/cmd/dump-registry) >"$dump_stdout" 2>"$dump_stderr"; then
    fail "failed to dump source registry via 'go run ./internal/sources/cmd/dump-registry':"
    cat "$dump_stderr" >&2
    exit 1
fi
if [[ -s "$dump_stderr" ]]; then
    # Non-fatal toolchain chatter — surface it for visibility but never
    # parse it. Stdout is the authoritative TSV stream.
    printf '[lint-source-coverage] go run stderr (non-fatal):\n' >&2
    cat "$dump_stderr" >&2
fi
# Defense-in-depth: only accept lines matching `<id>\t<true|false>`. Any
# other line (blank, leading whitespace, future stderr leak via a piped
# helper) gets logged and skipped instead of poisoning the id set.
tsv_row_re='^[a-z0-9_-]+	(true|false)$'
while IFS= read -r line || [[ -n "$line" ]]; do
    [[ -z "$line" ]] && continue
    if ! [[ "$line" =~ $tsv_row_re ]]; then
        printf '[lint-source-coverage] ignoring non-TSV line from dump-registry: %q\n' "$line" >&2
        continue
    fi
    IFS=$'\t' read -r id surfaced <<< "$line"
    ALL_IDS+=("$id")
    if [[ "$surfaced" == "true" ]]; then
        SURFACED_IDS+=("$id")
    fi
done <"$dump_stdout"

if [[ ${#ALL_IDS[@]} -eq 0 ]]; then
    fail "no source entries parsed from $REGISTRY_FILE — parser may be broken"
    exit 1
fi

violations=0

# -----------------------------------------------------------------------------
# 1. Every id (surfaced OR not) MUST appear in the migration CHECK list.
#    The CHECK list is a single ALTER TABLE .. CHECK (source IN ('a','b','c'));
#    so a grep for 'ID' on the migration file is sufficient.
# -----------------------------------------------------------------------------
for id in "${ALL_IDS[@]}"; do
    # Quoted single-quoted literal match, e.g. 'calibre'
    if ! grep -Fq "'$id'" "$MIGRATION_FILE"; then
        fail "registry id '$id' missing from migration CHECK list: $MIGRATION_FILE"
        violations=$((violations + 1))
    fi
done

# -----------------------------------------------------------------------------
# 2. Every SURFACED id MUST appear in each of the four frontend surfaces.
#    The UI drives these from `useSources().surfaced` in practice, so the ids
#    themselves should not appear literally in the .tsx sources; instead the
#    surfaces MUST invoke `useSources` (FilterPanel, Dashboard) or render
#    `SourceBadge` (BookCard, BookDetail). This is the belt-check.
# -----------------------------------------------------------------------------
check_surface_marker() {
    local file="$1"
    local marker="$2"
    local label="$3"
    if [[ ! -f "$REPO_ROOT/$file" ]]; then
        fail "expected surface file missing: $file"
        return 1
    fi
    # Honor the per-file escape hatch: if the file opts out of the
    # SourceBadge invariant via `data-source-badge-override="allowed"`
    # anywhere in the source, treat the surfaced-id/SourceBadge marker
    # requirement as satisfied. Matches both double-quoted and JSX
    # single-quoted / expression-wrapped forms.
    if grep -Fq 'data-source-badge-override="allowed"' "$REPO_ROOT/$file" \
        || grep -Fq "data-source-badge-override='allowed'" "$REPO_ROOT/$file" \
        || grep -Fq 'data-source-badge-override={"allowed"}' "$REPO_ROOT/$file"; then
        return 0
    fi
    if ! grep -Fq "$marker" "$REPO_ROOT/$file"; then
        fail "$file is missing $label marker '$marker'"
        return 1
    fi
    return 0
}

check_any_surface_marker() {
    local marker="$1"
    local label="$2"
    shift 2
    local file
    local files=("$@")
    local saw_file=0
    for file in "${files[@]}"; do
        if [[ ! -f "$REPO_ROOT/$file" ]]; then
            continue
        fi
        saw_file=1
        # Honor the per-file escape hatch just as check_surface_marker does.
        if grep -Fq 'data-source-badge-override="allowed"' "$REPO_ROOT/$file" \
            || grep -Fq "data-source-badge-override='allowed'" "$REPO_ROOT/$file" \
            || grep -Fq 'data-source-badge-override={"allowed"}' "$REPO_ROOT/$file"; then
            return 0
        fi
        if grep -Fq "$marker" "$REPO_ROOT/$file"; then
            return 0
        fi
    done
    if [[ "$saw_file" -eq 0 ]]; then
        fail "expected one of surface files missing: ${files[*]}"
    else
        fail "${files[*]} are missing $label marker '$marker'"
    fi
    return 1
}

if [[ ${#SURFACED_IDS[@]} -gt 0 ]]; then
    check_any_surface_marker "SourceBadge" "SourceBadge render" \
        "web/src/components/BookCard.tsx" "web/src/components/ui/book-card.tsx" \
        || violations=$((violations + 1))
    check_surface_marker "web/src/pages/BookDetail.tsx" "SourceBadge" "SourceBadge render" \
        || violations=$((violations + 1))
    check_surface_marker "web/src/components/FilterPanel.tsx" "useSources" "useSources subscription" \
        || violations=$((violations + 1))
    check_surface_marker "web/src/components/FilterPanel.tsx" "filter-source-" "filter checkbox testid prefix" \
        || violations=$((violations + 1))
    check_surface_marker "web/src/pages/Dashboard.tsx" "useSources" "useSources subscription" \
        || violations=$((violations + 1))
    check_surface_marker "web/src/pages/Dashboard.tsx" "stat-card-source-" "Dashboard stat-card testid prefix" \
        || violations=$((violations + 1))
    # Library list/table mode must also carry a SourceBadge somewhere so
    # users filtering by source see a column or inline indicator.
    check_surface_marker "web/src/pages/Library.tsx" "SourceBadge" "SourceBadge render (table mode)" \
        || violations=$((violations + 1))
fi

# -----------------------------------------------------------------------------
# 3. Every SURFACED id MUST be stamped somewhere in the ingestion layer.
#    We grep across the union of INGESTION_FILES for a quoted literal of the
#    id. If the id is never referenced in that narrow set, the stamping is
#    likely missing; we fail with a file:line hint to the first usage site we
#    DID find (or a blanket list if none).
# -----------------------------------------------------------------------------
for id in "${SURFACED_IDS[@]}"; do
    found=0
    for file in "${INGESTION_FILES[@]}"; do
        if [[ ! -f "$REPO_ROOT/$file" ]]; then
            continue
        fi
        # Match either "<id>" or 'DefaultID' (manual is the default so rely on
        # a registry reference via sources.DefaultID in books.go).
        if grep -Eq "\"$id\"" "$REPO_ROOT/$file"; then
            found=1
            break
        fi
    done
    # Special-case the registry default. 'manual' is stamped via
    # sources.DefaultID in internal/api/books.go (and defaulted by the
    # migration), so accept a DefaultID usage as equivalent.
    if [[ $found -eq 0 && "$id" == "manual" ]]; then
        if grep -Eq "sources\.DefaultID" "$REPO_ROOT/internal/api/books.go" 2>/dev/null; then
            found=1
        fi
    fi
    if [[ $found -eq 0 ]]; then
        ingestion_list="$(IFS=,; echo "${INGESTION_FILES[*]}")"
        fail "surfaced id '$id' not stamped by any ingestion file (expected literal \"$id\" in one of: $ingestion_list)"
        violations=$((violations + 1))
    fi
done

# -----------------------------------------------------------------------------
# Summary
# -----------------------------------------------------------------------------
if [[ $violations -gt 0 ]]; then
    fail "FAIL: $violations violation(s) — see .llm/skills/media-source-coverage/SKILL.md"
    exit 1
fi

pass_note "OK: registry coverage invariant holds (${#ALL_IDS[@]} total, ${#SURFACED_IDS[@]} surfaced)"
exit 0
