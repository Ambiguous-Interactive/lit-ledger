#!/usr/bin/env bash
# scripts/apply-rulesets.test.sh
# Behavioral tests for apply-rulesets.sh. PATH-stubs a fake `gh` binary so
# the tests never touch the network: a state file decides what each `gh`
# subcommand returns, letting us drive auto-detect / override / fail-closed
# and the contexts-vs-checks stale-check audit deterministically. Mirrors
# the *.test.sh pattern used by scripts/check-dep-images.test.sh (PATH-stub,
# PASS/FAIL counters, `report` helper, mktemp -d stub dirs, restore PATH,
# exit 1 on any failure). Only `gh` is stubbed; the real `jq` is used.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
TARGET="$SCRIPT_DIR/apply-rulesets.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# stub_gh writes a fake `gh` into "$stub_dir" plus state files that drive it.
# The fake dispatches on its arguments:
#   gh repo view --json nameWithOwner -q .nameWithOwner
#       -> echo $stub_dir/repo_view (one line); exit code from
#          $stub_dir/repo_view_rc (default 0). Empty file + rc 0 simulates
#          empty detection output.
#   gh api repos/<repo>/rulesets            (list, no --jq)
#       -> echo $stub_dir/rulesets_repo_list for includes_parents=false, else
#          $stub_dir/rulesets_list (JSON array).
#   gh api -X PUT|POST repos/<repo>/rulesets[/id] --input <f> --jq <filter>
#       -> records the mutation verb+path to $stub_dir/calls, then emits
#          `{"id": 999}` filtered through the requested --jq.
#   gh api repos/<repo>/branches/main/protection/required_status_checks --jq <f>
#       -> if $stub_dir/protection_rc (default 0) is nonzero, exits with it
#          WITHOUT emitting anything (mimics gh's 4xx on a missing protection
#          endpoint); otherwise emits $stub_dir/protection (JSON) filtered
#          through --jq.
#   gh api repos/<repo>/rulesets/<id> --jq <f>
#       -> emits $stub_dir/ruleset_single_<id> if present, else
#          $stub_dir/ruleset_single (fallback), filtered through --jq.
# Any `--jq <filter>` present on a `gh api` call is honored by piping the
# scripted JSON through the REAL jq with that filter (the script relies on
# gh's --jq for several reads). All mutation calls are appended to
# $stub_dir/calls so a test can assert no PUT/POST happened.
stub_gh() {
  local stub_dir="$1"
  : >"$stub_dir/calls"
  cat >"$stub_dir/gh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
self_dir="$(dirname "$(command -v gh)")"

# Extract a --jq <filter> if present and the trailing positional path.
jq_filter=""
prev=""
sub=""
api_path=""
verb="GET"
saw_api=0
saw_repo_view=0
for arg in "$@"; do
  case "$prev" in
    --jq) jq_filter="$arg" ;;
    -X) verb="$arg" ;;
  esac
  case "$arg" in
    api) saw_api=1 ;;
    repo) sub="repo" ;;
    view) [ "$sub" = "repo" ] && saw_repo_view=1 ;;
  esac
  # First positional that looks like a REST path (contains a slash and is
  # not a flag value) is the api path.
  if [ "$saw_api" = "1" ] && [ "$arg" != "api" ] && [ "${arg#-}" = "$arg" ] \
     && [ "$prev" != "--jq" ] && [ "$prev" != "-X" ] && [ "$prev" != "--input" ] \
     && [ -z "$api_path" ]; then
    api_path="$arg"
  fi
  prev="$arg"
done

emit() {
  # $1 = JSON string. Honor --jq by piping through the real jq (-r) when set.
  if [ -n "$jq_filter" ]; then
    printf '%s' "$1" | jq -r "$jq_filter"
  else
    printf '%s' "$1"
  fi
}

if [ "$saw_repo_view" = "1" ]; then
  rc=0
  [ -f "$self_dir/repo_view_rc" ] && rc="$(cat "$self_dir/repo_view_rc")"
  if [ "$rc" != "0" ]; then
    exit "$rc"
  fi
  if [ -f "$self_dir/repo_view" ]; then
    cat "$self_dir/repo_view"
  fi
  exit 0
