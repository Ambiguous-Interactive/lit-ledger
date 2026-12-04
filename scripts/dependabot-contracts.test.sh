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

# Dependabot schema guard: wildcard requirements inside `ignore.versions`
# are invalid for multiple ecosystems and can disable Dependabot entirely.
# Parse the versions lists directly so quote style cannot bypass this check.
if [[ -f "$DEPENDABOT_CONFIG" ]]; then
    invalid_version_wildcards="$(awk '
        BEGIN { in_versions = 0 }
        /^[[:space:]]*versions:[[:space:]]*$/ {
            in_versions = 1
            next
        }
        in_versions && /^[[:space:]]*-[[:space:]]*/ {
            entry = $0
            sub(/^[[:space:]]*-[[:space:]]*/, "", entry)
            sub(/[[:space:]]*#.*/, "", entry)
            gsub(/["\047]/, "", entry)
            if (index(entry, "*") > 0) {
                print entry
            }
            next
        }
        in_versions {
            in_versions = 0
        }
    ' "$DEPENDABOT_CONFIG")"
    if [[ -n "$invalid_version_wildcards" ]]; then
        first_invalid="$(printf '%s\n' "$invalid_version_wildcards" | head -n 1)"
        contract_record_failure \
            "dependabot config must not use wildcard version requirements inside ignore.versions (schema-invalid across ecosystems)" \
            "$DEPENDABOT_CONFIG" \
            "invalid-version-requirement" \
            "first_invalid=${first_invalid}"
    fi
fi

# Count ecosystems and confirm policy coverage is repo-wide (all seven
# ecosystems present: gomod, root npm, web npm, github-actions, docker
# devcontainer, docker-compose /docker (all compose files), devcontainers).
#
# `_count_pattern_hits` wraps `grep -c` with explicit exit-code handling:
# grep returns 0 for ≥1 match (counted), 1 for zero matches (counted as 0),
# and 2+ for errors (invalid regex, I/O). The previous `grep -c ... || true`
# idiom silently conflated exit 2 with "no match", which let an invalid
# pattern pass the count check on this file as `found=0 expected=7`. We
# capture stderr and, on error, record a structured `grep-error` failure
# so an investigator sees the real cause rather than a misleading count.
_count_pattern_hits() {
    local out_var="$1"
    local pattern="$2"
    local file="$3"
    local description="$4"
    local stderr_file count rc=0
    if ! contract_assign_temp_file \
        stderr_file \
        "_count_pattern_hits grep stderr temp file must be creatable" \
        "$file" \
        "tempfile"; then
        printf -v "$out_var" '%s' "ERROR"
        return 1
    fi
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
            printf -v "$out_var" '%s' "$count"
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
            printf -v "$out_var" '%s' "ERROR"
            return 1
            ;;
    esac
}

if [[ -f "$DEPENDABOT_CONFIG" ]]; then
    if ! _count_pattern_hits ecosystem_count '^[[:space:]]*-[[:space:]]*package-ecosystem:' "$DEPENDABOT_CONFIG" "count of package-ecosystem entries in dependabot config must use a valid regex"; then
        ecosystem_count="ERROR"
    fi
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
        elif [[ "$ecosystem_count" -ne 7 ]]; then
            contract_record_failure \
                "dependabot config must declare exactly 7 package-ecosystem entries (gomod, root npm, web npm, github-actions, docker devcontainer, docker-compose /docker (all compose files), devcontainers)" \
                "$DEPENDABOT_CONFIG" \
                "count" \
                "found=${ecosystem_count} expected=7"
        fi
    fi
fi

# Compose image-tag updates must be handled via the dedicated
# docker-compose ecosystem on /docker (not folded into the generic docker
# updater block). Keep this explicit so Dependabot coverage matches the
# current GitHub ecosystem model.
while IFS='|' read -r literal description; do
    assert_fixed_string_in_file "$literal" "$description" "$DEPENDABOT_CONFIG"
done <<'EOF'
package-ecosystem: "docker-compose"|dependabot config must define a docker-compose ecosystem updater
directory: "/docker"|dependabot config must target /docker for compose image tag updates
EOF

# Ensure docker-compose and /docker belong to the same update block,
# not two unrelated entries that would otherwise satisfy global
# fixed-string checks independently.
if [[ -f "$DEPENDABOT_CONFIG" ]]; then
    if ! awk '
        /^[[:space:]]*-[[:space:]]*package-ecosystem:[[:space:]]*"docker-compose"[[:space:]]*$/ { in_docker_compose=1; next }
        in_docker_compose && /^[[:space:]]*-[[:space:]]*package-ecosystem:/ { in_docker_compose=0 }
        in_docker_compose && /^[[:space:]]*directory:[[:space:]]*"\/docker"[[:space:]]*$/ { found=1; exit }
        END { exit(found ? 0 : 1) }
    ' "$DEPENDABOT_CONFIG"; then
        contract_record_failure \
            "dependabot config must define package-ecosystem=\"docker-compose\" and directory=\"/docker\" in the same updates entry" \
            "$DEPENDABOT_CONFIG" \
            "block-scope" \
            "docker-compose updater missing directory=/docker within its own block"
    fi
fi

# Counterpart invariant: the declared web/package.json (and root
# package.json) deps must not themselves carry any pre-release version
# token in `dependencies`, `devDependencies`, `peerDependencies`,
# `optionalDependencies`, npm `overrides`, or yarn `resolutions`.
# This keeps the canonical manifests on stable versions and prevents
# churn where prerelease pins drift unexpectedly during update cycles.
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
                    "package.json must not declare pre-release version tokens in dependencies/devDependencies/peerDependencies/optionalDependencies/overrides/resolutions" \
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

if ! node --input-type=module - "$DEPENDABOT_CONFIG" <<'EOF'
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { matchesGlob } from "node:path/posix";
import { parse } from "yaml";

const { updates } = parse(readFileSync(process.argv[2], "utf8"));
const root = updates.find(
  (entry) => entry["package-ecosystem"] === "npm" && entry.directory === "/",
);
assert.ok(root, "root npm updater is required");
const limit = root["open-pull-requests-limit"];
assert.ok(
  Number.isInteger(limit) && limit >= 2,
  "a pending Expo SDK PR must leave room for unrelated npm updates",
);

const groups = Object.entries(root.groups);
function matches(pattern, name) {
  return pattern === "*" || matchesGlob(name, pattern);
}
function firstGroup(name, updateType) {
  return groups.find(
    ([, group]) =>
      (group["applies-to"] ?? "version-updates") === "version-updates" &&
      (group["update-types"]?.includes(updateType) ?? true) &&
      group.patterns?.some((pattern) => matches(pattern, name)) &&
      !group["exclude-patterns"]?.some((pattern) => matches(pattern, name)),
  )?.[0];
}

const examplesByGroup = {
  "npm-root-expo-sdk": [
    "expo",
    "expo-router",
    "@expo/fingerprint",
    "react",
    "react-dom",
    "@types/react",
    "react-native",
    "react-native-screens",
    "typescript",
  ],
  "npm-root-all-updates": ["prettier", "vitest", "@babel/parser"],
};
for (const [group, names] of Object.entries(examplesByGroup)) {
  for (const name of names) {
    for (const type of ["major", "minor", "patch"]) {
      assert.equal(firstGroup(name, type), group, `${name} ${type} must use ${group}`);
    }
  }
}
EOF
then
    contract_record_failure \
        "Expo SDK updates must have a separate root npm PR group" \
        "$DEPENDABOT_CONFIG" \
        "expo-sdk-group" \
        "group mobile dependencies first and leave a PR slot for unrelated npm updates"
fi

contract_finish
