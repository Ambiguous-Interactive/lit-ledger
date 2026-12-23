#!/usr/bin/env bash
# scripts/build-mobile-preview-apk.test.sh
# Behavioral tests for build-mobile-preview-apk.sh — the extracted
# `Build the x86_64 preview APK` step from the mobile-e2e.yml
# android-emulator-sign-in job. A fake gradlew on the fixture's
# apps/mobile/android produces a plausible APK; each case runs in a
# mktemp -d sandbox with HOME pointed inside it so the disk-reclaim
# step can never touch the developer's real ~/.gradle. Asserts the
# telemetry lines (seconds + bytes), the APK landing in APK_DIR, the
# android/ and ~/.gradle cleanup, the local (no GITHUB_STEP_SUMMARY)
# stdout fallback, and that a failing Gradle build propagates non-zero.
# Mirrors the *.test.sh pattern used by scripts/assemble-docs-site.test.sh
# (PASS/FAIL counters, `report` helper, mktemp -d, cleanup on exit,
# exit 1 on any failure).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET="$SCRIPT_DIR/build-mobile-preview-apk.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  case "$result" in
    pass) echo "PASS: $name"; PASS=$((PASS + 1)) ;;
    fail) echo "FAIL: $name"; FAIL=$((FAIL + 1)) ;;
  esac
}

# write_fixture <work>: the prebuilt android project the fake gradlew
# expects, plus a disposable HOME holding the ~/.gradle cache the
# script must reclaim after a successful build.
write_fixture() {
  local work="$1"
  mkdir -p "$work/apps/mobile/android" "$work/home/.gradle/cache"
  cat >"$work/apps/mobile/android/gradlew" <<'EOF'
#!/usr/bin/env bash
# Fake Gradle wrapper: fails fast when FAKE_GRADLEW_FAIL is set,
# otherwise lays down a plausible APK where the real build would.
set -euo pipefail
if [[ -n "${FAKE_GRADLEW_FAIL:-}" ]]; then
  echo "fake gradlew: simulated build failure" >&2
  exit "${FAKE_GRADLEW_FAIL}"
fi
mkdir -p app/build/outputs/apk/release
printf 'fake-apk-payload\n' > app/build/outputs/apk/release/app-release.apk
EOF
  chmod +x "$work/apps/mobile/android/gradlew"
}

# run_target <work> [KEY=VALUE ...]: runs the script from the fixture
# workdir with a sandboxed HOME plus the given env, prints "rc=<n>".
run_target() {
  local work="$1"
  shift
  local rc=0
  (cd "$work" && env HOME="$work/home" "$@" bash "$TARGET") >"$work/out" 2>&1 || rc=$?
  echo "rc=$rc"
}

work_root="$(mktemp -d)"
trap 'rm -rf "$work_root"' EXIT

# --- successful build: telemetry, APK placement, disk reclaim ---------------

work="$work_root/success"
write_fixture "$work"
out="$(run_target "$work" \
  APK_DIR="$work/apk" \
  GITHUB_STEP_SUMMARY="$work/summary.md")"
if [[ "$out" == "rc=0" ]] \
  && grep -Eq '^x86_64 APK build: [0-9]+s, [0-9]+ bytes$' "$work/summary.md" \
  && grep -Eq '^Free disk after the build: .+' "$work/summary.md" \
  && [[ "$(cat "$work/apk/app-release.apk")" == "fake-apk-payload" ]] \
  && [[ ! -e "$work/apps/mobile/android" ]] \
  && [[ ! -e "$work/home/.gradle" ]]; then
  report "a successful build copies the APK, logs secs+bytes, and reclaims disk" pass
else
  report "a successful build copies the APK, logs secs+bytes, and reclaims disk" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- telemetry lines land once each in the step summary ---------------------

work="$work_root/summary-count"
write_fixture "$work"
run_target "$work" \
  APK_DIR="$work/apk" \
  GITHUB_STEP_SUMMARY="$work/summary.md" >/dev/null
