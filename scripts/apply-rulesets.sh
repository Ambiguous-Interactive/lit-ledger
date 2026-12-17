#!/usr/bin/env bash
set -euo pipefail

# apply-rulesets.sh — apply the committed GitHub repository ruleset to the
# remote repository so the required-status-check configuration is
# version-controlled and drift-proof.
#
# What it does:
#   Reads .github/rulesets/main.json (the single source of truth for the
#   `main` branch protection ruleset, including the one required status
#   check that gates merges) and creates or updates the matching ruleset on
#   GitHub via the REST API. The required check name is pinned to the CI
#   gate job's `name:` by scripts/ruleset-contracts.test.sh, so the file in
#   git and the live GitHub configuration cannot silently diverge.
#
# Requirements:
#   - `gh` (GitHub CLI) authenticated with an ADMIN-capable credential.
#     Repository rulesets require administration permissions: either a
#     classic token with `repo` + `admin:repo_hook` scope (org/repo admin),
#     or a fine-grained PAT with "Administration: write" on this repo.
#     A read-only or contents-only token will get a 403 here.
#   - `jq`.
#   - `node` with the repo's `yaml` package available, used to parse the
#     ci-success job name from .github/workflows/ci.yml before any mutation.
#
# This script is NOT run in CI (CI has no admin credential and must not
# mutate branch protection). It is an operator/maintainer tool. It is
# idempotent and safe to re-run: it locates the ruleset by name and PUTs
# the committed definition over it (or POSTs if it does not yet exist).
#
# After a successful apply it AUDITS the live repository for stale/duplicate
# required status checks: applying this ruleset does NOT remove required
# checks configured elsewhere (classic branch protection or other rulesets). A
# leftover check that no longer runs — e.g. the old "LLM Instructions Lint"
# after it was folded into the main CI workflow — will block PRs forever in
# "Expected — waiting". The classic-protection audit inspects BOTH the legacy
# `contexts` array and the modern app-scoped `checks` required checks (GitHub
# is deprecating `contexts` in favor of `checks`), so an app-registered stale
# check is not invisible. The operator MUST remove any such stale/duplicate
# required check so the gate's check is configured only by the managed ruleset
# on main; the audit warns about every offending context it finds and exits
# nonzero until the live configuration is clean.
#
# Target repo:
#   The repo is AUTO-DETECTED from the current `gh` repo (the local clone's
#   remote, honoring any `gh repo set-default`) — there is no hardcoded
#   default, so a fork/clone never silently mutates an upstream repo. Set
#   REPO=owner/name to override the detection explicitly. Detection is
#   FAIL-CLOSED: if it cannot resolve a valid `owner/name`, the script
#   refuses to run rather than guessing a target for branch-protection
#   mutations.
#
# Usage:
#   bash scripts/apply-rulesets.sh                   # auto-detect target repo
#   REPO=owner/name bash scripts/apply-rulesets.sh   # explicit override

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
# shellcheck source=scripts/lib/ruleset-status-checks.sh
source "$SCRIPT_DIR/lib/ruleset-status-checks.sh"

RULESET_JSON="${APPLY_RULESETS_RULESET_JSON:-$REPO_ROOT/.github/rulesets/main.json}"
CI_WORKFLOW="$REPO_ROOT/.github/workflows/ci.yml"

if ! command -v gh >/dev/null 2>&1; then
    echo "apply-rulesets: 'gh' (GitHub CLI) is required but was not found in PATH." >&2
    echo "Install it from https://cli.github.com/ and authenticate an admin-capable token." >&2
    exit 1
fi

if ! command -v jq >/dev/null 2>&1; then
    echo "apply-rulesets: 'jq' is required but was not found in PATH." >&2
    exit 1
fi

