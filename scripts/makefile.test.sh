#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
MAKEFILE="$REPO_ROOT/Makefile"
DEV_RELIABILITY_DEPS_SCRIPT="$REPO_ROOT/scripts/check-dev-reliability-deps.sh"

contract_init "Makefile build dependencies and migrate guidance"

contract_assert_file_exists "$MAKEFILE" "Makefile must exist"
contract_assert_file_exists "$DEV_RELIABILITY_DEPS_SCRIPT" "dev reliability dependency preflight script must exist"

verify_contract_temp_available() {
  local probe_file probe_dir
  if ! contract_assign_temp_file probe_file "Makefile contract temp file must be creatable" "$SCRIPT_DIR/makefile.test.sh" "tempfile"; then
    contract_finish
  fi
  rm -f -- "$probe_file"

  if ! contract_assign_temp_dir probe_dir "Makefile contract temp dir must be creatable" "$SCRIPT_DIR/makefile.test.sh" "tempdir" "${TMPDIR:-/tmp}/lit-ledger-makefile-probe-XXXXXX"; then
    contract_finish
  fi
  rm -r -- "$probe_dir"
}

verify_contract_temp_available

assign_deps() {
  local out_var="$1"
  local target="$2"
  local line deps grep_stderr grep_out rc=0
  if ! contract_assign_temp_file grep_stderr "assign_deps grep stderr temp file must be creatable for target ${target}" "$MAKEFILE" "tempfile"; then
    printf -v "$out_var" '%s' ""
    return 0
  fi
  # Explicitly discriminate grep exit codes: 0 (match), 1 (no match -- an
  # empty `line` is the legitimate "no such target" outcome handled by
  # callers), 2+ (error: invalid regex, I/O). A bare `|| true` here would
  # silently treat a regex error as "no matching target" and mislabel the
  # failure downstream.
  grep_out="$(grep -E -- "^${target}:" "$MAKEFILE" 2>"$grep_stderr")" || rc=$?
  local stderr_output
  stderr_output="$(cat "$grep_stderr")"
  rm -f "$grep_stderr"
  case "$rc" in
    0|1) ;;
    *)
      local stderr_first_line="${stderr_output%%$'\n'*}"
      contract_record_failure \
        "assign_deps grep error for target ${target}" \
        "$MAKEFILE" \
        "grep-error" \
        "^${target}: (exit=$rc stderr=${stderr_first_line})"
      printf -v "$out_var" '%s' ""
      return 0
      ;;
  esac
  line="$(printf '%s\n' "$grep_out" | head -n1)"
  deps="${line#*:}"
  deps="${deps%%##*}"
  deps="$(printf '%s\n' "$deps" | xargs)"
  printf -v "$out_var" '%s' "$deps"
}

