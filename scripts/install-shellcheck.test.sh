#!/usr/bin/env bash
# scripts/install-shellcheck.test.sh
# Behavioral tests for install-shellcheck.sh — the extracted `Install
# the shellcheck CLI` step from the dev-script-reliability job in
# .github/workflows/ci.yml. No network and no system apt are touched:
# the cold path runs against fake `sudo`/`apt-get` binaries on PATH that
# record their invocations, and the fake `apt-get install` materializes
# a fake shellcheck to satisfy the post-install guard. Asserts the warm
# short-circuit, the apt call order (update before install), failure
# propagation, the post-install verification, and the usage contract.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/install-shellcheck.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# make_fake_bin <work>: a PATH directory with fake sudo/apt-get. apt-get
# records every invocation in calls.log and `install` drops a fake
# a fake shellcheck binary into <work>/installed (which the caller puts on
# PATH), so the script's post-install guard observes a real command.
make_fake_bin() {
  local work="$1"
  mkdir -p "$work/fake-bin" "$work/installed"
  cat >"$work/fake-bin/sudo" <<'EOF'
#!/usr/bin/env bash
exec "$@"
EOF
  cat >"$work/fake-bin/apt-get" <<EOF
#!/usr/bin/env bash
printf '%s\n' "\$*" >> "$work/calls.log"
if [[ "\$1" == "install" ]]; then
  printf '#!/usr/bin/env bash\n' > "$work/installed/shellcheck"
  chmod +x "$work/installed/shellcheck"
fi
EOF
  chmod +x "$work/fake-bin/sudo" "$work/fake-bin/apt-get"
}

# run_target <work> [extra PATH entries...]: runs the script with the
# fake bin dir (and any caller-supplied entries) PREPENDED to the real
# PATH, so the fake sudo/apt-get shadow the system tools while bash and
# the rest of the toolchain stay reachable. Prints "rc=<n>" only when
# the script fails.
run_target() {
  local work="$1"
  shift
  local rc=0
  local extra_path=""
  local arg
  for arg in "$@"; do extra_path="$extra_path:$arg"; done
  PATH="$work/fake-bin:$work/installed$extra_path:$REALBIN" "$REALBIN/bash" "$TARGET" >/dev/null 2>&1 || rc=$?
  echo "rc=$rc"
}

# The devcontainer and CI runners both ship a real shellcheck, so every
# cold-path case runs against a hermetic PATH: fake-bin (fake sudo +
# apt-get) first, then installed (where the fake apt-get drops the fake
# a fake shellcheck), then realbin (only bash, for the shebang-less direct
# invocation) — the real system tools are unreachable by construction.
REALBIN="$(mktemp -d "${TMPDIR:-/tmp}/install-shellcheck-real.XXXXXX")"
ln -s "$(command -v bash)" "$REALBIN/bash"
ln -s "$(command -v chmod)" "$REALBIN/chmod"
work="$(mktemp -d "${TMPDIR:-/tmp}/install-shellcheck-test.XXXXXX")"
trap 'rm -rf "$work" "$REALBIN"' EXIT

# 1. Warm path: a shellcheck already on PATH exits 0 without calling apt.
mkdir -p "$work/warm/fake-bin"
printf '#!/usr/bin/env bash\n' >"$work/warm/fake-bin/shellcheck"
chmod +x "$work/warm/fake-bin/shellcheck"
run_warm() { PATH="$work/warm/fake-bin:$REALBIN" "$REALBIN/bash" "$TARGET" >/dev/null 2>&1 || echo "rc=$?"; }
result="$(run_warm)"
if [[ -z "$result" ]]; then result="pass"; else result="fail"; fi
report "warm PATH hit short-circuits with exit 0" "$result"
[[ -f "$work/calls.log" ]] && result="fail" || result="pass"
report "warm path never invokes apt-get" "$result"

# 2. Cold path: update runs before install, and both go through sudo.
make_fake_bin "$work/cold"
result="$(run_target "$work/cold")"
if [[ "$result" == rc=0 ]]; then result="pass"; else result="fail"; fi
report "cold install succeeds" "$result"
if [[ "$(cat "$work/cold/calls.log" 2>/dev/null)" == $'update\ninstall -y shellcheck' ]]; then result="pass"; else result="fail"; fi
report "apt-get update precedes apt-get install -y shellcheck" "$result"
if [[ -x "$work/cold/installed/shellcheck" ]]; then result="pass"; else result="fail"; fi
report "a successful install leaves a shellcheck command" "$result"

# 3. A failed install command fails the script.
make_fake_bin "$work/fail-install"
cat >"$work/fail-install/fake-bin/apt-get" <<EOF
#!/usr/bin/env bash
printf '%s\n' "\$*" >> "$work/fail-install/calls.log"
exit 1
EOF
chmod +x "$work/fail-install/fake-bin/apt-get"
result="$(run_target "$work/fail-install")"
if [[ "$result" == rc=1 ]]; then result="pass"; else result="fail"; fi
report "a failed apt-get install fails the script" "$result"

# 4. An install that leaves no shellcheck fails closed after installing.
make_fake_bin "$work/no-binary"
cat >"$work/no-binary/fake-bin/apt-get" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$work/no-binary/fake-bin/apt-get"
result="$(run_target "$work/no-binary")"
if [[ "$result" == rc=1 ]]; then result="pass"; else result="fail"; fi
report "a silent install without a shellcheck command fails closed" "$result"

# 5. Usage: any argument is a usage error.
run_usage() { PATH="$work/fake-bin:$REALBIN" "$REALBIN/bash" "$TARGET" "extra-arg" >/dev/null 2>&1 || echo "rc=$?"; }
result="$(run_usage)"
if [[ "$result" == rc=2 ]]; then result="pass"; else result="fail"; fi
report "an unexpected argument is a usage error" "$result"

echo "install-shellcheck.test.sh: PASS=$PASS FAIL=$FAIL"
[[ "$FAIL" -eq 0 ]]
