#!/usr/bin/env bash
# scripts/check-dep-images.test.sh
# Behavioral tests for check-dep-images.sh. Stubs `curl` on PATH so the
# tests never hit the real Docker Hub: a script-controlled state file
# decides per-call which HTTP status the stub emits, so we can drive
# 200 / 404 / 429-then-200 / 5xx scenarios deterministically. Mirrors
# the *.test.sh pattern used by scripts/dev-deps.test.sh and
# scripts/dependabot-contracts.test.sh.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
TARGET="$SCRIPT_DIR/check-dep-images.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# stub_curl emits a curl shim driven by a "$stub_dir/responses" file
# whose lines are HTTP status codes. The shim pops one line per
# invocation. The shim also implements the subset of curl flags that
# probe_image() in check-dep-images.sh uses: --dump-header (writes a
# `HTTP/1.1 <status>` line plus an optional Retry-After header), an
# --output sink (where the body goes; we just write nothing), and
# --write-out '%{http_code}' on stdout. The status-only `--version`
# probe early-returns so the script's pre-flight `command -v curl`
# succeeds. Lines may be `<status>` or `<status>:<retry_after>` so
# the 429 case can carry a Retry-After header.
stub_curl() {
  local stub_dir="$1"
  shift
  local responses=("$@")
  local response_file="$stub_dir/responses"
  : >"$response_file"
  local r
  for r in "${responses[@]}"; do
    printf '%s\n' "$r" >>"$response_file"
  done
  cat >"$stub_dir/curl" <<'EOF'
#!/usr/bin/env bash
# Honour --version short-circuit.
for arg in "$@"; do
  if [ "$arg" = "--version" ]; then
    echo "curl-stub"
    exit 0
  fi
done

# Pull the next scripted response.
state_file="$(dirname "$(command -v curl)")/responses"
if [ ! -s "$state_file" ]; then
  # Empty queue — emit a synthetic 200 so a buggy test that overruns
  # the queue surfaces as "unexpectedly passing" rather than crashing.
  status="200"
  retry=""
else
  line="$(head -n1 "$state_file")"
  tail -n +2 "$state_file" >"$state_file.tmp" && mv "$state_file.tmp" "$state_file"
  status="${line%%:*}"
  retry="${line#*:}"
  if [ "$status" = "$retry" ]; then
    retry=""
  fi
fi

# Walk the args looking for --dump-header / --output sinks.
hdr_sink=""
out_sink=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "--dump-header" ]; then
    hdr_sink="$arg"
  elif [ "$prev" = "--output" ] || [ "$prev" = "-o" ]; then
    out_sink="$arg"
  fi
  prev="$arg"
done
if [ -n "$hdr_sink" ]; then
  {
    printf 'HTTP/1.1 %s STUB\n' "$status"
    if [ -n "$retry" ]; then
      printf 'Retry-After: %s\n' "$retry"
    fi
    printf '\n'
  } >"$hdr_sink"
fi
if [ -n "$out_sink" ]; then
  : >"$out_sink"
fi

# --write-out '%{http_code}' goes to stdout.
printf '%s' "$status"
exit 0
EOF
  chmod +x "$stub_dir/curl"
}

test_happy_path_returns_zero_with_summary_line() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_curl "$stub_dir" 200 200
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  bash "$TARGET" >"$out_file" 2>&1
  local rc=$?
  set -e

  local result="fail"
  if [ "$rc" -eq 0 ] && grep -Fq "OK: 2/2 dep images reachable on Docker Hub" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(happy path): rc=$rc out:"
    cat "$out_file"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "happy_path_returns_zero_with_summary_line" "$result"
}

test_failure_path_returns_nonzero_with_remediation() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  # Two 404 responses — the script does not retry on 404 (404 is
  # permanent); both images surface the "tag not found" failure.
  stub_curl "$stub_dir" 404 404
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  bash "$TARGET" >"$out_file" 2>&1
  local rc=$?
  set -e

  local result="fail"
  if [ "$rc" -ne 0 ] \
    && grep -Fq "tag not found on Docker Hub" "$out_file" \
    && grep -Fq "status 404" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(failure path): rc=$rc out:"
    cat "$out_file"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "failure_path_returns_nonzero_with_remediation" "$result"
}

test_missing_deps_file_fails_clearly() {
  local stub_dir tmp_root out_file
  stub_dir="$(mktemp -d)"
  tmp_root="$(mktemp -d)"
  out_file="$(mktemp)"
  # Build an isolated layout with NO docker/docker-compose.dependencies.yml
  # so the script's "deps file missing" branch fires deterministically.
  mkdir -p "$tmp_root/scripts" "$tmp_root/docker"
  cp "$TARGET" "$tmp_root/scripts/check-dep-images.sh"
  stub_curl "$stub_dir" 200
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  bash "$tmp_root/scripts/check-dep-images.sh" >"$out_file" 2>&1
  local rc=$?
  set -e

  local result="fail"
  if [ "$rc" -ne 0 ] && grep -Fq "deps file missing" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(missing deps): rc=$rc out:"
    cat "$out_file"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir" "$tmp_root"
  rm -f "$out_file"
  report "missing_deps_file_fails_clearly" "$result"
}

test_429_retried_then_succeeds() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  # Per image: first response 429 with Retry-After: 1, then 200.
  # Two images → 4 scripted responses.
  stub_curl "$stub_dir" "429:1" 200 "429:1" 200
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  bash "$TARGET" >"$out_file" 2>&1
  local rc=$?
  set -e

  local result="fail"
  if [ "$rc" -eq 0 ] \
    && grep -Fq "WARN: 429 rate-limit" "$out_file" \
    && grep -Fq "OK: 2/2 dep images reachable on Docker Hub" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(429 retry): rc=$rc out:"
    cat "$out_file"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "429_retried_then_succeeds" "$result"
}

test_5xx_fails_with_transient_message() {
  local stub_dir out_file
  stub_dir="$(mktemp -d)"
  out_file="$(mktemp)"
  stub_curl "$stub_dir" 503 503
  local saved_path="$PATH"
  export PATH="$stub_dir:$saved_path"

  set +e
  bash "$TARGET" >"$out_file" 2>&1
  local rc=$?
  set -e

  local result="fail"
  if [ "$rc" -ne 0 ] \
    && grep -Fq "transient Docker Hub error" "$out_file"; then
    result="pass"
  else
    echo "DEBUG(5xx path): rc=$rc out:"
    cat "$out_file"
  fi

  export PATH="$saved_path"
  rm -rf "$stub_dir"
  rm -f "$out_file"
  report "5xx_fails_with_transient_message" "$result"
}

# Make $REPO_ROOT visible so a test that needs to inspect the live
# deps file later can do so.
export REPO_ROOT

echo "Running check-dep-images tests..."
echo "================================"

test_happy_path_returns_zero_with_summary_line
test_failure_path_returns_nonzero_with_remediation
test_missing_deps_file_fails_clearly
test_429_retried_then_succeeds
test_5xx_fails_with_transient_message

echo "================================"
echo "Results: $PASS passed, $FAIL failed"

if [ "$FAIL" -gt 0 ]; then
  exit 1
fi
exit 0
