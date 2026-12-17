#!/usr/bin/env bash
set -euo pipefail

# =============================================================================
# mirror-contracts.test.sh
#
# Meta-guard for the generate/mirror contract category (context.md Rule 54).
#
# Every "must be byte-equal to a canonical source" contract is recorded in
# scripts/mirror-contracts.json. This meta-test asserts, for EACH registered
# entry, that:
#   1. its generate target exists in the Makefile,
#   2. its check target exists in the Makefile,
#   3. its check_script exists on disk,
#   4. the check is wired into the declared explicit-gate surface, AND
#   5. the check is wired into the declared agent-preflight surface
#      (preflight-agent-contracts.sh / agent-workflow-checks).
#   6. running the check on the clean tree passes (no live drift).
#
# This is the "the category cannot recur" guarantee: adding a new mirror
# contract without registering + wiring it (or registering it without real
# explicit-gate/preflight wiring) fails this test. It deliberately does NOT try to
# auto-discover every duplicated literal in the repo — it enforces the
# convention for declared contracts, keeping the guard robust, not fragile.
# =============================================================================

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

readonly MANIFEST="$REPO_ROOT/scripts/mirror-contracts.json"
readonly MAKEFILE="$REPO_ROOT/Makefile"

contract_init "mirror contracts registry"

contract_assert_file_exists "$MANIFEST" "mirror-contracts manifest must exist"
contract_assert_file_exists "$MAKEFILE" "Makefile must exist"

if ! command -v python3 >/dev/null 2>&1; then
    contract_record_failure \
        "mirror-contracts meta-test requires python3 to parse the manifest" \
        "$MANIFEST" \
        "tooling" \
        "python3"
    contract_finish
fi

# Emit one tab-separated record per contract:
#   name<TAB>generate_target<TAB>check_target<TAB>check_script<TAB>
#   explicit_gate_surface<TAB>explicit_gate_target<TAB>explicit_gate_reference<TAB>
#   preflight_surface<TAB>preflight_reference<TAB>dispatch_kind<TAB>dispatch_flag<TAB>
#   dispatch_target<TAB>dispatch_script_variable
# Fail closed if any required field is missing/empty so a malformed entry is a
# hard failure rather than silently skipped.
records="$(python3 - "$MANIFEST" <<'PY'
import json
import sys

path = sys.argv[1]
with open(path, encoding="utf-8") as fh:
    data = json.load(fh)

contracts = data.get("contracts")
if not isinstance(contracts, list) or not contracts:
    sys.stderr.write("manifest has no contracts list\n")
    sys.exit(3)

required_top = ("name", "generate_target", "check_target", "check_script")
rows = []
for entry in contracts:
    for key in required_top:
        if not entry.get(key):
            sys.stderr.write(f"contract entry missing field {key!r}: {entry!r}\n")
            sys.exit(3)
    for nested in ("explicit_gate", "preflight"):
        block = entry.get(nested)
        if not isinstance(block, dict) or not block.get("surface") or not block.get("reference"):
            sys.stderr.write(f"contract {entry['name']!r} missing {nested}.surface/reference\n")
            sys.exit(3)
    explicit_gate = entry["explicit_gate"]
    if explicit_gate["surface"] == "Makefile" and not explicit_gate.get("target"):
        sys.stderr.write(f"contract {entry['name']!r} Makefile explicit_gate missing target\n")
        sys.exit(3)
    preflight = entry["preflight"]
    dispatch = preflight.get("dispatch")
    if not isinstance(dispatch, dict) or not dispatch.get("kind") or not dispatch.get("flag"):
        sys.stderr.write(f"contract {entry['name']!r} missing preflight.dispatch kind/flag\n")
        sys.exit(3)
    kind = dispatch["kind"]
    if kind == "make-target":
        if not dispatch.get("target"):
            sys.stderr.write(f"contract {entry['name']!r} make-target dispatch missing target\n")
            sys.exit(3)
    elif kind == "script":
        if not dispatch.get("script_variable"):
            sys.stderr.write(f"contract {entry['name']!r} script dispatch missing script_variable\n")
            sys.exit(3)
    else:
        sys.stderr.write(f"contract {entry['name']!r} has unsupported preflight.dispatch.kind {kind!r}\n")
        sys.exit(3)
    rows.append(
        "\t".join(
            [
                entry["name"],
                entry["generate_target"],
                entry["check_target"],
                entry["check_script"],
                explicit_gate["surface"],
                explicit_gate.get("target", ""),
                explicit_gate["reference"],
                preflight["surface"],
                preflight["reference"],
                kind,
                dispatch["flag"],
                dispatch.get("target") or "-",
                dispatch.get("script_variable") or "-",
            ]
        )
    )
