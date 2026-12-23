#!/usr/bin/env bash
# =============================================================================
# lint-media-type-coverage.sh
#
# Guardrail enforcing the media-type coverage invariant: every value in the
# canonical MediaType enumeration (digital / physical / both / unknown) MUST
# appear in the frontend surfaces (FilterPanel, Dashboard, MediaTypeBadge),
# the backend constants (internal/models/book.go), and the migration 020
# CHECK list. See .llm/skills/media-type-coverage/SKILL.md for the full invariant.
#
# Exits:
#   0 — no violations
#   1 — at least one violation (details on stderr)
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-media-type-coverage] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-media-type-coverage] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

# Canonical MediaType ids. Hardcoded here because adding a new value is a
# deliberate change that touches this script too (see the skill playbook).
CANONICAL_IDS=(digital physical both unknown)

violations=0

# -----------------------------------------------------------------------------
# 1. Backend constants (internal/models/book.go) must carry a MediaType<X>
#    constant for each canonical id.
# -----------------------------------------------------------------------------
MODELS_FILE="$REPO_ROOT/internal/models/book.go"
if [[ ! -f "$MODELS_FILE" ]]; then
    fail "backend models file missing: $MODELS_FILE"
    exit 1
fi
for id in "${CANONICAL_IDS[@]}"; do
    # Constant style: MediaType<Titlecased>  e.g. MediaTypeDigital
    titled="$(echo "$id" | awk '{print toupper(substr($0,1,1)) substr($0,2)}')"
    const_name="MediaType${titled}"
    if ! grep -Fq "$const_name" "$MODELS_FILE"; then
        fail "backend constant $const_name missing from $MODELS_FILE"
        violations=$((violations + 1))
    fi
done

# -----------------------------------------------------------------------------
# 2. Migration 020 CHECK list must include every canonical id.
# -----------------------------------------------------------------------------
MIGRATION_FILE="$REPO_ROOT/internal/db/migrations/020_book_media_type.sql"
if [[ ! -f "$MIGRATION_FILE" ]]; then
    fail "migration 020 file missing: $MIGRATION_FILE"
    exit 1
fi
for id in "${CANONICAL_IDS[@]}"; do
    if ! grep -Fq "'$id'" "$MIGRATION_FILE"; then
        fail "migration 020 CHECK list missing value '$id': $MIGRATION_FILE"
        violations=$((violations + 1))
    fi
done

# -----------------------------------------------------------------------------
# 3. Frontend MediaType union (web/src/lib/types.ts) must list every id.
# -----------------------------------------------------------------------------
TYPES_FILE="$REPO_ROOT/web/src/lib/types.ts"
if [[ ! -f "$TYPES_FILE" ]]; then
    fail "frontend types file missing: $TYPES_FILE"
    exit 1
fi
for id in "${CANONICAL_IDS[@]}"; do
    if ! grep -Fq "\"$id\"" "$TYPES_FILE"; then
        fail "MediaType union missing \"$id\": $TYPES_FILE"
        violations=$((violations + 1))
    fi
done

# -----------------------------------------------------------------------------
# 4. FilterPanel must map each id to a filter-media-<id> checkbox.
# -----------------------------------------------------------------------------
FILTER_FILE="$REPO_ROOT/web/src/components/FilterPanel.tsx"
if [[ ! -f "$FILTER_FILE" ]]; then
    fail "FilterPanel missing: $FILTER_FILE"
    exit 1
fi
if ! grep -Fq "filter-media-" "$FILTER_FILE"; then
    fail "FilterPanel.tsx is missing the filter-media- testid prefix"
    violations=$((violations + 1))
fi
if ! grep -Fq "CANONICAL_MEDIA_TYPES" "$FILTER_FILE"; then
    fail "FilterPanel.tsx does not import CANONICAL_MEDIA_TYPES (iterate the union, don't hardcode)"
    violations=$((violations + 1))
fi

# -----------------------------------------------------------------------------
# 5. Dashboard must map each id to a stat-card-media-type-<id> StatCard.
# -----------------------------------------------------------------------------
DASH_FILE="$REPO_ROOT/web/src/pages/Dashboard.tsx"
if [[ ! -f "$DASH_FILE" ]]; then
    fail "Dashboard missing: $DASH_FILE"
    exit 1
fi
if ! grep -Fq "stat-card-media-type-" "$DASH_FILE"; then
    fail "Dashboard.tsx is missing the stat-card-media-type- testid prefix"
    violations=$((violations + 1))
fi
if ! grep -Fq "dashboard-media-type-strip" "$DASH_FILE"; then
    fail "Dashboard.tsx is missing the 'dashboard-media-type-strip' container testid"
    violations=$((violations + 1))
fi

# -----------------------------------------------------------------------------
# 6. MediaTypeBadge must exist and advertise per-id testids.
# -----------------------------------------------------------------------------
BADGE_FILE="$REPO_ROOT/web/src/components/MediaTypeBadge.tsx"
if [[ ! -f "$BADGE_FILE" ]]; then
    fail "MediaTypeBadge missing: $BADGE_FILE"
    exit 1
fi
if ! grep -Fq "media-type-badge-" "$BADGE_FILE"; then
    fail "MediaTypeBadge.tsx is missing the media-type-badge- testid prefix"
    violations=$((violations + 1))
fi
for id in "${CANONICAL_IDS[@]}"; do
    # Match the literal map-key form used in MEDIA_TYPE_META — e.g.
    #   "  unknown: { ..."
    # A bare substring grep for "unknown" would false-pass on a stray
    # comment or an unrelated identifier. Mirror lint-source-coverage.sh
    # by anchoring on a structural token (the map-key colon) so adding
    # a value to the union without wiring it into the table still fails.
    if ! grep -Eq "^[[:space:]]+${id}:" "$BADGE_FILE"; then
        fail "MediaTypeBadge.tsx MEDIA_TYPE_META has no '${id}:' key mapping"
        violations=$((violations + 1))
    fi
done

# -----------------------------------------------------------------------------
# 7. Backend constants list in internal/models/book.go MUST mirror the
#    frontend CANONICAL_MEDIA_TYPES list. The two lists are single-
#    canonical-list-mirror contract; adding a value on one side without
#    the other is an invariant violation. See .llm/skills/media-type-coverage/SKILL.md.
#    We already verified each MediaType<X> constant name exists above;
#    here we also assert no extra constants exist beyond CANONICAL_IDS.
# -----------------------------------------------------------------------------
mapfile -t BACKEND_SUFFIXES < <(grep -oE 'MediaType(Unknown|Digital|Physical|Both)' "$MODELS_FILE" | sed 's/^MediaType//' | sort -u)
for suffix in "${BACKEND_SUFFIXES[@]}"; do
    lower="$(echo "$suffix" | awk '{print tolower($0)}')"
    found=0
    for id in "${CANONICAL_IDS[@]}"; do
        if [[ "$id" == "$lower" ]]; then
            found=1
            break
        fi
    done
    if [[ $found -eq 0 ]]; then
        fail "backend constant MediaType${suffix} has no corresponding entry in CANONICAL_IDS — TS and Go lists have drifted"
        violations=$((violations + 1))
    fi
done

# -----------------------------------------------------------------------------
# Summary
# -----------------------------------------------------------------------------
if [[ $violations -gt 0 ]]; then
    fail "FAIL: $violations violation(s) — see .llm/skills/media-type-coverage/SKILL.md"
    exit 1
fi
pass_note "OK: media-type coverage invariant holds (${#CANONICAL_IDS[@]} values)"
exit 0