fi

case "$api_path" in
  */branches/main/protection/required_status_checks)
    prc=0
    [ -f "$self_dir/protection_rc" ] && prc="$(cat "$self_dir/protection_rc")"
    if [ "$prc" != "0" ]; then
      # Mimic gh's behavior on a 4xx (e.g. no classic protection configured):
      # nonzero exit, nothing written to stdout.
      if [ "$prc" = "1" ]; then
        echo "gh: Not Found (HTTP 404)" >&2
      fi
      exit "$prc"
    fi
    emit "$(cat "$self_dir/protection" 2>/dev/null || echo '{}')"
    ;;
  */rulesets|*/rulesets\?*)
    if [ "$verb" = "PUT" ] || [ "$verb" = "POST" ]; then
      printf '%s %s\n' "$verb" "$api_path" >>"$self_dir/calls"
      emit '{"id": 999}'
    else
      if [[ "$api_path" == *"includes_parents=false"* ]] && [ -f "$self_dir/rulesets_repo_list" ]; then
        emit "$(cat "$self_dir/rulesets_repo_list")"
      else
        emit "$(cat "$self_dir/rulesets_list" 2>/dev/null || echo '[]')"
      fi
    fi
    ;;
  */rulesets/*)
    if [ "$verb" = "PUT" ] || [ "$verb" = "POST" ]; then
      printf '%s %s\n' "$verb" "$api_path" >>"$self_dir/calls"
      emit '{"id": 999}'
    else
      # Per-id response (ruleset_single_<id>) if present, else fallback.
      ruleset_id="${api_path##*/}"
      if [ -f "$self_dir/ruleset_single_$ruleset_id" ]; then
        emit "$(cat "$self_dir/ruleset_single_$ruleset_id")"
      else
        emit "$(cat "$self_dir/ruleset_single" 2>/dev/null || echo '{}')"
      fi
    fi
    ;;
  *)
    echo "stub gh: unhandled api path: $api_path" >&2
    exit 64
    ;;
esac
EOF
  chmod +x "$stub_dir/gh"
}

# Convenience defaults so each test only sets what it cares about.
seed_defaults() {
  local stub_dir="$1"
  printf '0' >"$stub_dir/repo_view_rc"
  printf 'Ambiguous-Interactive/lit-ledger\n' >"$stub_dir/repo_view"
  printf '[]' >"$stub_dir/rulesets_list"
  printf '[]' >"$stub_dir/rulesets_repo_list"
  printf '0' >"$stub_dir/protection_rc"
  printf '{"contexts": [], "checks": []}' \
    >"$stub_dir/protection"
  printf '{}' >"$stub_dir/ruleset_single"
}

run_script() {
  # run_script <stub_dir> <out_file> [REPO_value] [ruleset_json_path]
  # Returns rc via global LAST_RC; stdout+stderr captured to out_file.
  local stub_dir="$1" out_file="$2" repo_val="${3:-__UNSET__}"
  local ruleset_json_path="${4:-}"
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"
  set +e
  if [ "$repo_val" = "__UNSET__" ]; then
    if [ -n "$ruleset_json_path" ]; then
      ( unset REPO; APPLY_RULESETS_RULESET_JSON="$ruleset_json_path" bash "$TARGET" ) >"$out_file" 2>&1
    else
      ( unset REPO; bash "$TARGET" ) >"$out_file" 2>&1
    fi
  else
    if [ -n "$ruleset_json_path" ]; then
      REPO="$repo_val" APPLY_RULESETS_RULESET_JSON="$ruleset_json_path" bash "$TARGET" >"$out_file" 2>&1
    else
      REPO="$repo_val" bash "$TARGET" >"$out_file" 2>&1
    fi
  fi
  LAST_RC=$?
  set -e
  export PATH="$saved_path"
}

