#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly DEPENDABOT_CONFIG=".github/dependabot.yml"
readonly WEB_PACKAGE_JSON="web/package.json"
readonly ROOT_PACKAGE_JSON="package.json"

contract_init "dependabot contracts"

contract_assert_file_exists "$DEPENDABOT_CONFIG" "dependabot config must exist"
contract_assert_file_exists "$WEB_PACKAGE_JSON" "web/package.json must exist"
contract_assert_file_exists "$ROOT_PACKAGE_JSON" "root package.json must exist"

# Pre-release ignore globs: every ecosystem `ignore:` block must reject
# canary / alpha / beta / rc / next / dev / pre / experimental version
# strings so Dependabot cannot propose a pre-release that later rebases
# to a stable version mid-PR (the title/body/package.json drift flagged
# on a prior Dependabot PR where the PR metadata referenced
# `7.1.0-canary-52684925-20251110` but the committed change was to
# `7.1.1` stable).
while IFS='|' read -r literal description; do
    assert_fixed_string_in_file "$literal" "$description" "$DEPENDABOT_CONFIG"
done <<'EOF'
"*-canary*"|dependabot config must ignore canary pre-release versions
"*-alpha*"|dependabot config must ignore alpha pre-release versions
"*-beta*"|dependabot config must ignore beta pre-release versions
"*-rc*"|dependabot config must ignore rc pre-release versions
"*-next*"|dependabot config must ignore next pre-release versions
"*-dev*"|dependabot config must ignore dev pre-release versions
"*-pre*"|dependabot config must ignore pre pre-release versions
"*-experimental*"|dependabot config must ignore experimental pre-release versions
EOF

# Count ecosystems and ignore blocks and confirm policy coverage is
# repo-wide (one ignore block per ecosystem, all six ecosystems present).
#
# `_count_pattern_hits` wraps `grep -c` with explicit exit-code handling:
# grep returns 0 for ≥1 match (counted), 1 for zero matches (counted as 0),
# and 2+ for errors (invalid regex, I/O). The previous `grep -c ... || true`
# idiom silently conflated exit 2 with "no match", which let an invalid
# pattern pass the count check on this file as `found=0 expected=6`. We
# capture stderr and, on error, record a structured `grep-error` failure
# so an investigator sees the real cause rather than a misleading count.
_count_pattern_hits() {
    local pattern="$1"
    local file="$2"
    local description="$3"
    local stderr_file count rc=0
    stderr_file="$(mktemp)"
    # Use `grep -cE`: the patterns we count here are extended regexes
    # (anchored `^[[:space:]]*...` forms), so we match the engine used
    # by the assertion helpers above for consistency.
    count="$(grep -cE "$pattern" "$file" 2>"$stderr_file")" || rc=$?
    local stderr_output
    stderr_output="$(cat "$stderr_file")"
    rm -f "$stderr_file"
    case "$rc" in
        0|1)
            # rc=1 → no match; grep still writes "0" to stdout. Use it.
            printf '%s' "$count"
            return 0
            ;;
        *)
            local stderr_first_line="${stderr_output%%$'\n'*}"
            local diag="exit=${rc}"
            if [[ -n "$stderr_first_line" ]]; then
                diag="${diag} stderr=${stderr_first_line}"
            fi
            contract_record_failure \
                "$description" \
                "$file" \
                "grep-error" \
                "${pattern} (${diag})"
            # Emit a sentinel value so the caller can distinguish error
            # from a legitimate count of zero.
            printf 'ERROR'
            return 1
            ;;
    esac
}