print("\n".join(rows))
PY
)" || {
    contract_record_failure \
        "mirror-contracts manifest must parse and every entry must carry all required fields" \
        "$MANIFEST" \
        "manifest-shape" \
        "python3 parse"
    contract_finish
}

# Track that the three known contracts are present (seed expectation). A future
# contract is added by extending the manifest; dropping a seed is a regression.
seen_settings_registry=false
seen_skills_index=false
seen_postgres_contract_step=false

# escape_for_ere converts a literal reference string into an ERE-safe pattern
# for assert_pattern_in_file (which uses grep -E). It neutralizes EVERY ERE
# metacharacter so the escaper is robust for any future reference string, not
# just the ones in the manifest today: ] ^ $ . | ? * + ( ) { } [ are all
# escaped. The bracket class is ordered so a literal `]` is first (closing the
# class is then unambiguous) and `[` is last/adjacent to the final `]` — never
# adjacent to `.`, `=`, or `:`, which would otherwise be misparsed as the start
# of a `[.collating.]`/`[=equiv=]`/`[:class:]` symbol by some sed builds.
# A literal backslash is intentionally NOT escaped: it is not an ERE
# metacharacter on its own and our reference strings never contain one (escaping
# it portably across sed implementations is fraught; assert the absence instead).
escape_for_ere() {
    # shellcheck disable=SC2016 # single-quoted sed program is intentional; no shell expansion wanted.
    printf '%s' "$1" | sed 's/[]^$.|?*+(){}[]/\\&/g'
}

# assert_noncomment_reference asserts that a literal reference string appears
# in a file on at least one behavioral line, not merely in a comment. It strips
# full-line comments and inline `#` comments outside quotes before matching so a
# no-op `echo ok # check-target` line cannot satisfy wiring.
#
# Args: <reference-literal> <description> <file>
assert_noncomment_reference() {
    local reference="$1"
    local description="$2"
    local file="$3"

    if [[ ! -f "$file" ]]; then
        contract_record_failure "$description" "$file" "noncomment-reference-missing-file" "$reference"
        return 0
    fi

    local diag rc=0
    # python rc: 0 = found, 1 = absent, >1 = scanner error. The scanner strips
    # inline comments outside quotes so comment text never satisfies wiring.
    rc=0
    diag="$(python3 - "$file" "$reference" <<'PY' 2>&1
import sys

path = sys.argv[1]
reference = sys.argv[2]


def strip_inline_comment(line):
    out = []
    quote = ""
    escaped = False
    for ch in line:
        if quote:
            out.append(ch)
            if escaped:
                escaped = False
            elif ch == "\\":
                escaped = True
            elif ch == quote:
                quote = ""
            continue
        if ch in ("'", '"', "`"):
            quote = ch
            out.append(ch)
            continue
        if ch == "#":
            break
        out.append(ch)
    return "".join(out)


try:
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            behavioral = strip_inline_comment(line)
            if behavioral.strip() and reference in behavioral:
                sys.exit(0)
except OSError as exc:
    sys.stderr.write(str(exc))
    sys.exit(2)

sys.exit(1)
PY
)" || rc=$?
    case "$rc" in
        0) ;;
        1)
            contract_record_failure \
                "$description (reference appears only in comments, or not at all — wire it into a behavioral line)" \
                "$file" "noncomment-reference" "$reference"
            ;;
        *)
            contract_record_failure \
                "$description (scanner error while scanning for a behavioral reference)" \
                "$file" "noncomment-reference-scanner-error" "${reference}${diag:+ (${diag})}"
            ;;
    esac
}