# resolve_target_repo decides which repo this branch-protection mutator
# targets and echoes the validated `owner/name` on stdout (nothing else),
# so the caller can capture it cleanly via `REPO="$(resolve_target_repo)" || exit 1`.
# We echo rather than set a global because a pure stdout contract is the
# simplest shape to unit-test (a stub `gh` plus a captured substitution)
# and keeps the function free of side effects on shared state.
#
# Precedence:
#   1. If REPO is set and non-empty, it is used verbatim (operator override)
#      and is NOT cross-checked against detection — an explicit override is
#      authoritative even if detection would disagree or fail.
#   2. Otherwise auto-detect via `gh repo view` (the canonical gh resolution
#      that respects the clone's remote + `gh repo set-default`).
#
# Either source MUST match the strict `owner/name` shape (exactly one slash,
# non-empty owner and name, only GitHub-legal owner/repo characters), and
# neither segment may be `.` or `..` (a path-traversal-shaped value that would
# escape `repos/$REPO/...` when interpolated into the API path). The function
# fails closed (message to stderr + return 1) when detection fails or the value
# is malformed, telling the operator to re-run with REPO=owner/name.
#
# CALLER CONTRACT: this function runs in a command-substitution subshell and
# signals failure via a nonzero return. The caller MUST capture it as
# `REPO="$(resolve_target_repo)" || exit 1` so the fail-closed path aborts the
# script. Do NOT wrap the call in `local REPO=...` or `if REPO=...` — those
# swallow the substitution's nonzero status and silently break fail-closed.
resolve_target_repo() {
    local repo detect_rc=0 owner name
    if [[ -n "${REPO:-}" ]]; then
        repo="$REPO"
    else
        repo="$(gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null)" || detect_rc=$?
        if ((detect_rc != 0)) || [[ -z "$repo" ]]; then
            echo "apply-rulesets: could not auto-detect the target repo from the current 'gh' context." >&2
            echo "apply-rulesets: re-run with an explicit target, e.g. 'REPO=owner/name bash scripts/apply-rulesets.sh'." >&2
            return 1
        fi
    fi
    if [[ ! "$repo" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]]; then
        echo "apply-rulesets: resolved target repo '$repo' is not a valid 'owner/name'." >&2
        echo "apply-rulesets: re-run with an explicit target, e.g. 'REPO=owner/name bash scripts/apply-rulesets.sh'." >&2
        return 1
    fi
    # The regex guarantees exactly one slash, so split on it and reject a
    # segment that is exactly `.` or `..`. Real GitHub owners/repos are never
    # `.`/`..`, but those segments are path-traversal-shaped once interpolated
    # into `repos/$REPO/...`. Legit names like `.github`, `foo.bar`, `a-b_c`
    # are unaffected (only the exact `.`/`..` segments are rejected).
    owner="${repo%/*}"
    name="${repo#*/}"
    if [[ "$owner" == "." || "$owner" == ".." || "$name" == "." || "$name" == ".." ]]; then
        echo "apply-rulesets: resolved target repo '$repo' is not a valid 'owner/name'." >&2
        echo "apply-rulesets: re-run with an explicit target, e.g. 'REPO=owner/name bash scripts/apply-rulesets.sh'." >&2
        return 1
    fi
    printf '%s\n' "$repo"
}

REPO="$(resolve_target_repo)" || exit 1

if [[ ! -f "$RULESET_JSON" ]]; then
    echo "apply-rulesets: ruleset definition not found: $RULESET_JSON" >&2
    exit 1
fi

name_stderr="$(mktemp)"
if ! NAME="$(jq -r .name "$RULESET_JSON" 2>"$name_stderr")"; then
    name_diag="$(head -n1 "$name_stderr")"
    rm -f "$name_stderr"
    echo "apply-rulesets: could not parse top-level .name from $RULESET_JSON." >&2
    if [[ -n "$name_diag" ]]; then
        echo "apply-rulesets: jq: $name_diag" >&2
    fi
    exit 1
fi
rm -f "$name_stderr"
if [[ -z "$NAME" || "$NAME" == "null" ]]; then
    echo "apply-rulesets: ruleset JSON is missing a top-level .name: $RULESET_JSON" >&2
    exit 1
fi

format_context_list() {
    local joined=""
    local context

    for context in "$@"; do
        if [[ -z "$context" ]]; then
            context="<empty>"
        elif [[ "$context" =~ ^[[:space:]]+$ ]]; then
            context="<blank>"
        fi
        if [[ -z "$joined" ]]; then
            joined="$context"
        else
            joined="$joined, $context"
        fi
    done

    if [[ -z "$joined" ]]; then
        printf '<none>'
    else
        printf '%s' "$joined"
    fi
}

