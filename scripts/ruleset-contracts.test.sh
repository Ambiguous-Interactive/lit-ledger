#!/usr/bin/env bash
set -euo pipefail

# ruleset-contracts.test.sh — pin the committed GitHub repository ruleset's
# required status check to the CI aggregation gate job's `name:`.
#
# Rationale: the merge gate on `main` is a single required status check
# whose context is the exact `name:` GitHub publishes for the `ci-success`
# job in .github/workflows/ci.yml ("CI Success"). The ruleset lives in
# .github/rulesets/main.json and is applied to GitHub via
# scripts/apply-rulesets.sh. If either side is edited without the other
# (e.g. the gate job is renamed, or someone re-adds a flaky/matrix check to
# the ruleset), the live branch protection silently stops matching the
# actual gate. This contract fails that drift in CI before it reaches main.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"
# shellcheck source=scripts/lib/ruleset-status-checks.sh
source "$SCRIPT_DIR/lib/ruleset-status-checks.sh"

cd "$REPO_ROOT"

readonly RULESET_JSON=".github/rulesets/main.json"
readonly CI_WORKFLOW=".github/workflows/ci.yml"

contract_init "ruleset contracts"

contract_assert_file_exists "$RULESET_JSON" "main ruleset definition must exist"
contract_assert_file_exists "$CI_WORKFLOW" "ci workflow must exist"

# Extract the gate job's published `name:` from ci.yml using the installed
# `yaml` package (the same parser scripts/check-ci-workflow-guards.mjs
# uses). This is the exact check-run context GitHub publishes for the gate.
gate_name=""
if ! _contract_file_missing "$CI_WORKFLOW"; then
    gate_name="$(node --input-type=module -e '
      import { readFile } from "node:fs/promises";
      import { parse } from "yaml";
      const wf = parse(await readFile(".github/workflows/ci.yml", "utf8"));
      const job = wf?.jobs?.["ci-success"];
      if (!job || typeof job.name !== "string") { process.exit(3); }
      process.stdout.write(job.name);
    ')" || contract_record_failure \
        "ci.yml must define ci-success gate job with a name" \
        "$CI_WORKFLOW" "job" "ci-success"
fi

# Extract the ruleset's required status-check contexts via jq.
contexts=()
ruleset_json_well_formed=0
if ! _contract_file_missing "$RULESET_JSON"; then
    contexts_file=""
    contexts_stderr=""
    if ! contract_assign_temp_file \
        contexts_file \
        "ruleset contexts temp output file must be creatable" \
        "$RULESET_JSON" \
        "tempfile"; then
        contract_finish
    fi
    if ! contract_assign_temp_file \
        contexts_stderr \
        "ruleset contexts stderr temp file must be creatable" \
        "$RULESET_JSON" \
        "tempfile"; then
        contract_finish
    fi
    if ruleset_required_check_contexts "$RULESET_JSON" >"$contexts_file" 2>"$contexts_stderr"; then
        while IFS= read -r context; do
            contexts+=("$context")
        done <"$contexts_file"
        ruleset_json_well_formed=1
    else
        contexts_diag="$(head -n1 "$contexts_stderr")"
        contract_record_failure \
            "ruleset required status check contexts must parse from well-formed JSON" \
            "$RULESET_JSON" "jq-error" "${contexts_diag:-unknown jq failure}"
        if jq -e . "$RULESET_JSON" >/dev/null 2>&1; then
            ruleset_json_well_formed=1
        fi
    fi
    rm -f "$contexts_file" "$contexts_stderr"
fi

# Exactly one required context: a second check (e.g. a flaky per-OS matrix
# leg) would reintroduce the broad-and-brittle gate this single-gate design
# replaced. Pin the count so re-adds fail the contract.
if [[ "${#contexts[@]}" -ne 1 ]]; then
    contract_record_failure \
        "ruleset must require EXACTLY ONE status check (the CI gate)" \
        "$RULESET_JSON" "required-check-count" "${#contexts[@]} (contexts: ${contexts[*]:-<none>})"
elif [[ -n "$gate_name" && "${contexts[0]}" != "$gate_name" ]]; then
    # The single required context must equal the gate job's name verbatim.
    contract_record_failure \
        "ruleset required check must match the CI gate job name" \
        "$RULESET_JSON" "context-vs-gate-name" "ruleset='${contexts[0]}' gate='${gate_name}'"
fi

# Sanity: enforcement must be active (a `disabled`/`evaluate` ruleset does
# not actually block merges).
if ! _contract_file_missing "$RULESET_JSON" && [[ "$ruleset_json_well_formed" -eq 1 ]]; then
    enforcement_stderr=""
    if ! contract_assign_temp_file \
        enforcement_stderr \
        "ruleset enforcement stderr temp file must be creatable" \
        "$RULESET_JSON" \
        "tempfile"; then
        contract_finish
    fi
    if enforcement="$(jq -r '.enforcement' "$RULESET_JSON" 2>"$enforcement_stderr")"; then
        if [[ "$enforcement" != "active" ]]; then
            contract_record_failure \
                "ruleset enforcement must be 'active'" \
                "$RULESET_JSON" "enforcement" "$enforcement"
        fi
    else
        enforcement_diag="$(head -n1 "$enforcement_stderr")"
        contract_record_failure \
            "ruleset enforcement must parse from ruleset JSON" \
            "$RULESET_JSON" "jq-error" "${enforcement_diag:-unknown jq failure}"
    fi
    rm -f "$enforcement_stderr"

    # Sanity: the ruleset must target refs/heads/main.
    ref_stderr=""
    if ! contract_assign_temp_file \
        ref_stderr \
        "ruleset ref stderr temp file must be creatable" \
        "$RULESET_JSON" \
        "tempfile"; then
        contract_finish
    fi
    set +e
    jq -e '.conditions.ref_name.include | index("refs/heads/main")' \
        "$RULESET_JSON" >/dev/null 2>"$ref_stderr"
    ref_rc=$?
    set -e
    if ((ref_rc != 0)); then
        if ((ref_rc > 1)); then
            ref_diag="$(head -n1 "$ref_stderr")"
            contract_record_failure \
                "ruleset ref_name.include must parse from ruleset JSON" \
                "$RULESET_JSON" "jq-error" "${ref_diag:-unknown jq failure}"
        else
            includes_stderr=""
            if ! contract_assign_temp_file \
                includes_stderr \
                "ruleset ref includes stderr temp file must be creatable" \
                "$RULESET_JSON" \
                "tempfile"; then
                contract_finish
            fi
            if includes="$(jq -rc '.conditions.ref_name.include' "$RULESET_JSON" 2>"$includes_stderr")"; then
                contract_record_failure \
                    "ruleset must include refs/heads/main in conditions.ref_name.include" \
                    "$RULESET_JSON" "ref_name.include" "$includes"
            else
                includes_diag="$(head -n1 "$includes_stderr")"
                contract_record_failure \
                    "ruleset ref_name.include must parse from ruleset JSON" \
                    "$RULESET_JSON" "jq-error" "${includes_diag:-unknown jq failure}"
            fi
            rm -f "$includes_stderr"
        fi
    fi
    rm -f "$ref_stderr"
fi

contract_finish
