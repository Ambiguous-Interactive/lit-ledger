#!/usr/bin/env bash
# =============================================================================
# llm-context-test-refs.test.sh
#
# Contract test: every `<foo>_test.go` token cited in `.llm/context.md`
# must correspond to a real file under the repo (searched via `git ls-files`).
#
# Rationale: the Go-rules section of `.llm/context.md` pins specific contract
# tests ("Enforced by internal/.../foo_test.go") to concrete invariants. If
# one of those files is renamed or deleted, the doc silently rots — the
# reader can no longer find the invariant's enforcement. This test converts
# that silent drift into a hard-fail.
#
# The assertion is deliberately conservative:
#   - Extract any token matching [A-Za-z0-9_]+_test\.go from .llm/context.md.
#   - For each token, require at least one file under `git ls-files` whose
#     basename matches exactly.
#   - Negative smoke test at the end proves the check actually catches a
#     bogus filename.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly SCRIPT_DIR REPO_ROOT

readonly CONTEXT_FILE=".llm/context.md"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

cd "$REPO_ROOT"

if [[ ! -f "$CONTEXT_FILE" ]]; then
    fail "$CONTEXT_FILE must exist"
fi

# Collect referenced test basenames (dedup via sort -u).
referenced_tests=()
while IFS= read -r token; do
    [[ -z "$token" ]] && continue
    referenced_tests+=("$token")
done < <(grep -oE '[A-Za-z0-9_]+_test\.go' "$CONTEXT_FILE" | sort -u)

if [[ ${#referenced_tests[@]} -eq 0 ]]; then
    # Not a failure — the doc just might not cite any test files right now.
    echo "PASS: no <foo>_test.go tokens referenced in $CONTEXT_FILE"
    exit 0
fi

# Build a repo-wide basename index once so each lookup is O(1)-ish.
repo_test_basenames="$(mktemp)"
trap 'rm -f "$repo_test_basenames"' EXIT INT TERM HUP

git ls-files -z -- '*_test.go' \
    | tr '\0' '\n' \
    | awk -F/ '{print $NF}' \
    | sort -u > "$repo_test_basenames"

missing=()
for basename in "${referenced_tests[@]}"; do
    if ! grep -Fxq -- "$basename" "$repo_test_basenames"; then
        missing+=("$basename")
    fi
done

if [[ ${#missing[@]} -gt 0 ]]; then
    {
        echo "FAIL: $CONTEXT_FILE references test files that do not exist under the repo:"
        for m in "${missing[@]}"; do
            echo "  - $m"
        done
        echo ""
        echo "Either restore the missing test file, update the reference in $CONTEXT_FILE,"
        echo "or remove the stale Go rule."
    } >&2
    exit 1
fi

# Negative smoke test: the check must catch a bogus basename. Run an in-process
# probe with a synthetic missing reference and confirm the detection logic
# fires. This guards against a future refactor that silently short-circuits
# the positive path (e.g. always passes when grep is misquoted).
smoke_missing=()
bogus="zzz_this_contract_test_should_not_exist_test.go"
if grep -Fxq -- "$bogus" "$repo_test_basenames"; then
    fail "negative smoke sentinel '$bogus' accidentally exists — pick a new sentinel"
fi
smoke_ref=("$bogus")
for basename in "${smoke_ref[@]}"; do
    if ! grep -Fxq -- "$basename" "$repo_test_basenames"; then
        smoke_missing+=("$basename")
    fi
done
if [[ ${#smoke_missing[@]} -ne 1 ]]; then
    fail "negative smoke test failed: the detector did not flag the bogus sentinel"
fi

echo "PASS: ${#referenced_tests[@]} <foo>_test.go reference(s) in $CONTEXT_FILE resolve to real files"
