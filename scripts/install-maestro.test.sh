#!/usr/bin/env bash
# scripts/install-maestro.test.sh
# Behavioral tests for install-maestro.sh — the extracted `Install
# Maestro` step from the mobile-e2e.yml android-emulator-sign-in job.
# The download is redirected at a local file:// zip fixture via the
# MAESTRO_DOWNLOAD_URL override, so no network is touched. Asserts a
# verified archive unpacks to maestro/bin and is registered on
# GITHUB_PATH, that a corrupt checksum fails with a clear message and
# installs nothing, the missing/malformed input contracts, and the
# local (no GITHUB_PATH) stdout fallback. Mirrors the *.test.sh pattern
# used by scripts/assemble-docs-site.test.sh (PASS/FAIL counters,
# `report` helper, mktemp -d, cleanup on exit, exit 1 on any failure).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/install-maestro.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# make_zip_fixture <work>: an archive in the upstream maestro.zip layout
# (maestro/bin/maestro executable plus a sibling payload), plus its
# correct sha256 on stdout.
make_zip_fixture() {
  local work="$1"
  mkdir -p "$work/src/maestro/bin"
  cat >"$work/src/maestro/bin/maestro" <<'EOF'
#!/usr/bin/env bash
echo "fake maestro $*"
EOF
  chmod +x "$work/src/maestro/bin/maestro"
  printf 'payload\n' >"$work/src/maestro/bin/maestro-analyze"
  (cd "$work/src" && zip -q -r "$work/maestro.zip" maestro)
  sha256sum "$work/maestro.zip" | cut -d' ' -f1
}

# run_target <work> [KEY=VALUE ...]: runs the script with the given env
# (a version and the fixture's digest must be supplied by the caller),
# prints "rc=<n>". The fixture archive URL applies only when the caller
# did not supply MAESTRO_DOWNLOAD_URL — env's handling of duplicate
# operands is implementation-defined, so a caller-supplied URL must never
# be clobbered by a second assignment.
run_target() {
  local work="$1"
  shift
  local rc=0
  local arg has_url=false
  for arg in "$@"; do
    case "$arg" in MAESTRO_DOWNLOAD_URL=*) has_url=true ;; esac
  done
  local url_args=()
  if [[ "$has_url" != true ]]; then
    url_args=("MAESTRO_DOWNLOAD_URL=file://$work/maestro.zip")
  fi
  (cd "$work" && env "$@" "${url_args[@]}" bash "$TARGET") >"$work/out" 2>&1 || rc=$?
  echo "rc=$rc"
}

work_root="$(mktemp -d)"
trap 'rm -rf "$work_root"' EXIT

# --- verified archive installs and registers on GITHUB_PATH ------------------

work="$work_root/success"
digest="$(make_zip_fixture "$work")"
mkdir -p "$work/tools"
: >"$work/github-path"
out="$(run_target "$work" \
  MAESTRO_VERSION=2.13.0 \
  MAESTRO_SHA256="$digest" \
  MAESTRO_INSTALL_DIR="$work/tools" \
  GITHUB_PATH="$work/github-path")"
if [[ "$out" == "rc=0" ]] \
  && [[ -x "$work/tools/maestro/bin/maestro" ]] \
  && [[ -f "$work/tools/maestro/bin/maestro-analyze" ]] \
  && [[ "$(cat "$work/github-path")" == "$work/tools/maestro/bin" ]]; then
  report "a verified archive installs to maestro/bin and is appended to GITHUB_PATH" pass
else
  report "a verified archive installs to maestro/bin and is appended to GITHUB_PATH" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- corrupt checksum fails closed and installs nothing ----------------------

work="$work_root/corrupt"
make_zip_fixture "$work" >/dev/null
mkdir -p "$work/tools"
: >"$work/github-path"
out="$(run_target "$work" \
  MAESTRO_VERSION=2.13.0 \
  MAESTRO_SHA256=0000000000000000000000000000000000000000000000000000000000000000 \
  MAESTRO_INSTALL_DIR="$work/tools" \
  GITHUB_PATH="$work/github-path")"
if [[ "$out" == "rc=1" ]] \
  && grep -q "refusing to install" "$work/out" \
  && [[ ! -e "$work/tools/maestro" ]] \
  && [[ ! -s "$work/github-path" ]]; then
  report "a corrupt checksum fails with a clear message and installs nothing" pass
else
  report "a corrupt checksum fails with a clear message and installs nothing" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- a stale executable cannot mask an archive with a changed layout --------

work="$work_root/stale"
make_zip_fixture "$work" >/dev/null
mkdir -p "$work/tools/maestro/bin"
printf '#!/bin/sh\necho stale\n' >"$work/tools/maestro/bin/maestro"
chmod +x "$work/tools/maestro/bin/maestro"
: >"$work/github-path"
# Rebuild the archive WITHOUT the bin/maestro executable to simulate an
# upstream layout change (zip updates existing archives, so the stale zip
# must be deleted or the removed entry survives inside it).
rm -f "$work/src/maestro/bin/maestro"
rm -f "$work/maestro.zip"
(cd "$work/src" && zip -q -r "$work/maestro.zip" maestro)
digest="$(sha256sum "$work/maestro.zip" | cut -d' ' -f1)"
out="$(run_target "$work" \
  MAESTRO_VERSION=2.13.0 \
  MAESTRO_SHA256="$digest" \
  MAESTRO_INSTALL_DIR="$work/tools" \
  GITHUB_PATH="$work/github-path")"