extract_make_target_deps() {
    local target="$1"
    __CONTRACT_AWK_TARGET="$target" awk -F: '
        BEGIN { target = ENVIRON["__CONTRACT_AWK_TARGET"] }
        /^[^[:space:]#][^:]*:/ {
            if ($1 == target) {
                deps = $2
                sub(/##.*/, "", deps)
                print deps
                found = 1
                exit
            }
        }
        END { if (found != 1) exit 1 }
    ' "$MAKEFILE"
}

assert_make_target_depends_on() {
    local target="$1"
    local dep="$2"
    local description="$3"
    local deps

    if ! deps="$(extract_make_target_deps "$target")"; then
        contract_record_failure "$description" "$MAKEFILE" "make-target-missing" "$target"
        return 0
    fi
    deps="$(printf '%s\n' "$deps" | xargs)"
    if [[ " $deps " != *" $dep "* ]]; then
        contract_record_failure "$description" "$MAKEFILE" "make-target-deps" "${target}: ${deps:-<none>}"
    fi
}

assert_preflight_dispatch() {
    local name="$1"
    local check_target="$2"
    local check_script="$3"
    local pre_surface="$4"
    local dispatch_kind="$5"
    local dispatch_flag="$6"
    local dispatch_target="$7"
    local dispatch_script_var="$8"
    local preflight_file="$REPO_ROOT/$pre_surface"
    local invocation variable_assignment

    case "$dispatch_kind" in
        make-target)
            if [[ -z "$dispatch_target" ]]; then
                contract_record_failure \
                    "mirror contract '$name': make-target dispatch must declare a target" \
                    "$MANIFEST" "manifest-dispatch" "$name"
                return 0
            fi
            if [[ "$dispatch_target" != "$check_target" ]]; then
                contract_record_failure \
                    "mirror contract '$name': make-target dispatch must invoke the contract check_target" \
                    "$MANIFEST" "manifest-dispatch" "target=$dispatch_target check_target=$check_target"
            fi
            invocation="run_make_target_if_needed \"\$${dispatch_flag}\" \"$dispatch_target\""
            assert_noncomment_reference "$invocation" \
                "mirror contract '$name': preflight surface '$pre_surface' must invoke make target '$dispatch_target' behind '$dispatch_flag'" \
                "$preflight_file"
            ;;
        script)
            if [[ -z "$dispatch_script_var" ]]; then
                contract_record_failure \
                    "mirror contract '$name': script dispatch must declare a script_variable" \
                    "$MANIFEST" "manifest-dispatch" "$name"
                return 0
            fi
            variable_assignment="readonly ${dispatch_script_var}=\"\$REPO_ROOT/${check_script}\""
            assert_noncomment_reference "$variable_assignment" \
                "mirror contract '$name': preflight surface '$pre_surface' must bind '$dispatch_script_var' to '$check_script'" \
                "$preflight_file"
            invocation="run_contract_if_needed \"\$${dispatch_flag}\" \"\$${dispatch_script_var}\""
            assert_noncomment_reference "$invocation" \
                "mirror contract '$name': preflight surface '$pre_surface' must invoke '$check_script' behind '$dispatch_flag'" \
                "$preflight_file"
            ;;
        *)
            contract_record_failure \
                "mirror contract '$name': unsupported preflight dispatch kind" \
                "$MANIFEST" "manifest-dispatch" "$dispatch_kind"
            ;;
    esac
}

