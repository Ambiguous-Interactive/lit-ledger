#!/usr/bin/env bash
# scripts/ci-select-export-context.test.sh
# Behavioral tests for ci-select-export-context.sh. The script decides
# whether a CI run gets LIT_LEDGER_PUBLIC_EXPORT=1: only when the tracked
# provenance file is present AND the repository's ROOT commit is the
# fresh export commit — a decision no pull request can forge, because
# adding the file (today or via an earlier merge) does not rewrite the
# root of the source repository's history. PATH-stubs a fake `git` and
# points GITHUB_ENV at a temp file, so the tests run hermetically and
# assert on the env file's contents. Mirrors the *.test.sh pattern used
# by scripts/apply-rulesets.test.sh (PASS/FAIL counters, `report`
# helper, mktemp -d stub dirs, restore PATH, exit 1 on any failure).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/ci-select-export-context.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

readonly EXPORT_ROOT_SHA="export00000000000000000000000000000000t"
readonly NORMAL_ROOT_SHA="normal000000000000000000000000000000t"
readonly EXPORT_SUBJECT="Lit Ledger public export"
readonly NORMAL_SUBJECT="Add the mobile book detail screen"

# write_stub_git <dir> <mode>: the fake `git` answers the two reads the
# script makes. mode "export-root" reports exactly one root commit whose
# subject is the builder's marker (the public repo); mode "normal-root"
# reports one root with a long-history subject (the source repository);
# mode "two-roots" reports two roots (unrelated history merged in, e.g.
# by a PR); mode "no-root" fails the rev-list read entirely.
write_stub_git() {
  local bin="$1" mode="$2"
  cat >"$bin/git" <<EOF
#!/usr/bin/env bash
set -euo pipefail
mode="$mode"
if [[ "\$*" == *"rev-list"* ]]; then
  case "\$mode" in
    export-root) echo "$EXPORT_ROOT_SHA"; exit 0 ;;
    normal-root) echo "$NORMAL_ROOT_SHA"; exit 0 ;;
    two-roots) printf '%s\n%s\n' "$EXPORT_ROOT_SHA" "second00000000000000000000000000000root"; exit 0 ;;
    no-root) exit 1 ;;
  esac
fi
if [[ "\$*" == *"log"* ]]; then
  case "\$mode" in
    export-root) echo "$EXPORT_SUBJECT"; exit 0 ;;
    normal-root) echo "$NORMAL_SUBJECT"; exit 0 ;;
    two-roots) echo "$EXPORT_SUBJECT"; exit 0 ;;
  esac
fi
exit 0
EOF
  chmod +x "$bin/git"
}

# run_case <dir> <mode> <with-file> [no-github-env]: runs the target in a
# temp workdir and prints "rc=<n> env=<contents>".
run_case() {
  local dir="$1" mode="$2" with_file="$3" no_env="${4:-}"
  local bin="$dir/bin"
  rm -rf "$bin"
  mkdir -p "$bin" "$dir/work"
  write_stub_git "$bin" "$mode"
  if [[ "$with_file" == "yes" ]]; then
    printf '{"schema": 1}\n' >"$dir/work/.public-export.json"
  fi
  local env_file="$dir/github-env"
  : >"$env_file"
  local rc=0
  (
    cd "$dir/work"
    export PATH="$bin:$PATH"
    if [[ "$no_env" == "no-env" ]]; then
      env -u GITHUB_ENV bash "$TARGET"
    else
      GITHUB_ENV="$env_file" bash "$TARGET"
    fi
  ) >"$dir/out" 2>&1 || rc=$?
  printf 'rc=%s env=%s\n' "$rc" "$(cat "$env_file")"
}

case_dir="$(mktemp -d)"
trap 'rm -rf "$case_dir"' EXIT

# --- no provenance file: source context, nothing written --------------------

run_case "$case_dir/nofile" export-root no >"$case_dir/nofile.out"
if grep -q "rc=0 env=$" "$case_dir/nofile.out" && grep -q "source context" "$case_dir/nofile/out"; then
  report "no provenance file keeps source context" pass
else
  report "no provenance file keeps source context" fail
fi

# --- export root commit: export context --------------------------------------

run_case "$case_dir/public" export-root yes >"$case_dir/public.out"
if grep -q "rc=0 env=LIT_LEDGER_PUBLIC_EXPORT=1" "$case_dir/public.out"; then
  report "the public repo's export root selects export context" pass
else
  report "the public repo's export root selects export context" fail
fi

# --- provenance added by a PR in the source repo: strict context -------------

run_case "$case_dir/prfile" normal-root yes >"$case_dir/prfile.out"
if grep -q "rc=0 env=$" "$case_dir/prfile.out" && grep -q "not the export commit" "$case_dir/prfile/out"; then
  report "a PR-added provenance file cannot unlock export context" pass
else
  report "a PR-added provenance file cannot unlock export context" fail
fi

# --- provenance merged earlier, PLAN.md deleted later: strict context --------

# The same stub models it: the file being in the base commit changes
# nothing, because the root commit is still the source history's.
run_case "$case_dir/merged" normal-root yes >"$case_dir/merged.out"
report "an earlier-merged provenance file cannot unlock export context" "$(grep -q 'rc=0 env=LIT_LEDGER_PUBLIC_EXPORT=1' "$case_dir/merged.out" && echo fail || echo pass)"

# --- unreadable history fails safe to source context -------------------------

run_case "$case_dir/noroot" no-root yes >"$case_dir/noroot.out"
if grep -q "rc=0 env=$" "$case_dir/noroot.out" && grep -q "exactly one root commit, found 0" "$case_dir/noroot/out"; then
  report "unreadable history fails safe to source context" pass
else
  report "unreadable history fails safe to source context" fail
fi

# --- merged-in unrelated history (two roots) fails to source context ---------

run_case "$case_dir/tworoots" two-roots yes >"$case_dir/tworoots.out"
if grep -q "rc=0 env=$" "$case_dir/tworoots.out" && grep -q "found 2" "$case_dir/tworoots/out"; then
  report "a second root commit cannot spoof export context" pass
else
  report "a second root commit cannot spoof export context" fail
fi

# --- missing GITHUB_ENV fails loudly ----------------------------------------

run_case "$case_dir/noenv" export-root yes no-env >"$case_dir/noenv.out"
if grep -q "rc=1" "$case_dir/noenv.out" && grep -q "GITHUB_ENV must be set" "$case_dir/noenv/out"; then
  report "missing GITHUB_ENV fails loudly" pass
else
  report "missing GITHUB_ENV fails loudly" fail
fi

echo ""
echo "ci-select-export-context tests: $PASS passed, $FAIL failed"
if [[ "$FAIL" -gt 0 ]]; then
  exit 1
fi