load_single_required_check() {
    local ruleset_json="$1"
    local contexts_file jq_stderr jq_diag
    local contexts=()

    contexts_file="$(mktemp)"
    jq_stderr="$(mktemp)"
    if ! ruleset_required_check_contexts "$ruleset_json" >"$contexts_file" 2>"$jq_stderr"; then
        jq_diag="$(head -n1 "$jq_stderr")"
        rm -f "$contexts_file" "$jq_stderr"
        echo "apply-rulesets: could not parse required status check contexts from $ruleset_json." >&2
        if [[ -n "$jq_diag" ]]; then
            echo "apply-rulesets: jq: $jq_diag" >&2
        fi
        return 1
    fi
    rm -f "$jq_stderr"
    while IFS= read -r context; do
        contexts+=("$context")
    done <"$contexts_file"
    rm -f "$contexts_file"

    if [[ "${#contexts[@]}" -ne 1 || "${contexts[0]:-}" =~ ^[[:space:]]*$ ]]; then
        echo "apply-rulesets: ruleset JSON must define exactly one non-blank required status check context." >&2
        echo "apply-rulesets: found ${#contexts[@]} required context(s): $(format_context_list "${contexts[@]}")" >&2
        return 1
    fi

    printf '%s\n' "${contexts[0]}"
}

load_ci_success_gate_name() {
    local workflow="$1"

    node --input-type=module - "$workflow" <<'NODE'
import { readFile } from "node:fs/promises";
import { parse } from "yaml";

const workflowPath = process.argv[2];
const wf = parse(await readFile(workflowPath, "utf8"));
const job = wf?.jobs?.["ci-success"];
if (!job || typeof job.name !== "string" || job.name.trim() === "") {
  process.exit(3);
}
process.stdout.write(job.name);
NODE
}

ruleset_applies_to_main() {
    local ruleset_json="$1"

    node --input-type=module - "$SCRIPT_DIR/check-live-required-check.mjs" "$ruleset_json" <<'NODE'
import { readFile } from "node:fs/promises";
import { pathToFileURL } from "node:url";

const [modulePath, rulesetPath] = process.argv.slice(2);
try {
  const { rulesetAppliesToBranch } = await import(pathToFileURL(modulePath));
  const ruleset = JSON.parse(await readFile(rulesetPath, "utf8"));
  process.exit(rulesetAppliesToBranch(ruleset, "main", "main") ? 0 : 1);
} catch (error) {
  console.error(error.message);
  process.exit(2);
}
NODE
}

required_check="$(load_single_required_check "$RULESET_JSON")" || exit 1
ci_success_gate_name="$(load_ci_success_gate_name "$CI_WORKFLOW")" || {
    echo "apply-rulesets: could not parse ci-success job name from $CI_WORKFLOW." >&2
    exit 1
}
if [[ "$required_check" != "$ci_success_gate_name" ]]; then
    echo "apply-rulesets: ruleset required check must match the ci-success job name before GitHub mutation." >&2
    echo "apply-rulesets: ruleset='$required_check' ci-success='$ci_success_gate_name'" >&2
    exit 1
fi