run_script_with_ruleset() {
  # run_script_with_ruleset <stub_dir> <out_file> <ruleset_json> [REPO_value]
  # Uses the script's test-only ruleset path override so tests never rewrite
  # the committed .github/rulesets/main.json, which keeps concurrent preflights
  # and review agents from racing on a shared source-of-truth file.
  local stub_dir="$1" out_file="$2" ruleset_json="$3" repo_val="${4:-__UNSET__}"
  local ruleset_file rc
  ruleset_file="$(mktemp)"
  printf '%s\n' "$ruleset_json" >"$ruleset_file"
  run_script "$stub_dir" "$out_file" "$repo_val" "$ruleset_file"
  rc="$LAST_RC"
  rm -f "$ruleset_file"
  LAST_RC="$rc"
}

test_auto_detect_happy_path() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -eq 0 ] \
    && grep -Fq "target repo:    Ambiguous-Interactive/lit-ledger" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(auto-detect happy): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "auto_detect_happy_path" "$result"
}

test_explicit_repo_beats_auto_detect() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  # Detection would return a DIFFERENT repo; the override must win and
  # detection must not even be consulted.
  printf 'detected/other\n' >"$stub_dir/repo_view"

  run_script "$stub_dir" "$out_file" "someone/else"

  local result="fail"
  if [ "$LAST_RC" -eq 0 ] \
    && grep -Fq "target repo:    someone/else" "$out_file" \
    && ! grep -Fq "detected/other" "$out_file" \
    && grep -Fxq "POST repos/someone/else/rulesets" "$stub_dir/calls"; then
    result="pass"
  else
    echo "DEBUG(explicit override): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "explicit_repo_beats_auto_detect" "$result"
}

test_detection_failure_is_fail_closed() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  # Detection exits nonzero -> fail closed, no mutation.
  printf '3' >"$stub_dir/repo_view_rc"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "REPO=owner/name" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(detection fail-closed): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "detection_failure_is_fail_closed" "$result"
}

test_detection_empty_is_fail_closed() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  # Detection succeeds (rc 0) but emits nothing -> still fail closed.
  printf '0' >"$stub_dir/repo_view_rc"
  : >"$stub_dir/repo_view"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "REPO=owner/name" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(detection empty fail-closed): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "detection_empty_is_fail_closed" "$result"
}

test_invalid_repo_shape_space_rejected() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"

  run_script "$stub_dir" "$out_file" "not a repo"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "REPO=owner/name" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(invalid shape space): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "invalid_repo_shape_space_rejected" "$result"
}

test_invalid_repo_shape_extra_slash_rejected() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"

  run_script "$stub_dir" "$out_file" "owner/name/extra"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "REPO=owner/name" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(invalid shape extra slash): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "invalid_repo_shape_extra_slash_rejected" "$result"
}

test_audit_detects_stale_app_scoped_check() {
  # Regression for fix A2: a stale check present ONLY under .checks[].context
  # (app-scoped) must be flagged. A contexts-only audit would miss it.
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '{"contexts": [], "checks": [{"context": "LLM Instructions Lint", "app_id": 15368}]}' \
    >"$stub_dir/protection"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "WARNING" "$out_file" \
    && grep -Fq "LLM Instructions Lint" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(stale app-scoped): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_detects_stale_app_scoped_check" "$result"
}

test_audit_detects_stale_legacy_context() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '{"contexts": ["Old Check"], "checks": []}' >"$stub_dir/protection"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "WARNING" "$out_file" \
    && grep -Fq "Old Check" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(stale legacy context): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_detects_stale_legacy_context" "$result"
}

test_audit_ok_when_only_ci_success() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  # No classic or other-ruleset required checks; the managed ruleset is the
  # only source of CI Success after the apply.
  printf '{"contexts": [], "checks": []}' >"$stub_dir/protection"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -eq 0 ] \
    && grep -Fq "audit OK" "$out_file" \
    && ! grep -Fq "WARNING" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(audit ok): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_ok_when_only_ci_success" "$result"
}