while IFS=$'\t' read -r name generate_target check_target check_script gate_surface gate_target gate_ref pre_surface pre_ref dispatch_kind dispatch_flag dispatch_target dispatch_script_var; do
    [[ -z "$name" ]] && continue
    [[ "$dispatch_target" == "-" ]] && dispatch_target=""
    [[ "$dispatch_script_var" == "-" ]] && dispatch_script_var=""

    case "$name" in
        settings-registry) seen_settings_registry=true ;;
        skills-index) seen_skills_index=true ;;
        postgres-contract-step) seen_postgres_contract_step=true ;;
    esac

    # 1+2: generate and check targets must be defined in the Makefile.
    assert_pattern_in_file "^$(escape_for_ere "$generate_target"):" \
        "mirror contract '$name': generate target '$generate_target' must be a Makefile target" \
        "$MAKEFILE"
    assert_pattern_in_file "^$(escape_for_ere "$check_target"):" \
        "mirror contract '$name': check target '$check_target' must be a Makefile target" \
        "$MAKEFILE"

    # 3: the check script must exist on disk.
    contract_assert_file_exists "$REPO_ROOT/$check_script" \
        "mirror contract '$name': check script '$check_script' must exist"

    # 4: explicit-gate surface must reference the check on a BEHAVIORAL line
    #    (full verification outside default hooks) — a comment mention does
    #    not satisfy the contract.
    contract_assert_file_exists "$REPO_ROOT/$gate_surface" \
        "mirror contract '$name': explicit-gate surface '$gate_surface' must exist"
    assert_noncomment_reference "$gate_ref" \
        "mirror contract '$name': explicit-gate surface '$gate_surface' must reference '$gate_ref'" \
        "$REPO_ROOT/$gate_surface"
    if [[ "$gate_surface" == "Makefile" ]]; then
        assert_make_target_depends_on "$gate_target" "$check_target" \
            "mirror contract '$name': explicit Makefile gate '$gate_target' must depend on check target '$check_target'"
    fi

    # 5: agent-preflight surface must reference the check on a BEHAVIORAL line
    #    (shift-left) AND must carry the registered dispatch invocation — a
    #    comment mention or unrelated behavioral text does not satisfy the
    #    contract.
    contract_assert_file_exists "$REPO_ROOT/$pre_surface" \
        "mirror contract '$name': preflight surface '$pre_surface' must exist"
    assert_noncomment_reference "$pre_ref" \
        "mirror contract '$name': preflight surface '$pre_surface' must reference '$pre_ref'" \
        "$REPO_ROOT/$pre_surface"
    if [[ "$pre_surface" == "Makefile" ]]; then
        assert_make_target_depends_on "$gate_target" "$check_target" \
            "mirror contract '$name': preflight Makefile gate '$gate_target' must depend on check target '$check_target'"
    else
        assert_preflight_dispatch "$name" "$check_target" "$check_script" "$pre_surface" \
            "$dispatch_kind" "$dispatch_flag" "$dispatch_target" "$dispatch_script_var"
    fi
done <<< "$records"

if [[ "$seen_settings_registry" != true ]]; then
    contract_record_failure "mirror-contracts manifest must register settings-registry" "$MANIFEST" "seed" "settings-registry"
fi
if [[ "$seen_skills_index" != true ]]; then
    contract_record_failure "mirror-contracts manifest must register skills-index" "$MANIFEST" "seed" "skills-index"
fi
if [[ "$seen_postgres_contract_step" != true ]]; then
    contract_record_failure "mirror-contracts manifest must register postgres-contract-step" "$MANIFEST" "seed" "postgres-contract-step"
fi

# 6: running each check on the clean tree must pass. Gated behind RUN_MIRROR_CHECKS
# (default on) so the meta-test stays self-contained but a fast structural-only
# pass is available via RUN_MIRROR_CHECKS=0 (used when the toolchains the checks
# need — go, pwsh, npx — are unavailable).
if [[ "${RUN_MIRROR_CHECKS:-1}" == "1" ]]; then
    mirror_check_log=""
    if ! contract_assign_temp_file \
        mirror_check_log \
        "mirror live-check output log temp file must be creatable" \
        "$MAKEFILE" \
        "tempfile" \
        "${TMPDIR:-/tmp}/mirror-check-XXXXXX"; then
        contract_finish
    fi
    while IFS=$'\t' read -r name _gen check_target _rest; do
        [[ -z "$name" ]] && continue
        if ! ( cd "$REPO_ROOT" && make "$check_target" ) >"$mirror_check_log" 2>&1; then
            sed 's/^/    /' "$mirror_check_log" >&2 || true
            contract_record_failure \
                "mirror contract '$name': check target '$check_target' must pass on the clean tree (live drift detected)" \
                "$MAKEFILE" \
                "live-check" \
                "make $check_target"
        fi
    done <<< "$records"
    rm -f "$mirror_check_log"
fi

contract_finish
