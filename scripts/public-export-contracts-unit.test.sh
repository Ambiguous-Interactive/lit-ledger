#!/usr/bin/env bash
set -euo pipefail

# Behavior fixtures for scripts/public-export-contracts.test.sh (O5,
# #370). The main contract can only be exercised against the real tree,
# so this companion builds throwaway git repositories and proves both
# directions of every gate:
#
#   - the large-file gate fails on a fixture with an unallowlisted
#     tracked file over 1 MiB, passes when it is allowlisted, and
#     treats exactly-threshold files as compliant;
#   - stale allowlist entries (file untracked or under threshold) fail;
#   - the exclusion-manifest gate fails on missing reasons, orphan
#     reasons, stale entries, unsorted/duplicate entries, and tracked
#     internal paths without manifest coverage, and passes a clean
#     manifest.
#
# Each fixture copies the contract script into the throwaway repo (the
# exec-bit-contracts-unit pattern) and runs it there with the fixture
# allowlist/manifest, so the repo root, index, and data files are all
# fixture-local.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

readonly CONTRACT_SCRIPT="scripts/public-export-contracts.test.sh"
readonly CONTRACT_LIB="scripts/lib/contract-assertions.sh"

contract_init "public-export contract behavior"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assign_fixture_temp_dir() {
    local out_var="$1"
    local description="$2"
    local template="$3"
    if ! contract_assign_temp_dir "$out_var" "$description" "$CONTRACT_SCRIPT" "tempdir" "$template"; then
        contract_finish
    fi
}

copy_contract_under_test() {
    local repo="$1"
    mkdir -p "$repo/scripts/lib"
    cp "$REPO_ROOT/$CONTRACT_SCRIPT" "$repo/$CONTRACT_SCRIPT"
    cp "$REPO_ROOT/$CONTRACT_LIB" "$repo/$CONTRACT_LIB"
    chmod +x "$repo/$CONTRACT_SCRIPT"
}

init_fixture_repo() {
    local repo="$1"
    (
        set -euo pipefail
        cd "$repo"
        git init --initial-branch=main >/dev/null 2>&1
        git config user.email "public-export-contract@example.invalid"
        git config user.name "Public Export Contract"
        copy_contract_under_test "$repo"
    )
}

# write_allowlist <repo> [entry lines...]: writes the fixture allowlist.
write_allowlist() {
    local repo="$1"
    shift
    {
        echo "# fixture allowlist"
        if (( $# > 0 )); then
            printf '%s\n' "$@"
        fi
    } >"$repo/scripts/large-file-allowlist.txt"
}

# write_manifest <repo> [entry lines...]: writes the fixture manifest.
write_manifest() {
    local repo="$1"
    shift
    {
        echo "# fixture manifest"
        if (( $# > 0 )); then
            printf '%s\n' "$@"
        fi
    } >"$repo/public-export.manifest"
}

add_file() {
    local repo="$1"
    local path="$2"
    local bytes="${3:-16}"
    mkdir -p "$repo/$(dirname "$path")"
    head -c "$bytes" </dev/zero >"$repo/$path"
    (
        set -euo pipefail
        cd "$repo"
        git add -- "./$path"
    )
}

# stage_existing_file tracks a file whose content was already written
# (add_file would replace that content with zero bytes).
stage_existing_file() {
    local repo="$1"
    local path="$2"
    (
        set -euo pipefail
        cd "$repo"
        git add -f -- "./$path"
    )
}

# Fixture entry blocks.
readonly BIG_PATH="assets/big.bin"
readonly BIG_REASON="    Reviewed fixture binary for the contract behavior test."

# run_case <name> <expected: pass|fail> <expected needle> <setup function>
#           [export-signal]: pass a non-empty fifth argument to run the
# contract with LIT_LEDGER_PUBLIC_EXPORT=1, the signal the export gate
# runner sets inside an export.
run_case() {
    local name="$1"
    local expected="$2"
    local expected_needle="$3"
    local setup_fn="$4"
    local export_signal="${5:-}"

    local tmpdir repo output rc=0
    assign_fixture_temp_dir tmpdir \
        "public-export contract fixture temp dir must be creatable" \
        "${TMPDIR:-/tmp}/public-export-contract-XXXXXX"
    repo="$tmpdir/repo"
    mkdir -p "$repo"
    init_fixture_repo "$repo"
    "$setup_fn" "$repo"

    if [[ -n "$export_signal" ]]; then
        output="$(cd "$repo" && env LIT_LEDGER_PUBLIC_EXPORT=1 bash scripts/public-export-contracts.test.sh 2>&1)" || rc=$?
    else
        # Strip an inherited signal: when this suite runs inside an
        # export, the no-signal cases must not pick it up.
        output="$(cd "$repo" && env -u LIT_LEDGER_PUBLIC_EXPORT bash scripts/public-export-contracts.test.sh 2>&1)" || rc=$?
    fi

    case "$expected" in
        pass)
            if [[ "$rc" -ne 0 ]]; then
                printf '%s\n' "$output" | sed 's/^/    /' >&2
                rm -rf "$tmpdir"
                fail "$name expected pass but failed with rc=$rc"
            fi
            ;;
        fail)
            if [[ "$rc" -eq 0 ]]; then
                printf '%s\n' "$output" | sed 's/^/    /' >&2
                rm -rf "$tmpdir"
                fail "$name expected failure but passed"
            fi
            ;;
        *)
            rm -rf "$tmpdir"
            fail "unknown expectation: $expected"
            ;;
    esac

    if [[ -n "$expected_needle" && "$output" != *"$expected_needle"* ]]; then
        printf '%s\n' "$output" | sed 's/^/    /' >&2
        rm -rf "$tmpdir"
        fail "$name missing expected output: $expected_needle"
    fi

    rm -rf "$tmpdir"
}

# --- Fixture setups ---------------------------------------------------------

setup_clean_small_tree() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo"
    add_file "$repo" "docs/note.md" 32
}