test_audit_detects_duplicate_ci_success_in_classic_protection() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '{"contexts": ["CI Success"], "checks": []}' >"$stub_dir/protection"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "WARNING" "$out_file" \
    && grep -Fq "classic branch protection: CI Success (duplicate" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(duplicate classic CI Success): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_detects_duplicate_ci_success_in_classic_protection" "$result"
}

test_audit_ignores_contextless_check() {
  # Regression for FIX 1: a .checks[] entry with no .context must NOT produce a
  # phantom stale check named "null". The jq `map(.context // empty)` drops it.
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '{"contexts": [], "checks": [{"app_id": 99}]}' >"$stub_dir/protection"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -eq 0 ] \
    && grep -Fq "audit OK" "$out_file" \
    && ! grep -Fq "WARNING" "$out_file" \
    && ! grep -Fq "null" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(audit ignores context-less check): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_ignores_contextless_check" "$result"
}

test_invalid_repo_shape_dotdot_owner_rejected() {
  # Regression for FIX 2: a path-traversal-shaped owner segment ("..") must be
  # rejected fail-closed with no mutation.
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"

  run_script "$stub_dir" "$out_file" "../foo"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "REPO=owner/name" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(invalid shape ../foo): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "invalid_repo_shape_dotdot_owner_rejected" "$result"
}

test_invalid_repo_shape_dotdot_name_rejected() {
  # Regression for FIX 2: a path-traversal-shaped name segment ("..") must be
  # rejected fail-closed with no mutation.
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"

  run_script "$stub_dir" "$out_file" "foo/.."

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "REPO=owner/name" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(invalid shape foo/..): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "invalid_repo_shape_dotdot_name_rejected" "$result"
}

test_invalid_repo_shape_dot_segments_rejected() {
  # Regression for FIX 2: both segments being "." ("./.") must be rejected
  # fail-closed with no mutation.
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"

  run_script "$stub_dir" "$out_file" "./."

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "REPO=owner/name" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(invalid shape ./.): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "invalid_repo_shape_dot_segments_rejected" "$result"
}

test_required_context_zero_is_fail_closed() {
  local stub_dir out_file ruleset
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  ruleset='{"name":"main-required-checks","rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[]}}]}'

  run_script_with_ruleset "$stub_dir" "$out_file" "$ruleset"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "exactly one non-blank required status check context" "$out_file" \
    && grep -Fq "found 0 required context(s)" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(required context zero): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "required_context_zero_is_fail_closed" "$result"
}

test_required_context_multiple_is_fail_closed() {
  local stub_dir out_file ruleset
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  ruleset='{"name":"main-required-checks","rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"CI Success"},{"context":"Extra Check"}]}}]}'

  run_script_with_ruleset "$stub_dir" "$out_file" "$ruleset"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "found 2 required context(s): CI Success, Extra Check" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(required context multiple): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "required_context_multiple_is_fail_closed" "$result"
}

test_required_context_empty_is_fail_closed() {
  local stub_dir out_file ruleset
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  ruleset='{"name":"main-required-checks","rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"CI Success"},{"context":""}]}}]}'

  run_script_with_ruleset "$stub_dir" "$out_file" "$ruleset"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "found 2 required context(s): CI Success, <empty>" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(required context empty): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "required_context_empty_is_fail_closed" "$result"
}

test_required_context_whitespace_only_is_fail_closed() {
  local stub_dir out_file ruleset
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  ruleset='{"name":"main-required-checks","rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"   "} ]}}]}'

  run_script_with_ruleset "$stub_dir" "$out_file" "$ruleset"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "exactly one non-blank required status check context" "$out_file" \
    && grep -Fq "found 1 required context(s): <blank>" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(required context whitespace-only): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "required_context_whitespace_only_is_fail_closed" "$result"
}

test_required_context_wrong_name_is_fail_closed() {
  local stub_dir out_file ruleset
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  ruleset='{"name":"main-required-checks","rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"Wrong Check"}]}}]}'

  run_script_with_ruleset "$stub_dir" "$out_file" "$ruleset"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "must match the ci-success job name before GitHub mutation" "$out_file" \
    && grep -Fq "ruleset='Wrong Check' ci-success='CI Success'" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(required context wrong name): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "required_context_wrong_name_is_fail_closed" "$result"
}

