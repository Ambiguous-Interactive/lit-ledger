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

extract_deps() {
  local target="$1"
  local line deps grep_stderr grep_out rc=0
  grep_stderr="$(mktemp)"
  # Explicitly discriminate grep exit codes: 0 (match), 1 (no match — an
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
        "extract_deps grep error for target ${target}" \
        "$MAKEFILE" \
        "grep-error" \
        "^${target}: (exit=$rc stderr=${stderr_first_line})"
      printf '\n'
      return 0
      ;;
  esac
  line="$(printf '%s\n' "$grep_out" | head -n1)"
  deps="${line#*:}"
  deps="${deps%%##*}"
  printf '%s\n' "$deps" | xargs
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

target_go_test_recipe() {
  local target="$1"
  target_recipe_body "$target" | awk '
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

record_dep_failure() {
  local description="$1"
  local got="$2"
  contract_record_failure "$description" "$MAKEFILE" "deps" "got: ${got:-<none>}"
}

build_deps="$(extract_deps "build")"
build_backend_deps="$(extract_deps "build-backend")"

if [[ -z "$build_deps" ]]; then
  record_dep_failure "could not read build dependencies from Makefile" "<empty>"
elif [[ "$build_deps" != "build-backend" ]]; then
  record_dep_failure "build target should depend only on build-backend" "$build_deps"
fi

if [[ "$build_backend_deps" != "build-frontend" ]]; then
  record_dep_failure "build-backend target should depend on build-frontend" "$build_backend_deps"
fi

lint_backend_deps="$(extract_deps "lint-backend")"
if [[ "$lint_backend_deps" != *"check-backend-lint-deps"* ]]; then
  record_dep_failure "lint-backend target must depend on check-backend-lint-deps" "$lint_backend_deps"
fi

test_backend_deps="$(extract_deps "test-backend")"
if [[ "$test_backend_deps" != *"check-backend-test-deps"* ]]; then
  record_dep_failure "test-backend target must depend on check-backend-test-deps" "$test_backend_deps"
fi

expected_test_backend_recipe="go test -timeout=10m -shuffle=on -count=1 -tags fts5 \$\$(bash scripts/list-backend-packages.sh)"
test_backend_recipe="$(target_go_test_recipe "test-backend")"
if [[ "$test_backend_recipe" != "$expected_test_backend_recipe" ]]; then
  record_dep_failure "test-backend must keep the canonical fast backend go test command" "${test_backend_recipe:-<empty>}"
fi

test_shuffle_deps="$(extract_deps "test-shuffle")"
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

agent_preflight_deps="$(extract_deps "check-agent-workflow-preflights")"
agent_workflow_deps="$(extract_deps "agent-workflow-checks")"

# Discriminate the outer grep's exit status from the trailing `sort` to
# avoid masking a regex error as "no targets found". The previous
# `grep ... | grep ... | sort -u || true` idiom silenced exit 2 on the
# first grep, which would produce a misleading "expected at least one
# ... target" diagnostic rather than the real cause (invalid regex).
gate_dep_targets=""
_gate_grep_error=0
_gate_grep_stderr="$(mktemp)"
_gate_grep_rc=0
_gate_grep_out="$(grep -E -- '^(lint|test)-[a-zA-Z0-9_-]+:.*check-[a-zA-Z0-9_-]+-deps' "$MAKEFILE" 2>"$_gate_grep_stderr")" || _gate_grep_rc=$?
_gate_grep_stderr_text="$(cat "$_gate_grep_stderr")"
rm -f "$_gate_grep_stderr"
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

runtime_contracts_block="$(extract_target_block "check-runtime-contracts-early")"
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
for required_script in "${required_scripts[@]}"; do
  # Escape `.` for ERE so a script with `.` in its name matches literally
  # rather than as a wildcard. Accept the optional Makefile recipe prefixes
  # `@` (silence echo) and `-` (ignore errors) so a future contributor who
  # writes `@bash scripts/foo.sh` does not silently bypass the presence
  # check below. Either prefix may appear singly or together (`@-bash`).
  required_script_pattern="${required_script//./\\.}"
  contract_check_pattern_in_block "$runtime_contracts_block" "[@-]*bash[[:space:]]+$required_script_pattern" \
      "check-runtime-contracts-early must run $required_script" \
      "$MAKEFILE" "bash $required_script" || true
done

# Exhaustiveness: any `scripts/...` reference observed in the extracted
# target block on a `bash` recipe line that is NOT in required_scripts
# indicates the Makefile target body added a script without updating this
# contract.
#
# Canonical shape requirement: each recipe line of
# `check-runtime-contracts-early` MUST invoke a script via
# `[@-]*bash <prefix>/scripts/<name>` (where `<prefix>/` is optional and
# may include make variables like `$(REPO_ROOT)/`; the Makefile recipe
# prefixes `@` (silence echo) and `-` (ignore errors) are both accepted,
# singly or together as `@-bash`). Routing a script through `$(MAKE)`,
# `sh`, `source`, or `bash -c '...'` is NOT supported and will silently
# bypass this gate — keep invocations in the literal `bash ...` form so
# the awk scan below observes them. Trailing `# ...` comments on a recipe
# line would also emit phantom tokens from any `scripts/<name>` substring
# they mention; today's target has no trailing comments but the
# `sub(/[[:space:]]+#.*/, "", $0)` strip below pre-empts that hazard.
#
# Implementation notes: we scan lines that contain a `bash` token (with
# any leading Makefile recipe prefix mix), then walk every `scripts/<name>`
# token on the line and capture the trailing `scripts/<name>` portion.
# This makes the check tolerant of `$(REPO_ROOT)/scripts/foo.sh` and
# similar path prefixes while still pinning the `scripts/<name>` shape.
# POSIX awk only (no gawk-only `match(..., arr)` third-arg capture), so we
# loop with RSTART/RLENGTH + substr.
observed_scripts="$(printf '%s\n' "$runtime_contracts_block" | awk '
  # Skip blank and comment-only lines so a stray `# comment` cannot
  # produce a phantom token.
  /^[[:space:]]*(#|$)/ { next }
  # Strip any trailing recipe comment before scanning so a `# see
  # scripts/bar.sh for context` tail does not emit a phantom token. POSIX
  # awk `sub` operates on $0 in place. The `[[:space:]]+#` anchor avoids
  # matching `#` inside a quoted argument or URL fragment.
  { sub(/[[:space:]]+#.*/, "", $0) }
  # Only consider recipe lines that actually invoke `bash` (with a
  # following space, so we do not pick up `bashfoo`). The optional
  # `[@-]*` prefix matches Makefile recipe prefixes `@` (silence) and
  # `-` (ignore-errors) in any order.
  /[[:space:]][@-]*bash[[:space:]]/ || /^[@-]*bash[[:space:]]/ {
    rest = $0
    while (match(rest, /scripts\/[^[:space:];&|]+/) > 0) {
      tok = substr(rest, RSTART, RLENGTH)
      print tok
      rest = substr(rest, RSTART + RLENGTH)
    }
  }
')"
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
unset required_scripts required_script required_script_pattern observed_scripts observed_script listed

agent_workflow_deps="$(extract_deps "agent-workflow-checks")"
for required_dep in lint-backend-after-preflight test-backend-after-preflight test-live-required-check test-design-system-contracts; do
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
