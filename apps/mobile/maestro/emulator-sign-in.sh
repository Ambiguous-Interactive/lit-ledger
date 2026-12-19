#!/usr/bin/env bash
# Installs the preview APK on a booted emulator and runs the sign-in and
# catalog flows against the stack in docker/docker-compose.oidc-test.yml,
# which listens on the host's loopback ports 8080 (server) and 9000 (test
# issuer).
#
#   emulator-sign-in.sh <apk> <output dir>
#
# The Mobile E2E workflow runs it inside reactivecircus/android-emulator-runner.
set -euo pipefail

apk=${1:?usage: emulator-sign-in.sh <apk> <output dir>}
out=${2:?usage: emulator-sign-in.sh <apk> <output dir>}
maestro_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
apk="$(cd "$(dirname "$apk")" && pwd)/$(basename "$apk")"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

# shellcheck disable=SC2317,SC2329
collect_diagnostics() {
  adb exec-out screencap -p >"$out/final-screen.png" || true
  adb logcat -d >"$out/logcat.txt" 2>&1 || true
}
trap collect_diagnostics EXIT

summary() {
  echo "$1"
  if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
    echo "$1" >>"$GITHUB_STEP_SUMMARY"
  fi
}

summary "Emulator uptime when the script started: $(adb shell cat /proc/uptime | cut -d' ' -f1)s"

# adbd restarts as root on Google APIs images, so wait for it before the
# steps that need root. Play Store images refuse, and the root-only step
# below is then skipped.
adb root || true
adb wait-for-device
until [ "$(adb shell getprop sys.boot_completed | tr -d '\r')" = "1" ]; do
  sleep 1
done

# A freshly booted emulator can be slow enough to raise "isn't responding"
# dialogs, which would cover the app. Hide them.
adb shell settings put global hide_error_dialogs 1

# Chrome serves the app's auth session. Its first-run screens would cover the
# issuer's page, so turn them off. Chrome reads the flags from the first file
# when it is the debug app and from the second when the device is rooted.
chrome_flags="chrome --disable-fre --no-default-browser-check --no-first-run"
adb shell "echo '$chrome_flags' > /data/local/tmp/chrome-command-line && chmod 644 /data/local/tmp/chrome-command-line"
adb shell "echo '$chrome_flags' > /data/local/chrome-command-line && chmod 644 /data/local/chrome-command-line" || true
adb shell am set-debug-app --persistent com.android.chrome
adb shell pm grant com.android.chrome android.permission.POST_NOTIFICATIONS || true
adb shell am force-stop com.android.chrome
summary "Chrome on the emulator: $(adb shell dumpsys package com.android.chrome | grep -m1 versionName | tr -d '\r' | xargs)"

adb install -r "$apk"
adb reverse tcp:8080 tcp:8080
adb reverse tcp:9000 tcp:9000

started=$(date +%s)
(
  cd "$out"
  maestro test --format junit --output "$out/maestro-report-sign-in.xml" \
    --test-output-dir "$out/maestro" --debug-output "$out/maestro-debug" \
    "$maestro_dir/sign-in.yaml"
  maestro test --format junit --output "$out/maestro-report-catalog.xml" \
    --test-output-dir "$out/maestro" --debug-output "$out/maestro-debug" \
    "$maestro_dir/catalog.yaml"
  maestro test --format junit --output "$out/maestro-report-book-detail.xml" \
    --test-output-dir "$out/maestro" --debug-output "$out/maestro-debug" \
    "$maestro_dir/book-detail.yaml"
  # Settings runs last: its flow must not delete the account the other
  # captures signed in with, and any later flow needs that session.
  maestro test --format junit --output "$out/maestro-report-settings.xml" \
    --test-output-dir "$out/maestro" --debug-output "$out/maestro-debug" \
    "$maestro_dir/settings.yaml"
)
summary "Maestro sign-in and catalog flows: $(($(date +%s) - started))s"