test_required_context_missing_field_is_fail_closed() {
  local stub_dir out_file ruleset
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  ruleset='{"name":"main-required-checks","rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{}]}}]}'

  run_script_with_ruleset "$stub_dir" "$out_file" "$ruleset"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "could not parse required status check contexts" "$out_file" \
    && grep -Fq "string .context" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(required context missing): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "required_context_missing_field_is_fail_closed" "$result"
}

test_required_context_malformed_json_is_fail_closed() {
  local stub_dir out_file ruleset
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  ruleset='{"name":"main-required-checks","rules":['

  run_script_with_ruleset "$stub_dir" "$out_file" "$ruleset"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "could not parse top-level .name" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(required context malformed): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "required_context_malformed_json_is_fail_closed" "$result"
}

test_audit_detects_stale_check_in_other_ruleset() {
  # Regression for FIX 4: the "path b" audit — a stale required check carried by
  # ANOTHER ruleset (not the one we manage) — must be flagged. The managed
  # ruleset (matched by name) is excluded from the per-id fetch loop, so only
  # the OTHER ruleset (id 7) is inspected.
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  # id 1 is the managed ruleset (name matches main.json .name), id 7 is "other".
  printf '[{"name":"main-required-checks","id":1},{"name":"legacy-extra","id":7}]' \
    >"$stub_dir/rulesets_list"
  printf '[{"name":"main-required-checks","id":1}]' >"$stub_dir/rulesets_repo_list"
  # Per-id response for the OTHER ruleset: a stale required status check.
  printf '%s' '{"name":"legacy-extra","target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}},"rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"Stale Other Check"}]}}]}' \
    >"$stub_dir/ruleset_single_7"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "WARNING" "$out_file" \
    && grep -Fq "Stale Other Check" "$out_file" \
    && grep -Fq "ruleset 7" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(stale in other ruleset): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_detects_stale_check_in_other_ruleset" "$result"
}

test_audit_detects_duplicate_ci_success_in_other_ruleset() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '[{"name":"main-required-checks","id":1},{"name":"duplicate","id":7}]' \
    >"$stub_dir/rulesets_list"
  printf '[{"name":"main-required-checks","id":1}]' >"$stub_dir/rulesets_repo_list"
  printf '%s' '{"name":"duplicate","target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}},"rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"CI Success"}]}}]}' \
    >"$stub_dir/ruleset_single_7"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "WARNING" "$out_file" \
    && grep -Fq "ruleset 7: CI Success (duplicate" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(duplicate CI Success in other ruleset): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_detects_duplicate_ci_success_in_other_ruleset" "$result"
}

test_audit_ignores_rulesets_that_do_not_apply_to_main() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '[{"name":"main-required-checks","id":1},{"name":"release-only","id":7},{"name":"disabled-main","id":8},{"name":"excluded-main","id":9}]' \
    >"$stub_dir/rulesets_list"
  printf '[{"name":"main-required-checks","id":1}]' >"$stub_dir/rulesets_repo_list"
  printf '%s' '{"name":"release-only","target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/release/*"],"exclude":[]}},"rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"Release Check"}]}}]}' \
    >"$stub_dir/ruleset_single_7"
  printf '%s' '{"name":"disabled-main","target":"branch","enforcement":"disabled","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}},"rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"Disabled Check"}]}}]}' \
    >"$stub_dir/ruleset_single_8"
  printf '%s' '{"name":"excluded-main","target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["~ALL"],"exclude":["refs/heads/main"]}},"rules":[{"type":"required_status_checks","parameters":{"required_status_checks":[{"context":"Excluded Check"}]}}]}' \
    >"$stub_dir/ruleset_single_9"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -eq 0 ] \
    && grep -Fq "audit OK" "$out_file" \
    && ! grep -Fq "Release Check" "$out_file" \
    && ! grep -Fq "Disabled Check" "$out_file" \
    && ! grep -Fq "Excluded Check" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(non-main rulesets ignored): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_ignores_rulesets_that_do_not_apply_to_main" "$result"
}