if [[ -f "$DEPENDABOT_CONFIG" ]]; then
    ecosystem_count="$(_count_pattern_hits '^[[:space:]]*-[[:space:]]*package-ecosystem:' "$DEPENDABOT_CONFIG" "count of package-ecosystem entries in dependabot config must use a valid regex")"
    ignore_count="$(_count_pattern_hits '^[[:space:]]*ignore:[[:space:]]*$' "$DEPENDABOT_CONFIG" "count of ignore blocks in dependabot config must use a valid regex")"
    # Integer guard: `_count_pattern_hits` prints either a non-negative
    # integer (happy path) or the literal `ERROR` sentinel (grep error
    # already recorded). Anything else — whitespace leaked from a
    # future refactor, a raw grep stderr line, or a pipefail surprise
    # — must not be silently coerced into `-ne` / `-lt` by bash (which
    # would evaluate non-numeric input as 0 under `set -e` via
    # integer-context error, or worse, flag a spurious "found=0"
    # violation). Emit a clear structured failure rather than trusting
    # the value.
    if [[ "$ecosystem_count" != "ERROR" ]]; then
        if [[ ! "$ecosystem_count" =~ ^[0-9]+$ ]]; then
            contract_record_failure \
                "_count_pattern_hits returned non-integer for package-ecosystem count — refactor guard" \
                "$DEPENDABOT_CONFIG" \
                "integer-guard" \
                "ecosystem_count=${ecosystem_count}"
        elif [[ "$ecosystem_count" -ne 6 ]]; then
            contract_record_failure \
                "dependabot config must declare exactly 6 package-ecosystem entries (gomod, root npm, web npm, github-actions, docker, devcontainers)" \
                "$DEPENDABOT_CONFIG" \
                "count" \
                "found=${ecosystem_count} expected=6"
        fi
    fi
    if [[ "$ignore_count" != "ERROR" ]]; then
        if [[ ! "$ignore_count" =~ ^[0-9]+$ ]]; then
            contract_record_failure \
                "_count_pattern_hits returned non-integer for ignore block count — refactor guard" \
                "$DEPENDABOT_CONFIG" \
                "integer-guard" \
                "ignore_count=${ignore_count}"
        elif [[ "$ignore_count" -lt 6 ]]; then
            contract_record_failure \
                "dependabot config must carry at least one ignore block per ecosystem (6 total)" \
                "$DEPENDABOT_CONFIG" \
                "count" \
                "found=${ignore_count} expected>=6"
        fi
    fi
fi

# Counterpart invariant: the declared web/package.json (and root
# package.json) deps must not themselves carry any pre-release version
# token in `dependencies`, `devDependencies`, `peerDependencies`,
# `optionalDependencies`, npm `overrides`, or yarn `resolutions`. If a
# human wants to pin a pre-release they can still do it in a different
# manifest layer, but the canonical package.json files must not drift
# into a shape that Dependabot itself would now refuse to propose.
#
# Scan uses jq (already a repo-wide dependency used by workflows and
# other contract scripts). jq inherently understands JSON structure so
# it sidesteps the gaps of a line-oriented awk scanner: compact
# single-line deps blocks, multiple pairs on one line, literal braces
# inside string values, and nested non-canonical `dependencies` keys
# all work uniformly. `overrides` in npm can be nested objects rather
# than flat name→version maps, so we deep-walk with `.. | objects` and
# filter for string leaves to avoid jq errors on non-string nodes.
# Case-folded match handles uppercase-variant pre-release tags
# (`1.0.0-RC.1`, `1.0.0-Beta`) that would otherwise slip the scanner.
assert_no_prerelease_in_deps() {
    local file="$1"
    if _contract_file_missing "$file"; then
        return 0
    fi
    local pairs
    if ! pairs="$(jq -r '
        [
            (.dependencies // {}),
            (.devDependencies // {}),
            (.peerDependencies // {}),
            (.optionalDependencies // {}),
            (.overrides // {}),
            (.resolutions // {})
        ]
        | map(.. | objects | to_entries[] | select(.value | type == "string"))
        | flatten
        | .[]
        | "\(.key)=\(.value)"
    ' "$file" 2>&1)"; then
        contract_record_failure \
            "package.json must be valid JSON so pre-release token scanner can parse it" \
            "$file" \
            "jq-error" \
            "${pairs}"
        return 0
    fi
    if [[ -z "$pairs" ]]; then
        return 0
    fi
    # Pre-release markers. These substrings only appear in pre-release
    # semver positions (after the `-` separator), and would never
    # legitimately appear in a stable semver value, so matching as
    # literal substrings is sufficient and avoids regex escaping. The
    # version is lowercased before comparison so uppercase variants
    # (`1.0.0-RC.1`, `1.0.0-Beta`) cannot bypass the check.
    local markers="-canary -alpha -beta -rc -next -dev -pre -experimental"
    local pair version_lc marker
    while IFS= read -r pair; do
        [[ -z "$pair" ]] && continue
        version_lc="${pair#*=}"
        version_lc="$(printf '%s' "$version_lc" | tr '[:upper:]' '[:lower:]')"
        for marker in $markers; do
            if [[ "$version_lc" == *"$marker"* ]]; then
                contract_record_failure \
                    "package.json must not declare pre-release version tokens in dependencies/devDependencies/peerDependencies/optionalDependencies/overrides/resolutions (Dependabot ignore-rules would now reject this shape)" \
                    "$file" \
                    "pre-release-token" \
                    "$pair"
                break
            fi
        done
    done <<< "$pairs"
}

assert_no_prerelease_in_deps "$WEB_PACKAGE_JSON"
assert_no_prerelease_in_deps "$ROOT_PACKAGE_JSON"

contract_finish