# Fail if OTHER required status checks could block PRs.
# The hazard: a stale required check (e.g. the old "LLM Instructions Lint"
# after folding) no longer runs, so it never reports and PRs hang forever
# in "Expected — waiting". This audit collects required contexts from
# (a) classic branch protection and (b) every OTHER ruleset, then warns
# about any context outside the managed ruleset, including duplicate
# "$required_check" entries configured through classic protection or another
# ruleset.
audit_stale_required_checks() {
    local managed_ruleset_id="${1:-}"
    local stale=() audit_failures=() classic classic_json ids ids_json id ctx rc=0
    local ruleset_file ctxs_file
    local audit_stderr
    audit_stderr="$(mktemp)"
    # (a) Classic branch protection (endpoint 404s when none configured / ruleset-only).
    # Collect required contexts from BOTH the legacy `.contexts[]` array and the
    # modern app-scoped `.checks[].context` objects, de-duplicated. GitHub is
    # deprecating `contexts` in favor of `checks`, so a stale check registered
    # via an app only appears under `.checks[]` — a contexts-only audit would
    # miss it and PRs would hang forever in "Expected — waiting".
    set +e
    classic_json="$(gh api "repos/$REPO/branches/main/protection/required_status_checks" 2>"$audit_stderr")"
    rc=$?
    set -e
    # Missing classic branch protection is optional because this repo is
    # ruleset-managed. Other gh or jq failures make the audit incomplete.
    if ((rc != 0)); then
        if grep -Eq 'HTTP 404|Not Found' "$audit_stderr"; then
            classic_json="{}"
        else
            audit_failures+=("classic branch protection required-status-check audit failed (gh exit $rc)")
            classic_json="{}"
        fi
    fi
    : >"$audit_stderr"
    set +e
    classic="$(printf '%s' "$classic_json" \
        | jq -r '((.contexts // []) + ((.checks // []) | map(.context // empty))) | unique | .[]' 2>"$audit_stderr")"
    rc=$?
    set -e
    if ((rc != 0)); then
        audit_failures+=("classic branch protection required-status-check audit parse failed (jq exit $rc)")
        classic=""
    fi
    while IFS= read -r ctx; do
        [[ -z "$ctx" ]] && continue
        if [[ "$ctx" == "$required_check" ]]; then
            stale+=("classic branch protection: $ctx (duplicate; managed ruleset already requires it)")
        else
            stale+=("classic branch protection: $ctx")
        fi
    done <<<"$classic"
    # (b) Other active rulesets that apply to main. Keep inherited parent
    # rulesets in the audit because they can block repository PRs, but do not
    # flag disabled/evaluate/release-only rulesets that cannot block main.
    : >"$audit_stderr"
    set +e
    ids_json="$(gh api "repos/$REPO/rulesets?targets=branch&includes_parents=true" 2>"$audit_stderr")"
    rc=$?
    set -e
    if ((rc != 0)); then
        audit_failures+=("other-rulesets list audit failed (gh exit $rc)")
        ids_json="[]"
    fi
    : >"$audit_stderr"
    set +e
    ids="$(printf '%s' "$ids_json" | jq -r --arg managed_id "$managed_ruleset_id" '.[] | select((.id | tostring) != $managed_id) | .id' 2>"$audit_stderr")"
    rc=$?
    set -e
    if ((rc != 0)); then
        audit_failures+=("other-rulesets list audit parse failed (jq exit $rc)")
        ids=""
    fi
    while IFS= read -r id; do
        [[ -z "$id" ]] && continue
        ruleset_file="$(mktemp)"
        ctxs_file="$(mktemp)"
        set +e
        gh api "repos/$REPO/rulesets/$id" >"$ruleset_file" 2>/dev/null
        rc=$?
        set -e
        if ((rc != 0)); then
            audit_failures+=("ruleset $id required-status-check audit failed (gh exit $rc)")
            rm -f "$ruleset_file" "$ctxs_file"
            continue
        fi
        : >"$audit_stderr"
        set +e
        ruleset_applies_to_main "$ruleset_file" 2>"$audit_stderr"
        rc=$?
        set -e
        if ((rc == 1)); then
            rm -f "$ruleset_file" "$ctxs_file"
            continue
        fi
        if ((rc != 0)); then
            audit_failures+=("ruleset $id main-branch applicability audit failed (node exit $rc)")
            rm -f "$ruleset_file" "$ctxs_file"
            continue
        fi
        : >"$audit_stderr"
        set +e
        ruleset_required_check_contexts "$ruleset_file" >"$ctxs_file" 2>"$audit_stderr"
        rc=$?
        set -e
        if ((rc != 0)); then
            audit_failures+=("ruleset $id required-status-check audit parse failed (jq exit $rc)")
            rm -f "$ruleset_file" "$ctxs_file"
            continue
        fi
        while IFS= read -r ctx; do
            if [[ "$ctx" =~ ^[[:space:]]*$ ]]; then
                audit_failures+=("ruleset $id has a blank required status check context")
                continue
            fi
            if [[ "$ctx" == "$required_check" ]]; then
                stale+=("ruleset $id: $ctx (duplicate; managed ruleset already requires it)")
            else
                stale+=("ruleset $id: $ctx")
            fi
        done <"$ctxs_file"
        rm -f "$ruleset_file" "$ctxs_file"
    done <<<"$ids"
    if ((${#audit_failures[@]} > 0)); then
        echo "apply-rulesets: ERROR — stale required-status-check audit incomplete:" >&2
        printf '  - %s\n' "${audit_failures[@]}" >&2
        echo "apply-rulesets: refusing to report audit OK because required checks could not be fully inspected." >&2
        rm -f "$audit_stderr"
        return 1
    fi
    if ((${#stale[@]} > 0)); then
        echo "apply-rulesets: WARNING — required status checks outside the managed '$NAME' ruleset are configured:" >&2
        printf '  - %s\n' "${stale[@]}" >&2
        echo "apply-rulesets: a stale check that no longer runs (e.g. the old 'LLM Instructions Lint' after folding) will BLOCK PRs in 'Expected — waiting'." >&2
        echo "apply-rulesets: remove these so '$required_check' is configured only by the managed ruleset on main." >&2
        rm -f "$audit_stderr"
        return 1
    else
        echo "apply-rulesets: audit OK — '$required_check' is the only required status check on main."
    fi
    rm -f "$audit_stderr"
}

echo "apply-rulesets: target repo:    $REPO"
echo "apply-rulesets: ruleset name:   $NAME"
echo "apply-rulesets: required check: $required_check"

find_existing_ruleset_id() {
    local rulesets_json jq_stderr gh_stderr jq_diag rc=0 ids id count=0
    gh_stderr="$(mktemp)"
    jq_stderr="$(mktemp)"

    set +e
    rulesets_json="$(gh api "repos/$REPO/rulesets?includes_parents=false" 2>"$gh_stderr")"
    rc=$?
    set -e
    if ((rc != 0)); then
        echo "apply-rulesets: could not list existing rulesets for $REPO (gh exit $rc)." >&2
        rm -f "$gh_stderr" "$jq_stderr"
        return 1
    fi

    if ! ids="$(printf '%s' "$rulesets_json" \
        | jq -r --arg name "$NAME" '.[] | select(.name == $name) | .id' 2>"$jq_stderr")"; then
        jq_diag="$(head -n1 "$jq_stderr")"
        echo "apply-rulesets: could not parse existing rulesets for $REPO." >&2
        if [[ -n "$jq_diag" ]]; then
            echo "apply-rulesets: jq: $jq_diag" >&2
        fi
        rm -f "$gh_stderr" "$jq_stderr"
        return 1
    fi
    while IFS= read -r id; do
        [[ -z "$id" ]] && continue
        count=$((count + 1))
    done <<<"$ids"
    if ((count > 1)); then
        echo "apply-rulesets: found $count existing rulesets named '$NAME' in $REPO; refusing to choose one." >&2
        echo "apply-rulesets: remove duplicate same-name rulesets, then re-run." >&2
        rm -f "$gh_stderr" "$jq_stderr"
        return 1
    fi
    id="$(printf '%s\n' "$ids" | sed -n '/./{p;q;}')"

    rm -f "$gh_stderr" "$jq_stderr"
    printf '%s\n' "$id"
}

# Locate the existing managed ruleset, failing closed if the live repo contains
# duplicate same-name rulesets.
existing_id="$(find_existing_ruleset_id)" || exit 1

if [[ -n "$existing_id" ]]; then
    echo "apply-rulesets: updating existing ruleset id=$existing_id ..."
    managed_audit_id="$existing_id"
    result_id="$(
        gh api -X PUT "repos/$REPO/rulesets/$existing_id" \
            --input "$RULESET_JSON" \
            --jq '.id'
    )"
else
    echo "apply-rulesets: no existing ruleset named '$NAME'; creating ..."
    result_id="$(
        gh api -X POST "repos/$REPO/rulesets" \
            --input "$RULESET_JSON" \
            --jq '.id'
    )"
    managed_audit_id="$result_id"
fi

echo "apply-rulesets: SUCCESS — ruleset id=$result_id on $REPO now requires status check '$required_check'."
audit_stale_required_checks "$managed_audit_id"