test_audit_malformed_other_ruleset_is_incomplete() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '[{"name":"main-required-checks","id":1},{"name":"legacy-extra","id":7}]' \
    >"$stub_dir/rulesets_list"
  printf '[{"name":"main-required-checks","id":1}]' >"$stub_dir/rulesets_repo_list"
  printf '%s' '{"name":"legacy-extra","target":"branch","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":[]}},"rules":[{"type":"required_status_checks","parameters":{}}]}' \
    >"$stub_dir/ruleset_single_7"

  run_script "$stub_dir" "$out_file"

	  local result="fail"
	  if [ "$LAST_RC" -ne 0 ] \
	    && grep -Fq "stale required-status-check audit incomplete" "$out_file" \
	    && grep -Fq "ruleset 7 required-status-check audit parse failed" "$out_file" \
	    && ! grep -Fq "audit OK —" "$out_file" \
	    && grep -Eq '^PUT .*/rulesets/1$' "$stub_dir/calls"; then
	    result="pass"
	  else
	    echo "DEBUG(audit malformed other ruleset): rc=$LAST_RC out:"
	    cat "$out_file"
	    echo "calls:"; cat "$stub_dir/calls"
	  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_malformed_other_ruleset_is_incomplete" "$result"
}

test_updates_existing_ruleset_via_put() {
  # Regression for FIX 5: when a ruleset with the managed name already exists,
  # the script must PUT (update) it, not POST (create).
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '[{"name":"main-required-checks","id":42}]' >"$stub_dir/rulesets_list"
  printf '[{"name":"main-required-checks","id":42}]' >"$stub_dir/rulesets_repo_list"

  run_script "$stub_dir" "$out_file"

  local result="fail"
	  if [ "$LAST_RC" -eq 0 ] \
	    && grep -Fq "updating existing ruleset id=42" "$out_file" \
	    && grep -Fxq "PUT repos/Ambiguous-Interactive/lit-ledger/rulesets/42" "$stub_dir/calls" \
	    && ! grep -Eq '^POST ' "$stub_dir/calls"; then
    result="pass"
  else
    echo "DEBUG(update via PUT): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "updates_existing_ruleset_via_put" "$result"
}

test_duplicate_managed_rulesets_fail_closed() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '[{"name":"main-required-checks","id":42},{"name":"main-required-checks","id":43}]' \
    >"$stub_dir/rulesets_list"
  printf '[{"name":"main-required-checks","id":42},{"name":"main-required-checks","id":43}]' \
    >"$stub_dir/rulesets_repo_list"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "found 2 existing rulesets named 'main-required-checks'" "$out_file" \
    && [[ ! -s "$stub_dir/calls" ]]; then
    result="pass"
  else
    echo "DEBUG(duplicate managed rulesets): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "duplicate_managed_rulesets_fail_closed" "$result"
}

test_inherited_same_name_ruleset_does_not_block_create() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '[{"name":"main-required-checks","id":88,"source_type":"Organization"}]' \
    >"$stub_dir/rulesets_list"
  printf '[]' >"$stub_dir/rulesets_repo_list"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -eq 0 ] \
    && grep -Fq "no existing ruleset named 'main-required-checks'; creating" "$out_file" \
    && grep -Fxq "POST repos/Ambiguous-Interactive/lit-ledger/rulesets" "$stub_dir/calls"; then
    result="pass"
  else
    echo "DEBUG(inherited same-name create): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "inherited_same_name_ruleset_does_not_block_create" "$result"
}

