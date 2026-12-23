#!/usr/bin/env bash
# scripts/run-site-link-check.test.sh
# Behavioral tests for run-site-link-check.sh — the extracted `Check site
# links` step from the ci.yml Site Link Check job. The script must serve a
# site directory on 127.0.0.1, wait for readiness, crawl it with
# scripts/check_site_links.py, kill the server on exit, and take both the
# site directory and the port from argv.
#
# Hermetic by construction: the real checker's defaults require the whole
# docs site tree plus five external github.com URLs, so the test builds a
# minimal repository mirror in a temp dir (outside the repository) holding
# a copy of run-site-link-check.sh plus a copy of check_site_links.py with
# DEFAULT_REQUIRED_PATHS/DEFAULT_REQUIRED_URLS trimmed to the fixture —
# the crawl/FAIL semantics exercised here are the checker's own. Every
# invocation is wrapped in `timeout` so no case can hang. Mirrors the
# *.test.sh pattern used by scripts/ci-select-export-context.test.sh.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RUNNER="$SCRIPT_DIR/run-site-link-check.sh"
CHECKER="$SCRIPT_DIR/check_site_links.py"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# free_port: an unused loopback port, allocated by the kernel.
free_port() {
  python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'
}

# port_is_free <port>: true when nothing is listening (SO_REUSEADDR, so a
# socket left in TIME_WAIT by finished requests does not false-positive).
port_is_free() {
  python3 - "$1" <<'PY'
import socket
import sys

probe = socket.socket()
probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
try:
    probe.bind(("127.0.0.1", int(sys.argv[1])))
except OSError:
    sys.exit(1)
finally:
    probe.close()
PY
}

# write_page <file> <title> <link-target>: minimal HTML the checker crawls
# (it only walks links inside documents starting with <!doctype/<html).
write_page() {
  local file="$1" title="$2" link="$3"
  cat >"$file" <<EOF
<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>$title</title></head>
<body><h1>$title</h1><p><a href="$link">next</a></p></body>
</html>
EOF
}

# make_mirror <work>: the temp repository mirror with the runner and the
# fixture-scoped checker copy.
make_mirror() {
  local work="$1"
  mkdir -p "$work/scripts"
  cp "$RUNNER" "$work/scripts/"
  python3 - "$CHECKER" "$work/scripts/check_site_links.py" <<'PY'
import re
import sys
from pathlib import Path

source = Path(sys.argv[1]).read_text(encoding="utf-8")
source = re.sub(
    r"DEFAULT_REQUIRED_PATHS = \(.*?\)\n",
    'DEFAULT_REQUIRED_PATHS = ("index.html",)\n',
    source,
    flags=re.S,
)
source = re.sub(
    r"DEFAULT_REQUIRED_URLS = \(.*?\)\n",
    "DEFAULT_REQUIRED_URLS = ()\n",
    source,
    flags=re.S,
)
Path(sys.argv[2]).write_text(source, encoding="utf-8")
PY
}

# write_fixture <work> <mode>: mode "healthy" links index -> about -> index;
# mode "broken" links index -> a page that does not exist.
write_fixture() {
  local work="$1" mode="$2"
  mkdir -p "$work/_site"
  if [[ "$mode" == "healthy" ]]; then
    write_page "$work/_site/index.html" "Home" "about.html"
    write_page "$work/_site/about.html" "About" "index.html"
  else
    write_page "$work/_site/index.html" "Home" "missing.html"
  fi
}

# run_check <work> <port> [extra mirror setup done by caller]: runs the
# target from the mirror root under a hard timeout and prints "rc=<n>".
run_check() {
  local work="$1" port="$2"
  local rc=0
  (cd "$work" && timeout 120 bash scripts/run-site-link-check.sh _site "$port") \
    >"$work/out" 2>&1 || rc=$?
  echo "rc=$rc"
}

work_root="$(mktemp -d)"
squat_pid=""
cleanup() {
  # The readiness fixture's squatter can outlive an early set -e exit, so
  # the EXIT trap reaps it before removing the workspace.
  if [[ -n "$squat_pid" ]]; then
    kill "$squat_pid" 2>/dev/null || true
    wait "$squat_pid" 2>/dev/null || true
  fi
  rm -rf "$work_root"
}
trap cleanup EXIT

# --- a healthy site passes with crawl output ----------------------------------

healthy_port="$(free_port)"
work="$work_root/healthy"
make_mirror "$work"
write_fixture "$work" healthy
out="$(run_check "$work" "$healthy_port")"
if [[ "$out" == "rc=0" ]] &&
  grep -q "crawled 2 pages" "$work/out" &&
  grep -q "site link check: 0 failure(s)" "$work/out"; then
  report "a healthy site exits 0 with crawl output" pass
else
  report "a healthy site exits 0 with crawl output" fail
  sed -n '1,30p' "$work/out" >&2 || true
fi

# --- the local server never leaks past the script's exit -----------------------