extract_target_block() {
  local target="$1"
  # `t` is concatenated into a regex below ($0 ~ ("^" t ...)), so it is
  # passed via ENVIRON (not `-v`): gawk strips unrecognised backslash
  # escapes from `-v` assignments, which would corrupt a regex operand.
  __CONTRACT_AWK_TARGET="$target" awk '
    BEGIN { in_target=0; t = ENVIRON["__CONTRACT_AWK_TARGET"] }
    $0 ~ ("^" t ":[[:space:]]") { in_target=1 }
    /^[^[:space:]#].*:/ && $0 !~ ("^" t ":[[:space:]]") { if (in_target) exit; in_target=0 }
    in_target { print }
  ' "$MAKEFILE"
}

target_recipe_body() {
  local target="$1"
  extract_target_block "$target" | sed -n '/^[[:space:]]/ { s/^[[:space:]]*//; p; }'
}

target_recipe_commands() {
  local target="$1"
  target_recipe_body "$target" | awk '
    {
      line = $0
      sub(/^[[:space:]]+/, "", line)
      sub(/^[@+-]+/, "", line)
      if (line ~ /^($|#)/) {
        next
      }
      sub(/[[:space:]]+#.*/, "", line)
      print line
    }
  '
}

target_bash_script_commands() {
  local target="$1"
  target_recipe_commands "$target" | awk '
    function strip_wrapping_quotes(value, first, last) {
      first = substr(value, 1, 1)
      last = substr(value, length(value), 1)
      if ((first == "\"" && last == "\"") || (first == sprintf("%c", 39) && last == sprintf("%c", 39))) {
        return substr(value, 2, length(value) - 2)
      }
      return value
    }
    function normalize_script_token(value, normalized) {
      normalized = strip_wrapping_quotes(value)
      sub(/^\.\//, "", normalized)
      sub(/^\$[(]REPO_ROOT[)]\//, "", normalized)
      sub(/^\$\{REPO_ROOT\}\//, "", normalized)
      sub(/^\$REPO_ROOT\//, "", normalized)
      sub(/^\$[(]CURDIR[)]\//, "", normalized)
      if (normalized ~ /^scripts\/[^[:space:];&|]+$/) {
        return normalized
      }
      return ""
    }
    function bash_script_arg(start_index, j, candidate) {
      for (j = start_index; j <= n; j++) {
        candidate = parts[j]
        if (candidate == "" || candidate == "--") {
          continue
        }
        if (candidate ~ /^-/) {
          continue
        }
        return normalize_script_token(candidate)
      }
      return ""
    }
    {
      line = $0
      gsub(/;/, " ; ", line)
      gsub(/&&/, " \\&\\& ", line)
      gsub(/\|\|/, " || ", line)
      n = split(line, parts, /[[:space:]]+/)
      at_command_start = 1
      env_wrapper = 0
      for (i = 1; i <= n; i++) {
        token = parts[i]
        if (token == "") {
          continue
        }
        if (token == ";" || token == "&&" || token == "||") {
          at_command_start = 1
          env_wrapper = 0
          continue
        }
        if (at_command_start && token ~ /^[A-Za-z_][A-Za-z0-9_]*=/) {
          continue
        }
        if (at_command_start && token == "env") {
          env_wrapper = 1
          continue
        }
        if (env_wrapper && token ~ /^[A-Za-z_][A-Za-z0-9_]*=/) {
          continue
        }
        if ((at_command_start || env_wrapper) && token == "bash") {
          script = bash_script_arg(i + 1)
          if (script != "") {
            print script
          }
        }
        at_command_start = 0
        env_wrapper = 0
      }
    }
  '
}

run_target_bash_script_commands_selftest() {
  local tmpdir synthetic_makefile helper_stderr observed expected
  local rc stderr_output diag
  # Shadow the global MAKEFILE so that target_bash_script_commands and all
  # callees (extract_target_block, target_recipe_body, target_recipe_commands)
  # see the synthetic fixture path, and any accidental $MAKEFILE reference in
  # this function cannot silently point at the real repo Makefile.
  local MAKEFILE
  if ! contract_assign_temp_dir tmpdir "target_bash_script_commands selftest temp dir must be creatable" "$SCRIPT_DIR/makefile.test.sh" "helper-selftest" "${TMPDIR:-/tmp}/lit-ledger-makefile-selftest-XXXXXX"; then
    contract_finish
  fi
  synthetic_makefile="$tmpdir/Makefile"
  MAKEFILE="$synthetic_makefile"
  helper_stderr="$tmpdir/helper.stderr"
  if ! cat > "$synthetic_makefile" <<'EOF'
check-runtime-contracts-early: ## synthetic runtime target
	# bash scripts/commented.test.sh
	@echo "bash scripts/echo-only.test.sh"
	@bash scripts/one.test.sh
	@bash ./scripts/two.test.sh && bash $(REPO_ROOT)/scripts/three.test.sh
	+bash ${REPO_ROOT}/scripts/four.test.sh; LIT_LEDGER_MODE=test bash "$REPO_ROOT/scripts/five.test.sh"
	@env FOO=bar bash scripts/six.test.sh
	@bash -e -- scripts/seven.test.sh
EOF
  then
    contract_record_failure \
      "target_bash_script_commands selftest fixture must be writable" \
      "$synthetic_makefile" \
      "helper-selftest" \
      "temp dir retained: $tmpdir"
    contract_finish
  fi

  rc=0
  observed="$(target_bash_script_commands "check-runtime-contracts-early" 2>"$helper_stderr")" || rc=$?
  if (( rc != 0 )); then
    stderr_output="$(cat "$helper_stderr")"
    diag="exit=$rc"
    if [[ -n "$stderr_output" ]]; then
      diag="$diag stderr=captured"
    fi
    contract_record_failure \
      "target_bash_script_commands selftest command must complete" \
      "$synthetic_makefile" \
      "helper-selftest" \
      "$diag; fixture retained: $synthetic_makefile"
    contract_finish
  fi

  expected="$(printf '%s\n' \
    scripts/one.test.sh \
    scripts/two.test.sh \
    scripts/three.test.sh \
    scripts/four.test.sh \
    scripts/five.test.sh \
    scripts/six.test.sh \
    scripts/seven.test.sh)"
  if [[ "$observed" != "$expected" ]]; then
    contract_record_failure \
      "target_bash_script_commands must normalize repo-relative bash script forms" \
      "$synthetic_makefile" \
      "helper-selftest" \
      "got: ${observed//$'\n'/, }; expected: ${expected//$'\n'/, }; fixture retained: $synthetic_makefile"
    contract_finish
  fi

  rm -r -- "$tmpdir"
}

run_target_bash_script_commands_selftest

target_go_test_recipe() {
  local target="$1"
  target_recipe_commands "$target" | awk '
    {
      line = $0
      sub(/^@/, "", line)
      split(line, parts, /[[:space:]]+/)
      if (parts[1] == "go" && parts[2] == "test") {
        print line
      }
    }
  '
}

fixed_string_occurrence_count() {
  local haystack="$1"
  local needle="$2"
  local count=0
  if [[ -z "$needle" ]]; then
    printf '%s' "0"
    return 0
  fi
  while [[ "$haystack" == *"$needle"* ]]; do
    count=$((count + 1))
    haystack="${haystack#*"$needle"}"
  done
  printf '%s' "$count"
}

record_dep_failure() {
  local description="$1"
  local got="$2"
  contract_record_failure "$description" "$MAKEFILE" "deps" "got: ${got:-<none>}"
}

build_deps=""
build_backend_deps=""
lint_backend_deps=""
test_backend_deps=""
test_shuffle_deps=""
check_coverage_deps=""
agent_preflight_deps=""
agent_workflow_deps=""
test_scripts_deps=""

assign_deps build_deps "build"
assign_deps build_backend_deps "build-backend"

if [[ -z "$build_deps" ]]; then
  record_dep_failure "could not read build dependencies from Makefile" "<empty>"
elif [[ "$build_deps" != "build-backend" ]]; then
  record_dep_failure "build target should depend only on build-backend" "$build_deps"
fi

if [[ "$build_backend_deps" != "build-frontend" ]]; then
  record_dep_failure "build-backend target should depend on build-frontend" "$build_backend_deps"
fi

assign_deps lint_backend_deps "lint-backend"
if [[ "$lint_backend_deps" != *"check-backend-lint-deps"* ]]; then
  record_dep_failure "lint-backend target must depend on check-backend-lint-deps" "$lint_backend_deps"
fi

assign_deps test_backend_deps "test-backend"
if [[ "$test_backend_deps" != *"check-backend-test-deps"* ]]; then
  record_dep_failure "test-backend target must depend on check-backend-test-deps" "$test_backend_deps"
fi

expected_test_backend_recipe="go test -timeout=10m -shuffle=on -count=1 -tags fts5 \$\$(bash scripts/list-backend-packages.sh)"
test_backend_recipe="$(target_go_test_recipe "test-backend")"
if [[ "$test_backend_recipe" != "$expected_test_backend_recipe" ]]; then
  record_dep_failure "test-backend must keep the canonical fast backend go test command" "${test_backend_recipe:-<empty>}"
fi

assign_deps test_shuffle_deps "test-shuffle"
if [[ "$test_shuffle_deps" != *"check-backend-test-deps"* ]]; then
  record_dep_failure "test-shuffle target must depend on check-backend-test-deps" "$test_shuffle_deps"
fi
expected_test_shuffle_recipe="go test -timeout=20m -race -shuffle=on -count=1 -tags fts5 \$\$(bash scripts/list-backend-packages.sh)"
test_shuffle_recipe="$(target_go_test_recipe "test-shuffle")"
if [[ "$test_shuffle_recipe" != "$expected_test_shuffle_recipe" ]]; then
  record_dep_failure "test-shuffle must keep the canonical randomized race-detector go test command" "${test_shuffle_recipe:-<empty>}"
fi
if [[ -z "$test_backend_recipe" || -z "$test_shuffle_recipe" ]]; then
  record_dep_failure "test-backend and test-shuffle must both have recipe bodies" "test-backend=${test_backend_recipe:-<empty>} test-shuffle=${test_shuffle_recipe:-<empty>}"
elif [[ "$test_backend_recipe" == "$test_shuffle_recipe" ]]; then
  record_dep_failure "test-backend and test-shuffle must not collapse to identical backend test commands" "$test_backend_recipe"
fi

assign_deps check_coverage_deps "check-coverage"
if [[ "$check_coverage_deps" != *"check-backend-test-deps"* ]]; then
  record_dep_failure "check-coverage target must depend on check-backend-test-deps" "$check_coverage_deps"
fi
expected_check_coverage_recipe="go test -timeout=20m -shuffle=on -count=1 -tags fts5 -coverprofile=/tmp/lit-ledger-coverage.out \$\$(bash scripts/list-backend-packages.sh)"
check_coverage_recipe="$(target_go_test_recipe "check-coverage")"
if [[ "$check_coverage_recipe" != "$expected_check_coverage_recipe" ]]; then
  record_dep_failure "check-coverage must keep the canonical backend coverage go test command and fail closed on test failures" "${check_coverage_recipe:-<empty>}"
fi
if [[ "$check_coverage_recipe" == *"|| true"* ]]; then
  record_dep_failure "check-coverage must not ignore go test failures with || true" "$check_coverage_recipe"
fi
if [[ "$check_coverage_recipe" == *"> /dev/null"* || "$check_coverage_recipe" == *">/dev/null"* ]]; then
  record_dep_failure "check-coverage must not hide go test diagnostics by redirecting stdout to /dev/null" "$check_coverage_recipe"
fi

check_backend_lint_block="$(extract_target_block "check-backend-lint-deps")"
# Stash literal Makefile-shell tokens in variables so the single-quoted
# strings are not on the same line as the `contract_check_pattern_in_block`
# call; this keeps the line-sensitive `# shellcheck disable=SC2016`
# directive applicable to a single preceding assignment rather than the
# larger multi-line command. The patterns here deliberately contain
# literal `$(MAKE)` substrings — we are asserting on the source text of
# the Makefile, not expanding the variable.
# shellcheck disable=SC2016 # literal Makefile $(MAKE) token for source-text match.
_golangci_needle='$(MAKE) check-golangci-lint-deps'
# shellcheck disable=SC2016 # literal Makefile $(MAKE) token for source-text match.
_golangci_pattern='\$\(MAKE\)[[:space:]]+check-golangci-lint-deps'
# shellcheck disable=SC2016 # literal Makefile $(MAKE) token for source-text match.
_staticcheck_needle='$(MAKE) check-staticcheck-deps'
# shellcheck disable=SC2016 # literal Makefile $(MAKE) token for source-text match.
_staticcheck_pattern='\$\(MAKE\)[[:space:]]+check-staticcheck-deps'
# shellcheck disable=SC2016 # literal Makefile $(MAKE) token for source-text match.
_goimports_needle='$(MAKE) check-goimports-deps'
# shellcheck disable=SC2016 # literal Makefile $(MAKE) token for source-text match.
_goimports_pattern='\$\(MAKE\)[[:space:]]+check-goimports-deps'

# contract_check_pattern_in_block (sourced from contract-assertions.sh)
# is the DRY wrapper over assert_pattern_in_block: it records a
# structured `pattern` failure on rc=1 and a `helper-invariant` failure
# on any rc outside {0,1,2}, so a hypothetical regression in which the
# underlying helper is unresolved (rc=127) can no longer silently fall
# through as PASS. Each call site used to hand-roll the 3-branch rc
# discriminator — collapsing those 6-line blocks into single calls keeps
# the 7 sites uniform and removes the implicit fall-through hole the
# F-1 finding flagged.
contract_check_pattern_in_block "$check_backend_lint_block" "$_golangci_pattern" \
    "check-backend-lint-deps must invoke check-golangci-lint-deps" \
    "$MAKEFILE" "$_golangci_needle" || true

contract_check_pattern_in_block "$check_backend_lint_block" "$_staticcheck_pattern" \
  "check-backend-lint-deps must invoke check-staticcheck-deps" \
  "$MAKEFILE" "$_staticcheck_needle" || true

contract_check_pattern_in_block "$check_backend_lint_block" "$_goimports_pattern" \
    "check-backend-lint-deps must invoke check-goimports-deps" \
    "$MAKEFILE" "$_goimports_needle" || true
unset _golangci_needle _golangci_pattern _staticcheck_needle _staticcheck_pattern _goimports_needle _goimports_pattern

assign_deps agent_preflight_deps "check-agent-workflow-preflights"
assign_deps agent_workflow_deps "agent-workflow-checks"

# Discriminate the outer grep's exit status from the trailing `sort` to
# avoid masking a regex error as "no targets found". The previous
# `grep ... | grep ... | sort -u || true` idiom silenced exit 2 on the
# first grep, which would produce a misleading "expected at least one
# ... target" diagnostic rather than the real cause (invalid regex).
gate_dep_targets=""
_gate_grep_error=0
if ! contract_assign_temp_file _gate_grep_stderr "gate_dep_targets grep stderr temp file must be creatable" "$MAKEFILE" "tempfile"; then
  _gate_grep_error=1
  _gate_grep_stderr=""
fi
_gate_grep_rc=0
_gate_grep_out=""
_gate_grep_stderr_text=""
if (( _gate_grep_error == 0 )); then
  _gate_grep_out="$(grep -E -- '^(lint|test)-[a-zA-Z0-9_-]+:.*check-[a-zA-Z0-9_-]+-deps' "$MAKEFILE" 2>"$_gate_grep_stderr")" || _gate_grep_rc=$?
  _gate_grep_stderr_text="$(cat "$_gate_grep_stderr")"
  rm -f "$_gate_grep_stderr"
fi
if (( _gate_grep_error == 0 )); then
  case "$_gate_grep_rc" in
    0)
      gate_dep_targets="$(printf '%s\n' "$_gate_grep_out" | grep -oE -- 'check-[a-zA-Z0-9_-]+-deps' | sort -u)"
      ;;
    1)
      gate_dep_targets=""
      ;;
    *)
      _gate_first_stderr_line="${_gate_grep_stderr_text%%$'\n'*}"
      contract_record_failure "gate_dep_targets grep must use a valid regex" \
          "$MAKEFILE" "grep-error" "^(lint|test)-...:.*check-...-deps (exit=$_gate_grep_rc stderr=${_gate_first_stderr_line})"
      _gate_grep_error=1
      ;;
  esac
fi
if [[ -z "$gate_dep_targets" ]] && (( _gate_grep_error == 0 )); then
  # Only fire the lower-fidelity "no targets" diagnostic when grep
  # returned a legitimate no-match (exit 1). On grep error (exit ≥2)
  # the structured `grep-error` failure above is sufficient and a
  # duplicate "no targets" message would be noisy.
  contract_record_failure "expected at least one test/lint dependency preflight target" \
      "$MAKEFILE" "pattern" '^(lint|test)-.*:.*check-.*-deps'
fi
unset _gate_grep_stderr _gate_grep_rc _gate_grep_out _gate_grep_stderr_text _gate_first_stderr_line _gate_grep_error

while IFS= read -r dep; do
  [[ -z "$dep" ]] && continue
  if [[ " $agent_preflight_deps " != *" $dep "* ]]; then
    record_dep_failure "check-agent-workflow-preflights must include $dep" "$agent_preflight_deps"
  fi
done <<< "$gate_dep_targets"

if [[ " $agent_preflight_deps " == *" check-runtime-contracts-early "* ]]; then
  record_dep_failure "check-agent-workflow-preflights must not include check-runtime-contracts-early" "$agent_preflight_deps"
fi

if [[ " $agent_workflow_deps " != *" check-runtime-contracts-early "* ]]; then
  record_dep_failure "agent-workflow-checks must include check-runtime-contracts-early" "$agent_workflow_deps"
fi

if [[ " $agent_preflight_deps " != *" check-agent-contracts-early "* ]]; then
  record_dep_failure "check-agent-workflow-preflights must include check-agent-contracts-early" "$agent_preflight_deps"
fi

runtime_contracts_scripts="$(target_bash_script_commands "check-runtime-contracts-early")"
# Canonical required list — must match the Makefile target body 1:1, in the
# same order. Adding a `bash scripts/...` line to the Makefile target body
# without listing it here triggers the exhaustiveness check below; removing
# a script from the Makefile without removing it here triggers the
# pattern-presence check. Drift in either direction is now impossible.
required_scripts=(
  scripts/private-dir-permissions.test.sh
  scripts/webhook-auth-order.test.sh
  scripts/byte-size-units.test.sh
  scripts/api-logger-usage.test.sh
  scripts/api-response-write-errors.test.sh
  scripts/error-format-pointer-contract.test.sh
  scripts/sqlite-driver-registration-contract.test.sh
  scripts/pgx-driver-registration-contract.test.sh
  scripts/check-db-portability-policy.sh
)
required_scripts_text="$(printf '%s\n' "${required_scripts[@]}")"
for required_script in "${required_scripts[@]}"; do
  if ! grep -Fxq -- "$required_script" <<<"$runtime_contracts_scripts"; then
    contract_record_failure \
      "check-runtime-contracts-early must run $required_script" \
      "$MAKEFILE" \
      "runtime-contract-script" \
      "bash $required_script"
  fi
done

if [[ "$runtime_contracts_scripts" != "$required_scripts_text" ]]; then
  contract_record_failure \
    "check-runtime-contracts-early must run runtime scripts in the canonical order" \
    "$MAKEFILE" \
    "runtime-contract-script-order" \
    "got: ${runtime_contracts_scripts//$'\n'/, }"
fi

observed_scripts="$runtime_contracts_scripts"
while IFS= read -r observed_script; do
  [[ -z "$observed_script" ]] && continue
  # Membership check against required_scripts.
  listed=false
  for required_script in "${required_scripts[@]}"; do
    if [[ "$observed_script" == "$required_script" ]]; then
      listed=true
      break
    fi
  done
  if [[ "$listed" == false ]]; then
    contract_record_failure \
      "check-runtime-contracts-early invokes $observed_script which is not listed in required_scripts in scripts/makefile.test.sh" \
      "$MAKEFILE" \
      "drift" \
      "add $observed_script to required_scripts in scripts/makefile.test.sh"
  fi
done <<< "$observed_scripts"
unset required_scripts required_script required_scripts_text runtime_contracts_scripts observed_scripts observed_script listed

assign_deps agent_workflow_deps "agent-workflow-checks"
for required_dep in lint-backend-after-preflight test-backend-after-preflight test-live-required-check test-design-system-contracts lint-plan-aws-lowcost test-plan-aws-lowcost; do
  if [[ " $agent_workflow_deps " != *" $required_dep "* ]]; then
    record_dep_failure "agent-workflow-checks must include $required_dep" "$agent_workflow_deps"
  fi
done

ci_workflow_guard_block="$(extract_target_block "test-ci-workflow-guards")"
if [[ "$ci_workflow_guard_block" == *"check-live-required-check.test.mjs"* ]]; then
  contract_record_failure \
    "test-ci-workflow-guards must stay scoped to CI workflow guard checks" \
    "$MAKEFILE" \
    "target-scope" \
    "move check-live-required-check.test.mjs to test-live-required-check"
fi

live_required_check_block="$(extract_target_block "test-live-required-check")"
if [[ "$live_required_check_block" != *"node --test scripts/check-live-required-check.test.mjs"* ]]; then
  contract_record_failure \
    "test-live-required-check must own the live required-check unit tests" \
    "$MAKEFILE" \
    "target-scope" \
    "missing node --test scripts/check-live-required-check.test.mjs"
fi

design_system_contract_test_block="$(extract_target_block "test-design-system-contracts")"
if [[ "$design_system_contract_test_block" != *"node --test scripts/check-design-system-contracts.test.mjs"* ]]; then
  contract_record_failure \
    "test-design-system-contracts must own design-system contract checker unit tests" \
    "$MAKEFILE" \
    "target-scope" \
    "missing node --test scripts/check-design-system-contracts.test.mjs"
fi

design_system_contract_lint_block="$(extract_target_block "lint-design-system-contracts")"
if [[ "$design_system_contract_lint_block" != *"node scripts/check-design-system-contracts.mjs"* ]]; then
  contract_record_failure \
    "lint-design-system-contracts must own the real design-system contract script" \
    "$MAKEFILE" \
    "target-scope" \
    "missing node scripts/check-design-system-contracts.mjs"
fi

plan_aws_lowcost_contract_test_block="$(extract_target_block "test-plan-aws-lowcost")"
if [[ "$plan_aws_lowcost_contract_test_block" != *"node --test scripts/check-plan-aws-lowcost.test.mjs"* ]]; then
  contract_record_failure \
    "test-plan-aws-lowcost must own PLAN low-cost AWS contract checker unit tests" \
    "$MAKEFILE" \
    "target-scope" \
    "missing node --test scripts/check-plan-aws-lowcost.test.mjs"
fi

plan_aws_lowcost_contract_lint_block="$(extract_target_block "lint-plan-aws-lowcost")"
if [[ "$plan_aws_lowcost_contract_lint_block" != *"node scripts/check-plan-aws-lowcost.mjs"* ]]; then
  contract_record_failure \
    "lint-plan-aws-lowcost must own the real PLAN low-cost AWS contract script" \
    "$MAKEFILE" \
    "target-scope" \
    "missing node scripts/check-plan-aws-lowcost.mjs"
fi

# The sorted concatenation differs for either a missing or a repeated package.
all_packages="$(bash "$SCRIPT_DIR/list-backend-packages.sh")"
first_shard="$(bash "$SCRIPT_DIR/list-backend-packages.sh" 1/2)"
second_shard="$(bash "$SCRIPT_DIR/list-backend-packages.sh" 2/2)"
combined_packages="$(printf '%s\n' "$first_shard" "$second_shard" | LC_ALL=C sort)"
if [[ -z "$first_shard" || -z "$second_shard" || "$combined_packages" != "$all_packages" ]]; then
  contract_record_failure "Windows Go shards must partition the full package inventory" "$MAKEFILE" "shard-coverage" "$combined_packages"
fi
if [[ "$first_shard" != ./internal/services ]]; then
  contract_record_failure "The first Windows Go shard must run services on its own runner" \
    "$SCRIPT_DIR/list-backend-packages.sh" "shard-balance" "$first_shard"
fi

groups=""
for entry in test-scripts dev-reliability; do
  assign_deps groups "$entry"
  for group in launcher backend shell; do
    if [[ " $groups " != *" $entry-$group "* ]]; then
      record_dep_failure "$entry must run the $group group" "$groups"
    fi
  done
done

assign_deps test_scripts_deps "test-scripts-launcher"
test_scripts_block="$(extract_target_block "test-scripts-launcher")"
if [[ -z "$test_scripts_block" ]]; then
  contract_record_failure "could not locate test-scripts-launcher target in Makefile" \
      "$MAKEFILE" "pattern" '^test-scripts-launcher:[[:space:]]'
fi

for test_scripts_dep in $test_scripts_deps; do
  dep_commands="$(target_recipe_commands "$test_scripts_dep")"
  while IFS= read -r dep_command; do
    [[ -z "$dep_command" ]] && continue
    duplicate_count="$(fixed_string_occurrence_count "$test_scripts_block" "$dep_command")"
    if (( duplicate_count > 0 )); then
      contract_record_failure \
        "test-scripts must not duplicate recipe commands already owned by prerequisite $test_scripts_dep" \
        "$MAKEFILE" \
        "duplicate-inline-command" \
        "$dep_command"
    fi
  done <<< "$dep_commands"
done
unset test_scripts_dep dep_commands dep_command duplicate_count

check_split_script_contract_under_test_scripts() {
  local label="$1"
  local unit_target="$2"
  local unit_command="$3"
  local contract_command="$4"
  local unit_count contract_count

  if [[ " $test_scripts_deps " != *" $unit_target "* ]]; then
    record_dep_failure "test-scripts must include $unit_target for $label unit coverage" "$test_scripts_deps"
  fi

  unit_count="$(fixed_string_occurrence_count "$test_scripts_block" "$unit_command")"
  if (( unit_count != 0 )); then
    contract_record_failure \
      "test-scripts must run $label unit tests through the $unit_target prerequisite, not inline" \
      "$MAKEFILE" \
      "duplicate-inline-command" \
      "$unit_command"
  fi

  contract_count="$(fixed_string_occurrence_count "$test_scripts_block" "$contract_command")"
  if (( contract_count != 1 )); then
    contract_record_failure \
      "test-scripts must run the real $label contract script exactly once" \
      "$MAKEFILE" \
      "missing-inline-contract" \
      "$contract_command (count=$contract_count)"
  fi
}

check_split_script_contract_under_test_scripts \
  "design-system" \
  "test-design-system-contracts" \
  "node --test scripts/check-design-system-contracts.test.mjs" \
  "node scripts/check-design-system-contracts.mjs"

check_split_script_contract_under_test_scripts \
  "PLAN low-cost AWS" \
  "test-plan-aws-lowcost" \
  "node --test scripts/check-plan-aws-lowcost.test.mjs" \
  "node scripts/check-plan-aws-lowcost.mjs"
unset test_scripts_deps test_scripts_block

assert_pattern_in_file '^check-backend-test-deps:.*## Verify dependencies required by backend tests' \
    "check-backend-test-deps target must exist with backend test dependency guidance" "$MAKEFILE"

assert_pattern_in_file '^test-backend-after-preflight:[[:space:]]*SKIP_BACKEND_TEST_DEPS=1' \
    "test-backend-after-preflight must pin SKIP_BACKEND_TEST_DEPS=1" "$MAKEFILE"

assert_pattern_in_file '^lint-backend-after-preflight:[[:space:]]*SKIP_BACKEND_LINT_DEPS=1' \
    "lint-backend-after-preflight must pin SKIP_BACKEND_LINT_DEPS=1" "$MAKEFILE"

assert_pattern_in_file 'SKIP_BACKEND_TEST_DEPS' \
    "check-backend-test-deps must support SKIP_BACKEND_TEST_DEPS short-circuiting" "$MAKEFILE"

contract_check_pattern_in_block "$check_backend_lint_block" 'SKIP_BACKEND_LINT_DEPS' \
    "check-backend-lint-deps must support SKIP_BACKEND_LINT_DEPS short-circuiting" \
    "$MAKEFILE" "SKIP_BACKEND_LINT_DEPS" || true

assert_pattern_in_file 'go env GOCACHE' \
    "backend test dependency preflight must validate Go build cache accessibility" "$MAKEFILE"

dev_reliability_deps_block="$(extract_target_block "check-dev-reliability-deps")"
contract_check_pattern_in_block "$dev_reliability_deps_block" 'bash[[:space:]]+scripts/check-dev-reliability-deps\.sh' \
    "check-dev-reliability-deps must delegate to the cross-platform shell preflight script" \
    "$MAKEFILE" "bash scripts/check-dev-reliability-deps.sh" || true

dev_reliability_script_contracts=(
    'await import\("yaml"\)|dev reliability dependency preflight must validate Node workspace dependencies needed by script contracts'
    'Node workspace dependencies are missing for dev-reliability|dev reliability dependency preflight must give actionable npm install guidance'
)
for contract in "${dev_reliability_script_contracts[@]}"; do
    pattern="${contract%%|*}"
    description="${contract#*|}"
    assert_pattern_in_file "$pattern" "$description" "$DEV_RELIABILITY_DEPS_SCRIPT"
done
unset contract pattern description dev_reliability_script_contracts

assert_pattern_in_file '^[[:space:]]*GOLANGCI_LINT_CACHE=.*golangci-lint run --timeout=5m' \
    "lint-backend target must run golangci-lint with explicit cache path" "$MAKEFILE"

assert_pattern_in_file 'staticcheck -tags fts5' \
  "lint-backend target must run standalone staticcheck for CI parity" "$MAKEFILE"

assert_pattern_in_file 'staticcheck -tags fts5.*\|\| exit' \
  "lint-backend target must fail fast when standalone staticcheck reports findings" "$MAKEFILE"

migrate_block="$(awk '
  BEGIN { in_target=0 }
  /^migrate:[[:space:]]/ { in_target=1 }
  /^[^[:space:]#].*:/ && $0 !~ /^migrate:[[:space:]]/ { if (in_target) exit; in_target=0 }
  in_target { print }
' "$MAKEFILE")"

dev_block="$(extract_target_block "dev")"
if [[ -z "$dev_block" ]]; then
  contract_record_failure "could not locate dev target in Makefile" \
      "$MAKEFILE" "pattern" '^dev:[[:space:]]'
else
  contract_check_pattern_in_block "$dev_block" 'bash[[:space:]]+scripts/dev\.sh[[:space:]]+--backend-only' \
      "dev target must use scripts/dev.sh --backend-only unified launcher" \
      "$MAKEFILE" 'bash scripts/dev.sh --backend-only' || true
fi

for frontend_target in dev-frontend test-frontend lint-frontend; do
  frontend_block="$(extract_target_block "$frontend_target")"
  if [[ -z "$frontend_block" ]]; then
    contract_record_failure "could not locate $frontend_target target in Makefile" \
        "$MAKEFILE" "pattern" "^$frontend_target:[[:space:]]"
    continue
  fi
  if [[ "$frontend_block" == *"cd web && npm run"* ]]; then
    contract_record_failure "$frontend_target must run npm from the repo root, not cd web" \
        "$MAKEFILE" "workspace-command" "$frontend_block"
  fi
  case "$frontend_target" in
    dev-frontend)
      contract_check_pattern_in_block "$frontend_block" 'npm[[:space:]]+run[[:space:]]+dev[[:space:]]+--workspace[[:space:]]+web' \
          "dev-frontend target must use npm run dev --workspace web from repo root" \
          "$MAKEFILE" 'npm run dev --workspace web' || true
      ;;
    test-frontend)
      contract_check_pattern_in_block "$frontend_block" 'npm[[:space:]]+run[[:space:]]+test[[:space:]]+--workspace[[:space:]]+web' \
          "test-frontend target must use npm run test --workspace web from repo root" \
          "$MAKEFILE" 'npm run test --workspace web' || true
      ;;
    lint-frontend)
      contract_check_pattern_in_block "$frontend_block" 'npm[[:space:]]+run[[:space:]]+lint[[:space:]]+--workspace[[:space:]]+web' \
          "lint-frontend target must use npm run lint --workspace web from repo root" \
          "$MAKEFILE" 'npm run lint --workspace web' || true
      ;;
  esac
done
unset frontend_target frontend_block

if [[ -z "$migrate_block" ]]; then
  contract_record_failure "could not locate migrate target in Makefile" \
      "$MAKEFILE" "pattern" '^migrate:[[:space:]]'
else
  contract_check_pattern_in_block "$migrate_block" 'go run[[:space:]]+-tags[[:space:]]+fts5[[:space:]]+\./cmd/server' \
      "migrate guidance must mention go run -tags fts5 ./cmd/server" \
      "$MAKEFILE" 'go run -tags fts5 ./cmd/server' || true
fi

contract_finish
