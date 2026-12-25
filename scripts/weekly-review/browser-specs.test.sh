#!/usr/bin/env bash
# scripts/weekly-review/browser-specs.test.sh
# Behavioral tests for weekly-review/browser-specs.sh — the extracted
# WEEKLY_BROWSER_SPECS splitting used by the weekly-improvement.yml
# browser lanes. The script must apply `read -ra` splitting semantics
# (one input line, whitespace delimiters, one spec per output line) and
# fail loudly on an empty selection.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RUNNER="$SCRIPT_DIR/browser-specs.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# run_specs <env-value>: prints the script's stdout with the env var set.
run_specs() {
  WEEKLY_BROWSER_SPECS=$1 "$RUNNER"
}

# assert_specs <env-value> <expected-lines...>: the output is exactly the
# expected specs, one per line, in order.
assert_specs() {
  local name="$1" value="$2"
  shift 2
  local expected actual
  expected=$(printf '%s\n' "$@")
  if actual=$(run_specs "$value") && [[ $actual == "$expected" ]]; then
    report "$name" pass
  else
    report "$name" fail
  fi
}

assert_specs "the workflow's five specs split one per line" \
  "a11y-regression.spec.ts library-seed-wizard.spec.ts library-responsive.spec.ts book-to-contact-one-click.spec.ts weekly-persistence.spec.ts" \
  "a11y-regression.spec.ts" "library-seed-wizard.spec.ts" "library-responsive.spec.ts" \
  "book-to-contact-one-click.spec.ts" "weekly-persistence.spec.ts"

assert_specs "repeated spec names pass through unchanged" \
  "a.spec.ts a.spec.ts a.spec.ts" \
  "a.spec.ts" "a.spec.ts" "a.spec.ts"

assert_specs "tabs separate specs on the one input line" \
  "$(printf 'a.spec.ts\tb.spec.ts\tc.spec.ts')" \
  "a.spec.ts" "b.spec.ts" "c.spec.ts"

assert_specs "a single spec passes through" \
  "only-one.spec.ts" \
  "only-one.spec.ts"

# mapfile round-trip: the caller shape the workflow uses yields the same
# argv array the inline `read -ra` heredoc produced.
mapfile -t specs < <(WEEKLY_BROWSER_SPECS="x.spec.ts y.spec.ts" "$RUNNER")
if ((${#specs[@]} == 2)) && [[ ${specs[0]} == "x.spec.ts" && ${specs[1]} == "y.spec.ts" ]]; then
  report "mapfile round-trip yields the argv array" pass
else
  report "mapfile round-trip yields the argv array" fail
fi

# Empty and whitespace-only selections fail instead of running (or
# vacuously passing) an unselected lane.
for empty in "" "   " $'\n\t'; do
  if WEEKLY_BROWSER_SPECS=$empty "$RUNNER" >/dev/null 2>&1; then
    report "empty selection fails" fail
    empty_failed=absent
    break
  else
    empty_failed=present
  fi
done
if [[ ${empty_failed:-absent} == present ]]; then
  report "empty selection fails" pass
fi

# The workflow's capture shape: a status-checked command substitution
# propagates the failure under set -e, unlike a process substitution.
if bash -c 'set -euo pipefail
  specs_raw=$(WEEKLY_BROWSER_SPECS="" '"$RUNNER"')
  mapfile -t specs <<<"$specs_raw"' 2>/dev/null; then
  report "the substitution capture propagates the empty-selection failure" fail
else
  report "the substitution capture propagates the empty-selection failure" pass
fi

echo
echo "passed: $PASS failed: $FAIL"
[[ $FAIL -eq 0 ]]