if port_is_free "$healthy_port"; then
  report "the EXIT trap stops the local server" pass
else
  report "the EXIT trap stops the local server" fail
fi

# --- a broken internal link fails the run ---------------------------------------

broken_port="$(free_port)"
work="$work_root/broken"
make_mirror "$work"
write_fixture "$work" broken
out="$(run_check "$work" "$broken_port")"
if [[ "$out" != "rc=0" ]] &&
  grep -q "FAIL: link target .*$broken_port/missing.html answered HTTP 404" "$work/out" &&
  grep -q "site link check: 1 failure(s)" "$work/out"; then
  report "a broken internal link exits nonzero and names the failure" pass
else
  report "a broken internal link exits nonzero and names the failure" fail
  sed -n '1,30p' "$work/out" >&2 || true
fi

# --- the port comes from argv: two runs are isolated at once ---------------------
# If the port argument were ignored, both runs would collide on the default
# port: the second server would not bind and the broken run would crawl the
# healthy mirror and pass. Both verdicts holding simultaneously proves the
# argv port is honored.

iso_a="$(free_port)"
iso_b="$(free_port)"
work_a="$work_root/iso-healthy"
work_b="$work_root/iso-broken"
make_mirror "$work_a"
make_mirror "$work_b"
write_fixture "$work_a" healthy
write_fixture "$work_b" broken
(cd "$work_a" && timeout 120 bash scripts/run-site-link-check.sh _site "$iso_a") \
  >"$work_a/out" 2>&1 &
pid_a=$!
(cd "$work_b" && timeout 120 bash scripts/run-site-link-check.sh _site "$iso_b") \
  >"$work_b/out" 2>&1 &
pid_b=$!
rc_a=0
rc_b=0
wait "$pid_a" || rc_a=$?
wait "$pid_b" || rc_b=$?
if [[ "$rc_a" == "0" ]] && [[ "$rc_b" != "0" ]] &&
  grep -q "site link check: 0 failure(s)" "$work_a/out" &&
  grep -q "answered HTTP 404" "$work_b/out"; then
  report "concurrent runs crawl their own argv ports" pass
else
  report "concurrent runs crawl their own argv ports" fail
  echo "healthy rc=$rc_a:" >&2
  sed -n '1,30p' "$work_a/out" >&2 || true
  echo "broken rc=$rc_b:" >&2
  sed -n '1,30p' "$work_b/out" >&2 || true
fi

# --- readiness failure refuses to crawl an unrelated listener ------------------
# A port held by a server that never answers /index.html (the occupied-port
# failure mode) must exit nonzero with a diagnostic instead of crawling
# whatever is listening there. The squatted port makes the runner's own
# server exit (bind failure), which the liveness guard catches immediately.
# The env override keeps the window short so this case cannot hang.

squat_port="$(free_port)"
squat_pid=""
python3 - "$squat_port" <<'PY' &
import socket
import sys
import time

listener = socket.socket()
listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
listener.bind(("127.0.0.1", int(sys.argv[1])))
listener.listen(1)
listener.accept()
time.sleep(15)
PY
squat_pid=$!
work="$work_root/readiness"
make_mirror "$work"
write_fixture "$work" healthy
readiness_rc=0
(cd "$work" && SITE_LINK_READINESS_ATTEMPTS=2 timeout 60 \
  bash scripts/run-site-link-check.sh _site "$squat_port") \
  >"$work/out" 2>&1 || readiness_rc=$?
kill "$squat_pid" 2>/dev/null || true
wait "$squat_pid" 2>/dev/null || true
squat_pid=""
if [[ "$readiness_rc" != "0" ]] &&
  grep -q "127.0.0.1:$squat_port" "$work/out" &&
  grep -q "refusing to crawl" "$work/out"; then
  report "readiness failure refuses to crawl an unrelated listener" pass
else
  report "readiness failure refuses to crawl an unrelated listener" fail
  sed -n '1,30p' "$work/out" >&2 || true
fi

# --- bad usage fails loudly ------------------------------------------------------

work="$work_root/usage"
make_mirror "$work"
write_fixture "$work" healthy
usage_rc=0
(cd "$work" && timeout 30 bash scripts/run-site-link-check.sh) >"$work/out" 2>&1 || usage_rc=$?
port_rc=0
(cd "$work" && timeout 30 bash scripts/run-site-link-check.sh _site not-a-port) \
  >"$work/out-port" 2>&1 || port_rc=$?
if [[ "$usage_rc" == "2" ]] && grep -q "usage:" "$work/out" &&
  [[ "$port_rc" == "2" ]] && grep -q "port must be numeric" "$work/out-port"; then
  report "missing or non-numeric arguments fail loudly" pass
else
  report "missing or non-numeric arguments fail loudly" fail
fi

echo ""
echo "run-site-link-check tests: $PASS passed, $FAIL failed"
if [[ "$FAIL" -gt 0 ]]; then
  exit 1
fi
