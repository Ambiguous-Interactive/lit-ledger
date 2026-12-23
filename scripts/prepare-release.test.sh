#!/usr/bin/env bash
# scripts/prepare-release.test.sh
# Behavioral tests for prepare-release.sh — the extracted `Prepare
# release tools and image name` step (id: release) from release.yml.
# Each case runs in a mktemp -d sandbox with GITHUB_OUTPUT and
# GITHUB_PATH pointed at temp files and a fake syft executable.
# Asserts the lowercased image output value, the syft directory
# registered on GITHUB_PATH, the missing-syft failure, the missing-env
# contracts, the local (no GITHUB_PATH/GITHUB_OUTPUT) stdout fallback,
# and the usage error. Mirrors the *.test.sh pattern used by
# scripts/assemble-docs-site.test.sh (PASS/FAIL counters, `report`
# helper, mktemp -d, cleanup on exit, exit 1 on any failure).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/prepare-release.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# write_fixture <work>: a fake syft executable the presence gate accepts.
write_fixture() {
  local work="$1"
  mkdir -p "$work/tools"
  cat >"$work/tools/syft" <<'EOF'
#!/usr/bin/env bash
echo "fake syft $*"
EOF
  chmod +x "$work/tools/syft"
}

# run_target <work> [KEY=VALUE ...]: runs the script from the fixture
# workdir with the given env, prints "rc=<n>".
run_target() {
  local work="$1"
  shift
  local rc=0
  (cd "$work" && env "$@" bash "$TARGET") >"$work/out" 2>&1 || rc=$?
  echo "rc=$rc"
}

work_root="$(mktemp -d)"
trap 'rm -rf "$work_root"' EXIT

# --- success: syft dir on GITHUB_PATH, lowercased image on GITHUB_OUTPUT -----

work="$work_root/success"
write_fixture "$work"
: >"$work/github-path"
: >"$work/github-output"
out="$(run_target "$work" \
  SYFT_PATH="$work/tools/syft" \
  GITHUB_REPOSITORY="Ambiguous-Interactive/Lit-Ledger" \
  GITHUB_PATH="$work/github-path" \
  GITHUB_OUTPUT="$work/github-output")"
if [[ "$out" == "rc=0" ]] \
  && [[ "$(cat "$work/github-path")" == "$work/tools" ]] \
  && [[ "$(cat "$work/github-output")" == "image=ghcr.io/ambiguous-interactive/lit-ledger" ]]; then
  report "syft's directory lands on GITHUB_PATH and the image output is the lowercased repo" pass
else
  report "syft's directory lands on GITHUB_PATH and the image output is the lowercased repo" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- missing syft fails naming SYFT_PATH --------------------------------------

work="$work_root/no-syft"
mkdir -p "$work"
out="$(run_target "$work" \
  SYFT_PATH="$work/tools/absent-syft" \
  GITHUB_REPOSITORY="Ambiguous-Interactive/Lit-Ledger" \
  GITHUB_PATH="$work/github-path" \
  GITHUB_OUTPUT="$work/github-output")"
if [[ "$out" == "rc=1" ]] && grep -q "syft is not executable at SYFT_PATH=" "$work/out"; then
  report "a missing syft binary fails naming SYFT_PATH" pass
else
  report "a missing syft binary fails naming SYFT_PATH" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- present but non-executable syft fails the gate ---------------------------

work="$work_root/nonexec-syft"
write_fixture "$work"
chmod -x "$work/tools/syft"
out="$(run_target "$work" \
  SYFT_PATH="$work/tools/syft" \
  GITHUB_REPOSITORY="Ambiguous-Interactive/Lit-Ledger" \
  GITHUB_PATH="$work/github-path" \
  GITHUB_OUTPUT="$work/github-output")"
if [[ "$out" == "rc=1" ]] && grep -q "syft is not executable" "$work/out"; then
  report "a non-executable syft binary fails the presence gate" pass
else
  report "a non-executable syft binary fails the presence gate" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- missing required env fails naming the variable ---------------------------

work="$work_root/missing-syft-path"
write_fixture "$work"
out="$(run_target "$work" GITHUB_REPOSITORY="Ambiguous-Interactive/Lit-Ledger")"
if [[ "$out" == "rc=1" ]] && grep -q "SYFT_PATH" "$work/out"; then
  report "a missing SYFT_PATH fails naming the variable" pass
else
  report "a missing SYFT_PATH fails naming the variable" fail
  sed -n '1,20p' "$work/out" >&2
fi

work="$work_root/missing-repo"
write_fixture "$work"
# GITHUB_REPOSITORY= (explicitly empty): Actions runners export it globally,
# so the missing-input path must be exercised hermetically.
out="$(run_target "$work" SYFT_PATH="$work/tools/syft" GITHUB_REPOSITORY=)"
if [[ "$out" == "rc=1" ]] && grep -q "GITHUB_REPOSITORY" "$work/out"; then
  report "a missing GITHUB_REPOSITORY fails naming the variable" pass
else
  report "a missing GITHUB_REPOSITORY fails naming the variable" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- no GITHUB_PATH/GITHUB_OUTPUT: both values print to stdout ----------------

work="$work_root/local-run"
write_fixture "$work"
out="$(run_target "$work" \
  SYFT_PATH="$work/tools/syft" \
  GITHUB_REPOSITORY="Ambiguous-Interactive/Lit-Ledger" \
  GITHUB_PATH= \
  GITHUB_OUTPUT=)"
if [[ "$out" == "rc=0" ]] \
  && grep -q "GITHUB_PATH not set (local run); syft directory: $work/tools" "$work/out" \
  && grep -q "image would be ghcr.io/ambiguous-interactive/lit-ledger" "$work/out"; then
  report "without the GITHUB_* files the syft dir and image name print for local use" pass
else
  report "without the GITHUB_* files the syft dir and image name print for local use" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- any argument is a usage error --------------------------------------------

work="$work_root/extra-arg"
write_fixture "$work"
rc=0
(cd "$work" && env SYFT_PATH="$work/tools/syft" GITHUB_REPOSITORY="Ambiguous-Interactive/Lit-Ledger" \
  bash "$TARGET" unexpected-arg) >"$work/out" 2>&1 || rc=$?
out="rc=$rc"
if [[ "$out" == "rc=2" ]] && grep -q "usage:" "$work/out"; then
  report "unexpected arguments fail with a usage error" pass
else
  report "unexpected arguments fail with a usage error" fail
  sed -n '1,20p' "$work/out" >&2
fi

echo ""
echo "prepare-release tests: $PASS passed, $FAIL failed"
if [[ "$FAIL" -gt 0 ]]; then
  exit 1
fi
