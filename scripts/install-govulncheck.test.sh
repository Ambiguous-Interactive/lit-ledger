#!/usr/bin/env bash
# scripts/install-govulncheck.test.sh
# Behavioral tests for install-govulncheck.sh — the extracted `Install
# govulncheck` step from the vulncheck-backend job in
# .github/workflows/ci.yml. No network and no real `go` toolchain are
# touched: a fake `go` on PATH records the install spec and materializes
# a fake govulncheck binary, and a fake govulncheck models the cache
# hit. Asserts the cache short-circuit, the exact pinned `go install`
# invocation, the 40-hex-SHA-only pin contract (a tag or version must be
# refused before any toolchain call), failure propagation, the
# post-install verification, and the usage contract.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/install-govulncheck.sh"

PASS=0
FAIL=0
SPEC="golang.org/x/vuln/cmd/govulncheck@ef4cb2f7cae47fe3e21fc596455f694951867b29"

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# make_fake_env <work> <govulncheck-on-path: yes|no|after-install> <go-exit: 0|1>:
# builds hermetic PATH directories. The fake `go install` writes the
# spec it received into go-install.log and, unless go-exit is 1,
# materializes a fake govulncheck in <work>/installed (which is on
# PATH only for after-install) so the script's post-install guard sees
# the command a real install produces.
make_fake_env() {
  local work="$1" hit="$2" go_exit="$3"
  mkdir -p "$work/fake-bin" "$work/installed"
  if [[ "$hit" != "no" ]]; then
    printf '#!/usr/bin/env bash\n' >"$work/fake-bin/govulncheck"
    chmod +x "$work/fake-bin/govulncheck"
  fi
  cat >"$work/fake-bin/go" <<EOF
#!/usr/bin/env bash
printf '%s\n' "\$*" >> "$work/go-install.log"
if [[ "\$1" == "install" && "$go_exit" == "0" ]]; then
  printf '#!/usr/bin/env bash\n' > "$work/installed/govulncheck"
  chmod +x "$work/installed/govulncheck"
fi
exit "$go_exit"
EOF
  chmod +x "$work/fake-bin/go"
}

# run_target <work>: runs the script with the hermetic PATH and the
# pinned spec; prints "rc=<n>" only when the script fails.
# See install-shellcheck.test.sh for why the PATH is fully controlled.
REALBIN="$(mktemp -d "${TMPDIR:-/tmp}/install-govulncheck-real.XXXXXX")"
ln -s "$(command -v bash)" "$REALBIN/bash"
ln -s "$(command -v chmod)" "$REALBIN/chmod"
work="$(mktemp -d "${TMPDIR:-/tmp}/install-govulncheck-test.XXXXXX")"
trap 'rm -rf "$work" "$REALBIN"' EXIT

run_target() {
  local work="$1"
  local rc=0
  PATH="$work/fake-bin:$work/installed:$REALBIN" "$REALBIN/bash" "$TARGET" "$SPEC" >/dev/null 2>&1 || rc=$?
  if [[ "$rc" -ne 0 ]]; then echo "rc=$rc"; fi
}

# 1. Cache hit: a govulncheck already on PATH exits 0 without `go install`.
make_fake_env "$work/hit" yes 0
result="$(run_target "$work/hit")"
if [[ -z "$result" ]]; then result="pass"; else result="fail"; fi
report "cache-hit short-circuits with exit 0" "$result"
[[ -f "$work/hit/go-install.log" ]] && result="fail" || result="pass"
report "cache-hit never invokes go" "$result"

# 2. Cache miss: go install runs with exactly the pinned spec.
make_fake_env "$work/cold" no 0
result="$(run_target "$work/cold")"
if [[ -z "$result" ]]; then result="pass"; else result="fail"; fi
report "cache-miss install succeeds" "$result"
if [[ "$(cat "$work/cold/go-install.log" 2>/dev/null)" == "install $SPEC" ]]; then result="pass"; else result="fail"; fi
report "go install receives exactly the pinned spec" "$result"

# 3. A failed go install fails the script.
make_fake_env "$work/go-fail" no 1
result="$(run_target "$work/go-fail")"
if [[ "$result" == rc=1 ]]; then result="pass"; else result="fail"; fi
report "a failed go install fails the script" "$result"

# 4. An install that leaves no govulncheck on PATH fails closed.
make_fake_env "$work/no-binary" no 0
rm -f "$work/no-binary/fake-bin/go"
cat >"$work/no-binary/fake-bin/go" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$work/no-binary/fake-bin/go"
result="$(run_target "$work/no-binary")"
if [[ "$result" == rc=1 ]]; then result="pass"; else result="fail"; fi
report "a silent install without a govulncheck command fails closed" "$result"

# 5. Pin contract: a tag or version is refused before any toolchain call.
run_pin() { PATH="$work/pin/fake-bin:$REALBIN" "$REALBIN/bash" "$TARGET" "golang.org/x/vuln/cmd/govulncheck@$1" >/dev/null 2>&1 || echo "rc=$?"; }
make_fake_env "$work/pin" no 0
result="$(run_pin v1.10.0)"
if [[ "$result" == rc=2 ]]; then result="pass"; else result="fail"; fi
report "a tag-shaped pin is a usage error" "$result"
result="$(run_pin 1.10.0)"
if [[ "$result" == rc=2 ]]; then result="pass"; else result="fail"; fi
report "a version-shaped pin is a usage error" "$result"
[[ -f "$work/pin/go-install.log" ]] && result="fail" || result="pass"
report "refused pins never reach go install" "$result"

# 6. Wrong package, missing spec, and unexpected arguments are usage errors.
run_arg() { PATH="$work/pin/fake-bin:$REALBIN" "$REALBIN/bash" "$TARGET" "$@" >/dev/null 2>&1 || echo "rc=$?"; }
result="$(run_arg github.com/golangci/golangci-lint/v2/cmd/golangci-lint@ef4cb2f7cae47fe3e21fc596455f694951867b29)"
if [[ "$result" == rc=2 ]]; then result="pass"; else result="fail"; fi
report "a non-govulncheck package is a usage error" "$result"
result="$(run_arg)"
if [[ "$result" == rc=2 ]]; then result="pass"; else result="fail"; fi
report "a missing spec is a usage error" "$result"
result="$(run_arg "$SPEC" extra)"
if [[ "$result" == rc=2 ]]; then result="pass"; else result="fail"; fi
report "unexpected extra arguments are a usage error" "$result"

echo "install-govulncheck.test.sh: PASS=$PASS FAIL=$FAIL"
[[ "$FAIL" -eq 0 ]]