test_inherited_same_name_ruleset_does_not_block_repo_update() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '[{"name":"main-required-checks","id":88,"source_type":"Organization"},{"name":"main-required-checks","id":42,"source_type":"Repository"}]' \
    >"$stub_dir/rulesets_list"
  printf '[{"name":"main-required-checks","id":42,"source_type":"Repository"}]' \
    >"$stub_dir/rulesets_repo_list"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -eq 0 ] \
    && grep -Fq "updating existing ruleset id=42" "$out_file" \
    && grep -Fxq "PUT repos/Ambiguous-Interactive/lit-ledger/rulesets/42" "$stub_dir/calls" \
    && ! grep -Fq "found 2 existing rulesets named" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(inherited same-name update): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "inherited_same_name_ruleset_does_not_block_repo_update" "$result"
}

test_audit_detects_same_name_inherited_required_check() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '[{"name":"main-required-checks","id":88,"source_type":"Organization"}]' \
    >"$stub_dir/rulesets_list"
  printf '[]' >"$stub_dir/rulesets_repo_list"
  cat >"$stub_dir/ruleset_single_88" <<'JSON'
{
  "id": 88,
  "name": "main-required-checks",
  "target": "branch",
  "enforcement": "active",
  "conditions": {
    "ref_name": {
      "include": ["~DEFAULT_BRANCH"],
      "exclude": []
    }
  },
  "rules": [
    {
      "type": "required_status_checks",
      "parameters": {
        "required_status_checks": [
          { "context": "CI Success" }
        ]
      }
    }
  ]
}
JSON

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -ne 0 ] \
    && grep -Fq "ruleset 88: CI Success (duplicate; managed ruleset already requires it)" "$out_file" \
    && grep -Fxq "POST repos/Ambiguous-Interactive/lit-ledger/rulesets" "$stub_dir/calls"; then
    result="pass"
  else
    echo "DEBUG(same-name inherited required check): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_detects_same_name_inherited_required_check" "$result"
}

test_audit_survives_protection_404() {
  # Regression for FIX 5: a real `gh api` 404 on the classic-protection endpoint
  # (no classic protection configured) must be swallowed and treated as clean.
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '1' >"$stub_dir/protection_rc"
  printf '[]' >"$stub_dir/rulesets_list"

  run_script "$stub_dir" "$out_file"

  local result="fail"
  if [ "$LAST_RC" -eq 0 ] \
    && grep -Fq "audit OK" "$out_file" \
    && ! grep -Fq "WARNING" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(protection 404): rc=$LAST_RC out:"
    cat "$out_file"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_survives_protection_404" "$result"
}

test_existing_rulesets_malformed_is_fail_closed() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '{"not valid"' >"$stub_dir/rulesets_list"
  printf '{"not valid"' >"$stub_dir/rulesets_repo_list"

  run_script "$stub_dir" "$out_file"

	  local result="fail"
	  if [ "$LAST_RC" -ne 0 ] \
	    && grep -Fq "could not parse existing rulesets" "$out_file" \
	    && [[ ! -s "$stub_dir/calls" ]]; then
	    result="pass"
	  else
    echo "DEBUG(existing rulesets malformed): rc=$LAST_RC out:"
    cat "$out_file"
    echo "calls:"; cat "$stub_dir/calls"
  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "existing_rulesets_malformed_is_fail_closed" "$result"
}

test_audit_malformed_classic_protection_is_incomplete() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_gh "$stub_dir"
  seed_defaults "$stub_dir"
  printf '{"contexts": [' >"$stub_dir/protection"

  run_script "$stub_dir" "$out_file"

	  local result="fail"
	  if [ "$LAST_RC" -ne 0 ] \
	    && grep -Fq "stale required-status-check audit incomplete" "$out_file" \
	    && grep -Fq "classic branch protection required-status-check audit parse failed" "$out_file" \
	    && ! grep -Fq "audit OK —" "$out_file" \
	    && grep -Eq '^POST .*/rulesets$' "$stub_dir/calls"; then
	    result="pass"
	  else
	    echo "DEBUG(audit malformed classic protection): rc=$LAST_RC out:"
	    cat "$out_file"
	    echo "calls:"; cat "$stub_dir/calls"
	  fi

  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "audit_malformed_classic_protection_is_incomplete" "$result"
}