setup_large_file_unallowlisted() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo"
    add_file "$repo" "$BIG_PATH" 2097152
    add_file "$repo" "docs/note.md" 32
}

setup_large_file_allowlisted() {
    local repo="$1"
    write_allowlist "$repo" "$BIG_PATH" "$BIG_REASON"
    write_manifest "$repo"
    add_file "$repo" "$BIG_PATH" 2097152
}

setup_allowlist_missing_reason() {
    local repo="$1"
    write_allowlist "$repo" "$BIG_PATH"
    write_manifest "$repo"
    add_file "$repo" "$BIG_PATH" 2097152
}

setup_allowlist_small_file_stale() {
    local repo="$1"
    write_allowlist "$repo" "docs/note.md" "    Stale: this file is far under the threshold."
    write_manifest "$repo"
    add_file "$repo" "docs/note.md" 32
}

setup_boundary_exact_threshold() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo"
    add_file "$repo" "assets/exactly-one-mib.bin" 1048576
}

setup_allowlist_untracked_stale() {
    local repo="$1"
    write_allowlist "$repo" "assets/ghost.bin" "    Stale: this path was never tracked."
    write_manifest "$repo"
}

setup_manifest_missing_reason() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "GOAL.md"
    add_file "$repo" "GOAL.md" 32
}

setup_manifest_orphan_reason() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "    Orphan reason before any path line."
}

setup_manifest_stale_entry() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "progress/" "    Internal agent session logs." "docs/ghost.txt" "    Stale: never tracked."
}

setup_manifest_internal_uncovered() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo"
    add_file "$repo" "progress/keep.md" 32
}

setup_manifest_internal_covered() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "progress/" "    Internal agent session logs."
    add_file "$repo" "progress/keep.md" 32
}

setup_manifest_unsorted() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "progress/" "    Internal agent session logs." "GOAL.md" "    Internal rules."
    add_file "$repo" "GOAL.md" 32
    add_file "$repo" "progress/keep.md" 32
}

setup_manifest_duplicate() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "GOAL.md" "    Internal rules." "GOAL.md" "    Internal rules, again."
    add_file "$repo" "GOAL.md" 32
}

# Export context (O6a, #373): the export's provenance file flips the
# manifest gate. Entries must be absent from the tree; a tracked entry
# is an internal path that leaked into the public tree.
setup_export_context_clean() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "GOAL.md" "    Internal rules." "progress/" "    Internal agent session logs."
    printf '{\n  "schema": 1,\n  "sourceCommit": "0123456789abcdef0123456789abcdef01234567",\n  "fileCount": 2,\n  "manifestEntries": ["GOAL.md","progress/"],\n  "script": "scripts/export-public-tree.sh"\n}\n' >"$repo/.public-export.json"
    stage_existing_file "$repo" ".public-export.json"
    add_file "$repo" "docs/note.md" 32
}

setup_export_context_tracked_internal_path() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "GOAL.md" "    Internal rules."
    printf '{\n  "schema": 1,\n  "sourceCommit": "0123456789abcdef0123456789abcdef01234567",\n  "fileCount": 2,\n  "manifestEntries": ["GOAL.md"],\n  "script": "scripts/export-public-tree.sh"\n}\n' >"$repo/.public-export.json"
    stage_existing_file "$repo" ".public-export.json"
    add_file "$repo" "GOAL.md" 32
}