if [[ "$out" == "rc=1" ]] \
  && grep -q "missing after unpacking" "$work/out" \
  && [[ ! -e "$work/tools/maestro/bin/maestro" ]]; then
  report "a stale executable cannot mask an archive with a changed layout" pass
else
  report "a stale executable cannot mask an archive with a changed layout" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- failed download fails cleanly --------------------------------------------

work="$work_root/bad-url"
mkdir -p "$work/tools"
out="$(run_target "$work" \
  MAESTRO_VERSION=2.13.0 \
  MAESTRO_SHA256=ccc536679ed35e3a84b7e9e5c364f2371204c291fb331fec8c00e3e496dda5ff \
  MAESTRO_DOWNLOAD_URL="file://$work/does-not-exist.zip" \
  MAESTRO_INSTALL_DIR="$work/tools")"
if [[ "$out" == "rc=1" ]] && grep -q "download failed" "$work/out"; then
  report "a failed download reports the URL and exits non-zero" pass
else
  report "a failed download reports the URL and exits non-zero" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- missing required env fails naming the variable ---------------------------

work="$work_root/missing-version"
make_zip_fixture "$work" >/dev/null
out="$(run_target "$work" MAESTRO_SHA256="$(sha256sum "$work/maestro.zip" | cut -d' ' -f1)" MAESTRO_INSTALL_DIR="$work/tools")"
if [[ "$out" == "rc=1" ]] && grep -q "MAESTRO_VERSION" "$work/out"; then
  report "a missing MAESTRO_VERSION fails naming the variable" pass
else
  report "a missing MAESTRO_VERSION fails naming the variable" fail
  sed -n '1,20p' "$work/out" >&2
fi

work="$work_root/missing-sha"
make_zip_fixture "$work" >/dev/null
out="$(run_target "$work" MAESTRO_VERSION=2.13.0 MAESTRO_INSTALL_DIR="$work/tools")"
if [[ "$out" == "rc=1" ]] && grep -q "MAESTRO_SHA256" "$work/out"; then
  report "a missing MAESTRO_SHA256 fails naming the variable" pass
else
  report "a missing MAESTRO_SHA256 fails naming the variable" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- malformed version or digest is a usage error -----------------------------

work="$work_root/malformed-version"
make_zip_fixture "$work" >/dev/null
out="$(run_target "$work" \
  MAESTRO_VERSION="2.13.0 bad" \
  MAESTRO_SHA256=ccc536679ed35e3a84b7e9e5c364f2371204c291fb331fec8c00e3e496dda5ff \
  MAESTRO_INSTALL_DIR="$work/tools")"
if [[ "$out" == "rc=2" ]] && grep -q "bare release tag" "$work/out"; then
  report "a malformed MAESTRO_VERSION fails with a usage error" pass
else
  report "a malformed MAESTRO_VERSION fails with a usage error" fail
  sed -n '1,20p' "$work/out" >&2
fi

work="$work_root/malformed-sha"
make_zip_fixture "$work" >/dev/null
out="$(run_target "$work" MAESTRO_VERSION=2.13.0 MAESTRO_SHA256=tooshort MAESTRO_INSTALL_DIR="$work/tools")"
if [[ "$out" == "rc=2" ]] && grep -q "64-hex-char" "$work/out"; then
  report "a malformed MAESTRO_SHA256 fails with a usage error" pass
else
  report "a malformed MAESTRO_SHA256 fails with a usage error" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- no GITHUB_PATH: prints the bin directory instead -------------------------

work="$work_root/local-no-path"
digest="$(make_zip_fixture "$work")"
mkdir -p "$work/tools"
out="$(run_target "$work" \
  MAESTRO_VERSION=2.13.0 \
  MAESTRO_SHA256="$digest" \
  MAESTRO_INSTALL_DIR="$work/tools" \
  GITHUB_PATH=)"
if [[ "$out" == "rc=0" ]] \
  && grep -q "GITHUB_PATH not set (local run)" "$work/out" \
  && grep -q "$work/tools/maestro/bin" "$work/out"; then
  report "without GITHUB_PATH the bin directory is printed for local use" pass
else
  report "without GITHUB_PATH the bin directory is printed for local use" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- any argument is a usage error --------------------------------------------

work="$work_root/extra-arg"
digest="$(make_zip_fixture "$work")"
rc=0
(cd "$work" && env MAESTRO_VERSION=2.13.0 MAESTRO_SHA256="$digest" MAESTRO_INSTALL_DIR="$work/tools" \
  bash "$TARGET" unexpected-arg) >"$work/out" 2>&1 || rc=$?
out="rc=$rc"
if [[ "$out" == "rc=2" ]] && grep -q "usage:" "$work/out"; then
  report "unexpected arguments fail with a usage error" pass
else
  report "unexpected arguments fail with a usage error" fail
  sed -n '1,20p' "$work/out" >&2
fi

echo ""
echo "install-maestro tests: $PASS passed, $FAIL failed"
if [[ "$FAIL" -gt 0 ]]; then
  exit 1
fi