# ---------------------------------------------------------------------------
# Static drift guards (regression protection for the two fixes). Kept as
# plain greps to match this file's overall style and to compose cleanly with
# the behavioral PASS/FAIL counters (no contract_finish, which would exit).
# ---------------------------------------------------------------------------
test_static_no_hardcoded_repo_default() {
  local result="pass"
  # Fix #1 regression guard: no hardcoded owner/name default for REPO, i.e.
  # no `REPO="${REPO:-<owner>/<name>}"` literal (a slash inside the default).
  if grep -Eq 'REPO="\$\{REPO:-[^"]*/[^"]*\}"' "$TARGET"; then
    result="fail"
    echo "DEBUG(static no-hardcoded-default): found a hardcoded REPO default with a slash:"
    grep -nE 'REPO="\$\{REPO:-[^"]*/[^"]*\}"' "$TARGET"
  fi
  report "static_no_hardcoded_repo_default" "$result"
}

test_static_audit_references_checks() {
  local result="pass"
  # Fix #2 regression guard: the audit must reference `.checks` so nobody
  # reverts to a contexts-only query.
  if ! grep -Fq '.checks' "$TARGET"; then
    result="fail"
    echo "DEBUG(static audit-references-checks): apply-rulesets.sh no longer references .checks"
  fi
  report "static_audit_references_checks" "$result"
}

test_static_ruleset_path_avoids_mapfile() {
	  local result="pass"
	  if grep -Eq '\b(mapfile|readarray)\b' "$TARGET" "$SCRIPT_DIR/ruleset-contracts.test.sh" "$SCRIPT_DIR/ruleset-status-checks.test.sh"; then
	    result="fail"
	    echo "DEBUG(static no-mapfile/readarray): ruleset shell path must stay Bash 3.2-compatible:"
	    grep -nE '\b(mapfile|readarray)\b' "$TARGET" "$SCRIPT_DIR/ruleset-contracts.test.sh" "$SCRIPT_DIR/ruleset-status-checks.test.sh"
	  fi
	  report "static_ruleset_path_avoids_mapfile" "$result"
	}

export REPO_ROOT

echo "Running apply-rulesets tests..."
echo "================================"

test_auto_detect_happy_path
test_explicit_repo_beats_auto_detect
test_detection_failure_is_fail_closed
test_detection_empty_is_fail_closed
test_invalid_repo_shape_space_rejected
test_invalid_repo_shape_extra_slash_rejected
test_invalid_repo_shape_dotdot_owner_rejected
test_invalid_repo_shape_dotdot_name_rejected
test_invalid_repo_shape_dot_segments_rejected
test_required_context_zero_is_fail_closed
test_required_context_multiple_is_fail_closed
test_required_context_empty_is_fail_closed
test_required_context_whitespace_only_is_fail_closed
test_required_context_wrong_name_is_fail_closed
test_required_context_missing_field_is_fail_closed
test_required_context_malformed_json_is_fail_closed
test_audit_detects_stale_app_scoped_check
test_audit_detects_stale_legacy_context
test_audit_ok_when_only_ci_success
test_audit_detects_duplicate_ci_success_in_classic_protection
test_audit_ignores_contextless_check
test_audit_detects_stale_check_in_other_ruleset
test_audit_detects_duplicate_ci_success_in_other_ruleset
test_audit_ignores_rulesets_that_do_not_apply_to_main
test_audit_malformed_other_ruleset_is_incomplete
test_updates_existing_ruleset_via_put
test_duplicate_managed_rulesets_fail_closed
test_inherited_same_name_ruleset_does_not_block_create
test_inherited_same_name_ruleset_does_not_block_repo_update
test_audit_detects_same_name_inherited_required_check
test_audit_survives_protection_404
test_existing_rulesets_malformed_is_fail_closed
test_audit_malformed_classic_protection_is_incomplete
test_static_no_hardcoded_repo_default
test_static_audit_references_checks
test_static_ruleset_path_avoids_mapfile

echo "================================"
echo "Results: $PASS passed, $FAIL failed"

if [ "$FAIL" -gt 0 ]; then
  exit 1
fi
exit 0
