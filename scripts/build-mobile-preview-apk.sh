#!/usr/bin/env bash
set -euo pipefail

# build-mobile-preview-apk.sh — build the x86_64 release APK with timing
# and disk telemetry, then reclaim the runner's disk.
#
# Extracted from the `Build the x86_64 preview APK` step of the
# `android-emulator-sign-in` job in .github/workflows/mobile-e2e.yml so
# the build/telemetry/cleanup sequence lives in a runnable, testable
# script instead of inline workflow YAML.
#
# Usage (from the repository root, exactly as the workflow does):
#   bash scripts/build-mobile-preview-apk.sh
#
# Inputs travel via env — never as interpolated run-line text:
#   APK_DIR    (required) directory that receives app-release.apk; the
#              workflow's job env sets it to mobile-e2e-apk
#   APP_DIR    mobile workspace holding android/ (default: apps/mobile)
#   GITHUB_STEP_SUMMARY  when set, telemetry lines are appended there as
#              well as stdout; when unset (local runs) stdout only
#
# Behavior: times the Gradle build, copies the release APK into
# $APK_DIR, records "x86_64 APK build: <seconds>s, <bytes> bytes",
# removes $APP_DIR/android and ~/.gradle (the Gradle build, the stack's
# images and the emulator do not fit on the runner's disk together; the
# Android SDK and the tool cache stay), and records the free space left
# on /.
#
# Exit codes: 2 usage error (unexpected arguments); 1 missing APK_DIR,
# missing Gradle wrapper, or failed Gradle build (the Gradle exit code
# propagates).

if [[ $# -gt 0 ]]; then
    echo "build-mobile-preview-apk: usage: $0 (inputs travel via env: APK_DIR, APP_DIR)" >&2
    exit 2
fi

if [[ -z "${APK_DIR:-}" ]]; then
    echo "build-mobile-preview-apk: APK_DIR must name the directory that receives app-release.apk" >&2
    exit 1
fi

app_dir="${APP_DIR:-apps/mobile}"
android_dir="$app_dir/android"
apk_source="$android_dir/app/build/outputs/apk/release/app-release.apk"

# The cleanup at the end removes $android_dir; an APK_DIR inside it would
# lose the copied APK. Fail before the build instead of deleting the output.
apk_abs="$(readlink -m "$APK_DIR")"
android_abs="$(readlink -m "$android_dir")"
if [[ "$apk_abs" == "$android_abs" || "$apk_abs" == "$android_abs"/* ]]; then
    echo "build-mobile-preview-apk: APK_DIR ($APK_DIR) is inside $android_dir, which this script removes after the build; point APK_DIR outside it (the workflow uses a runner temp directory)" >&2
    exit 1
fi

if [[ ! -x "$android_dir/gradlew" ]]; then
    echo "build-mobile-preview-apk: $android_dir/gradlew not found or not executable; run 'npx expo prebuild --platform android --no-install' in $app_dir first" >&2
    exit 1
fi

started="$(date +%s)"
(cd "$android_dir" && ./gradlew :app:assembleRelease --no-daemon -PreactNativeArchitectures=x86_64)
mkdir -p "$APK_DIR"
cp "$apk_source" "$APK_DIR/"

build_line="x86_64 APK build: $(($(date +%s) - started))s, $(stat -c %s "$APK_DIR/app-release.apk") bytes"
if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
    printf '%s\n' "$build_line" | tee -a "$GITHUB_STEP_SUMMARY"
else
    printf '%s\n' "$build_line"
fi

rm -rf -- "$android_dir"
if [[ -n "${HOME:-}" ]]; then
    rm -rf -- "$HOME/.gradle"
fi

free_disk_line="Free disk after the build: $(df -h --output=avail / | tail -1 | xargs)"
if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
    printf '%s\n' "$free_disk_line" | tee -a "$GITHUB_STEP_SUMMARY"
else
    printf '%s\n' "$free_disk_line"
fi