if [[ "$(grep -c 'x86_64 APK build:' "$work/summary.md")" == "1" ]] \
  && [[ "$(grep -c 'Free disk after the build:' "$work/summary.md")" == "1" ]]; then
  report "each telemetry line is appended to the step summary exactly once" pass
else
  report "each telemetry line is appended to the step summary exactly once" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- failing Gradle build propagates its exit code ---------------------------

work="$work_root/failing-build"
write_fixture "$work"
out="$(run_target "$work" \
  APK_DIR="$work/apk" \
  FAKE_GRADLEW_FAIL=7 \
  GITHUB_STEP_SUMMARY="$work/summary.md")"
if [[ "$out" == "rc=7" ]] \
  && [[ ! -e "$work/apk" ]] \
  && [[ ! -s "$work/summary.md" ]]; then
  report "a failing Gradle build propagates its exit code and installs nothing" pass
else
  report "a failing Gradle build propagates its exit code and installs nothing" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

# --- missing APK_DIR fails naming the variable -------------------------------

work="$work_root/no-apk-dir"
write_fixture "$work"
out="$(run_target "$work" APK_DIR=)"
if [[ "$out" == "rc=1" ]] && grep -q "APK_DIR" "$work/out"; then
  report "a missing APK_DIR fails naming the variable" pass
else
  report "a missing APK_DIR fails naming the variable" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- missing gradlew (prebuild not run) fails clearly ------------------------

work="$work_root/no-prebuild"
mkdir -p "$work/home/.gradle"
out="$(run_target "$work" APK_DIR="$work/apk")"
if [[ "$out" == "rc=1" ]] && grep -q "gradlew not found or not executable" "$work/out"; then
  report "a missing gradlew fails naming the prebuild remedy" pass
else
  report "a missing gradlew fails naming the prebuild remedy" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- no GITHUB_STEP_SUMMARY: telemetry goes to stdout only -------------------

work="$work_root/local-no-summary"
write_fixture "$work"
out="$(run_target "$work" APK_DIR="$work/apk" GITHUB_STEP_SUMMARY=)"
if [[ "$out" == "rc=0" ]] \
  && grep -Eq '^x86_64 APK build: [0-9]+s, [0-9]+ bytes$' "$work/out" \
  && grep -Eq '^Free disk after the build: .+' "$work/out"; then
  report "without GITHUB_STEP_SUMMARY the telemetry still prints to stdout" pass
else
  report "without GITHUB_STEP_SUMMARY the telemetry still prints to stdout" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- any argument is a usage error --------------------------------------------

work="$work_root/extra-arg"
write_fixture "$work"
rc=0
(cd "$work" && env HOME="$work/home" APK_DIR="$work/apk" bash "$TARGET" unexpected-arg) >"$work/out" 2>&1 || rc=$?
out="rc=$rc"
if [[ "$out" == "rc=2" ]] && grep -q "usage:" "$work/out"; then
  report "unexpected arguments fail with a usage error" pass
else
  report "unexpected arguments fail with a usage error" fail
  sed -n '1,20p' "$work/out" >&2
fi

# --- an APK_DIR inside the removed android tree fails before building -------

work="$work_root/apk-inside-android"
mkdir -p "$work/apps/mobile/android/gradle" "$work/apps/mobile/android/artifacts"
: >"$work/apps/mobile/android/gradlew"
chmod +x "$work/apps/mobile/android/gradlew"
out="$(run_target "$work" APK_DIR="apps/mobile/android/artifacts")"
if [[ "$out" == "rc=1" ]] && grep -q "is inside" "$work/out"; then
  report "an APK_DIR inside the removed android tree fails before building" pass
else
  report "an APK_DIR inside the removed android tree fails before building" fail
  sed -n '1,20p' "$work/out" >&2 || true
fi

echo ""
echo "build-mobile-preview-apk tests: $PASS passed, $FAIL failed"
if [[ "$FAIL" -gt 0 ]]; then
  exit 1
fi
