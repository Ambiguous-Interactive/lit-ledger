#!/usr/bin/env bash
# scripts/assemble-docs-site.test.sh
# Behavioral tests for assemble-docs-site.sh — the single source of truth
# behind the ci.yml Site Link Check artifact and the pages.yml deploy
# artifact. Builds a tiny fixture site in a temp workdir (outside the
# repository), runs the script from there, and asserts the artifact is
# exactly the site tree plus the API spec at api/openapi.yaml, honoring
# both the default and the explicit destination, and failing clearly when
# the inputs are missing. Mirrors the *.test.sh pattern used by
# scripts/ci-select-export-context.test.sh (PASS/FAIL counters, `report`
# helper, mktemp -d, cleanup on exit, exit 1 on any failure).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/assemble-docs-site.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# write_fixture <work>: a minimal site tree plus the API spec the script
# assembles.
write_fixture() {
  local work="$1"
  mkdir -p "$work/site/styles" "$work/docs"
  cat >"$work/site/index.html" <<'EOF'
<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Lit Ledger</title></head>
<body><h1>Lit Ledger</h1><p><a href="api.html">API</a></p></body>
</html>
EOF
  printf 'body { margin: 0; }\n' >"$work/site/styles/style.css"
  printf 'openapi: 3.1.0\ninfo:\n  title: Lit Ledger API\n' >"$work/docs/openapi.yaml"
}

# run_target <work> [args...]: runs the script in the fixture workdir and
# prints "rc=<n>".
run_target() {
  local work="$1"
  shift
  local rc=0
  (cd "$work" && bash "$TARGET" "$@") >"$work/out" 2>&1 || rc=$?
  echo "rc=$rc"
}

work_root="$(mktemp -d)"
trap 'rm -rf "$work_root"' EXIT

# --- default destination: _site, exactly site tree + api spec ----------------

work="$work_root/default"
write_fixture "$work"
if [[ "$(run_target "$work")" == "rc=0" ]] &&
  [[ -f "$work/_site/index.html" ]] &&
  [[ -f "$work/_site/styles/style.css" ]] &&
  [[ -f "$work/_site/api/openapi.yaml" ]] &&
  cmp -s "$work/_site/api/openapi.yaml" "$work/docs/openapi.yaml" &&
  [[ "$(cd "$work/_site" && find . -mindepth 1 -maxdepth 1 -printf '%f\n' | sort)" == $'api\nindex.html\nstyles' ]]; then
  report "default dest builds _site as the site tree plus the API spec" pass
else
  report "default dest builds _site as the site tree plus the API spec" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- explicit destination argument -------------------------------------------

work="$work_root/explicit"
write_fixture "$work"
if [[ "$(run_target "$work" out2)" == "rc=0" ]] &&
  [[ -f "$work/out2/index.html" ]] &&
  [[ -f "$work/out2/api/openapi.yaml" ]] &&
  [[ ! -e "$work/_site" ]]; then
  report "an explicit dest-dir argument is honored and _site is untouched" pass
else
  report "an explicit dest-dir argument is honored and _site is untouched" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- missing site/ fails clearly ----------------------------------------------

work="$work_root/nosite"
mkdir -p "$work/docs"
printf 'openapi: 3.1.0\n' >"$work/docs/openapi.yaml"
out="$(run_target "$work")"
if [[ "$out" == "rc=1" ]] && grep -q "site/ not found" "$work/out"; then
  report "a missing site/ fails clearly" pass
else
  report "a missing site/ fails clearly" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- missing docs/openapi.yaml fails clearly ----------------------------------

work="$work_root/nospec"
mkdir -p "$work/site"
printf '<!doctype html>\n' >"$work/site/index.html"
out="$(run_target "$work")"
if [[ "$out" == "rc=1" ]] && grep -q "docs/openapi.yaml not found" "$work/out"; then
  report "a missing docs/openapi.yaml fails clearly" pass
else
  report "a missing docs/openapi.yaml fails clearly" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- too many arguments fails loudly ------------------------------------------

work="$work_root/extra"
write_fixture "$work"
out="$(run_target "$work" a b)"
if [[ "$out" == "rc=2" ]] && grep -q "expected at most one argument" "$work/out"; then
  report "extra arguments fail loudly" pass
else
  report "extra arguments fail loudly" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

echo ""
echo "assemble-docs-site tests: $PASS passed, $FAIL failed"
if [[ "$FAIL" -gt 0 ]]; then
  exit 1
fi