# An untracked provenance file must NOT flip the gate: CI only sees
# tracked content, so source context applies and the stale entry fails.
setup_export_context_untracked_provenance() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "GOAL.md" "    Internal rules."
    printf '{\n  "manifestEntries": ["GOAL.md"],\n}\n' >"$repo/.public-export.json"
    add_file "$repo" "docs/note.md" 32
}

# A tracked but inconsistent provenance file refuses export context with
# a manifest-drift failure.
setup_export_context_drifted_provenance() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "GOAL.md" "    Internal rules."
    printf '{\n  "schema": 1,\n  "sourceCommit": "0123456789abcdef0123456789abcdef01234567",\n  "fileCount": 2,\n  "manifestEntries": ["something-else"],\n  "script": "scripts/export-public-tree.sh"\n}\n' >"$repo/.public-export.json"
    stage_existing_file "$repo" ".public-export.json"
    add_file "$repo" "docs/note.md" 32
}

# Invalid JSON must not flip the gate even when its manifestEntries line
# matches the manifest: the tracked provenance file is validated first.
setup_export_context_malformed_provenance() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "GOAL.md" "    Internal rules."
    printf '{\n  "manifestEntries": ["GOAL.md"],\n}\n' >"$repo/.public-export.json"
    stage_existing_file "$repo" ".public-export.json"
    add_file "$repo" "docs/note.md" 32
}

# --- Cases ------------------------------------------------------------------

run_case "clean small tree passes" pass "" setup_clean_small_tree
run_case "unallowlisted tracked file over 1 MiB fails" fail "large-file" setup_large_file_unallowlisted
run_case "unallowlisted over-threshold path is named in the failure" fail "assets/big.bin" setup_large_file_unallowlisted
run_case "allowlisted over-threshold file passes" pass "" setup_large_file_allowlisted
run_case "allowlist entry without a reason fails" fail "reason" setup_allowlist_missing_reason
run_case "allowlist entry under the threshold is stale" fail "threshold" setup_allowlist_small_file_stale
run_case "file exactly at the 1 MiB threshold passes" pass "" setup_boundary_exact_threshold
run_case "allowlist entry for an untracked path is stale" fail "stale" setup_allowlist_untracked_stale
run_case "manifest entry without a reason fails" fail "reason" setup_manifest_missing_reason
run_case "manifest reason before any path fails" fail "orphan-reason" setup_manifest_orphan_reason
run_case "manifest entry for an untracked path is stale" fail "stale" setup_manifest_stale_entry
run_case "tracked internal path without manifest coverage fails" fail "internal" setup_manifest_internal_uncovered
run_case "tracked internal path with manifest coverage passes" pass "" setup_manifest_internal_covered
run_case "unsorted manifest entries fail" fail "sorted" setup_manifest_unsorted
run_case "duplicate manifest entries fail" fail "duplicate" setup_manifest_duplicate
run_case "export context passes when manifest entries stay untracked" pass "" setup_export_context_clean export-signal
run_case "export context fails when a manifest entry is tracked" fail "must not be tracked inside a public export" setup_export_context_tracked_internal_path export-signal
run_case "a consistent provenance file without the gate-runner signal stays source context" fail "stale" setup_export_context_clean
run_case "an untracked provenance file does not flip the gate" fail "stale" setup_export_context_untracked_provenance export-signal
run_case "a drifted provenance file refuses export context" fail "manifestEntries must match" setup_export_context_drifted_provenance
run_case "invalid JSON provenance cannot flip the gate" fail "stale" setup_export_context_malformed_provenance export-signal

# Valid JSON with the wrong structure is not export provenance either.
setup_export_context_mistyped_provenance() {
    local repo="$1"
    write_allowlist "$repo"
    write_manifest "$repo" "GOAL.md" "    Internal rules."
    printf '{\n  "schema": 2,\n  "sourceCommit": "0123456789abcdef0123456789abcdef01234567",\n  "fileCount": 2,\n  "manifestEntries": ["GOAL.md"],\n  "script": "scripts/export-public-tree.sh"\n}\n' >"$repo/.public-export.json"
    stage_existing_file "$repo" ".public-export.json"
    add_file "$repo" "docs/note.md" 32
}
run_case "a provenance file with the wrong schema cannot flip the gate" fail "stale" setup_export_context_mistyped_provenance export-signal

echo "PASS: public-export contract behavior fixtures (22 cases)"
contract_finish
