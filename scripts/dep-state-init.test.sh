#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TARGET_SCRIPT="$SCRIPT_DIR/dep-state-init.sh"

PASS=0
FAIL=0

report() {
  local name="$1" result="$2"
  if [ "$result" = "pass" ]; then
    echo "PASS: $name"
    PASS=$((PASS + 1))
  else
    echo "FAIL: $name"
    FAIL=$((FAIL + 1))
  fi
}

run_script() {
  local repo_root="$1"
  shift
  env LIT_LEDGER_REPO_ROOT="$repo_root" "$@" /bin/sh "$TARGET_SCRIPT"
}

test_calibre_migrates_legacy_library() {
  local root out result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/data/calibre-libraries"
  printf 'db' >"$root/data/calibre-libraries/metadata.db"

  if out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"; then
    if [ -f "$root/data/calibre-config/Calibre Library/metadata.db" ] \
      && [ -f "$root/data/calibre-config/.lit-ledger-calibre-migration.json" ] \
      && [ ! -d "$root/data/calibre-libraries" ]; then
      result="pass"
    else
      echo "DEBUG(calibre migrate): output=$out"
      find "$root" -maxdepth 4 -print
    fi
  else
    echo "DEBUG(calibre migrate): script failed output=$out"
  fi
  rm -rf "$root"
  report "calibre_migrates_legacy_library" "$result"
}

test_calibre_refuses_ambiguous_migration() {
  local root out status result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/data/calibre-libraries" "$root/data/calibre-config"
  printf 'old' >"$root/data/calibre-libraries/metadata.db"
  printf 'new' >"$root/data/calibre-config/settings.db"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"Calibre migration is ambiguous"* ]]; then
    result="pass"
  else
    echo "DEBUG(calibre ambiguous): status=$status output=$out"
  fi
  rm -rf "$root"
  report "calibre_refuses_ambiguous_migration" "$result"
}

test_ollama_bind_moves_legacy_state() {
  local root out result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/data/ollama"
  printf 'model-cache' >"$root/data/ollama/cache.bin"

  if out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"; then
    if [ -f "$root/.dev/state/ollama/cache.bin" ] \
      && [ -f "$root/.dev/state/ollama/.lit-ledger-ollama-import.json" ] \
      && [ ! -d "$root/data/ollama" ]; then
      result="pass"
    else
      echo "DEBUG(ollama bind migrate): output=$out"
      find "$root" -maxdepth 5 -print
    fi
  else
    echo "DEBUG(ollama bind migrate): script failed output=$out"
  fi
  rm -rf "$root"
  report "ollama_bind_moves_legacy_state" "$result"
}

test_ollama_bind_moves_legacy_state_into_empty_target_dir() {
  local root out result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/data/ollama" "$root/.dev/state/ollama"
  printf 'model-cache' >"$root/data/ollama/cache.bin"

  if out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"; then
    if [ -f "$root/.dev/state/ollama/cache.bin" ] \
      && [ -f "$root/.dev/state/ollama/.lit-ledger-ollama-import.json" ] \
      && [ ! -d "$root/data/ollama" ]; then
      result="pass"
    else
      echo "DEBUG(ollama bind empty target migrate): output=$out"
      find "$root" -maxdepth 5 -print
    fi
  else
    echo "DEBUG(ollama bind empty target migrate): script failed output=$out"
  fi
  rm -rf "$root"
  report "ollama_bind_moves_legacy_state_into_empty_target_dir" "$result"
}

test_ollama_bind_moves_legacy_state_into_override_target() {
  local root out override_dir result="fail"
  root="$(mktemp -d)"
  override_dir="$root/override/ollama"
  mkdir -p "$root/data/ollama"
  printf 'model-cache' >"$root/data/ollama/cache.bin"

  if out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind SUPERVISOR_OLLAMA_DATA_HOST_PATH="$override_dir" 2>&1)"; then
    if [ -f "$override_dir/cache.bin" ] \
      && [ -f "$override_dir/.lit-ledger-ollama-import.json" ] \
      && [ ! -d "$root/data/ollama" ] \
      && [ ! -e "$root/.dev/state/ollama" ]; then
      result="pass"
    else
      echo "DEBUG(ollama bind override migrate): output=$out"
      find "$root" -maxdepth 5 -print
    fi
  else
    echo "DEBUG(ollama bind override migrate): script failed output=$out"
  fi
  rm -rf "$root"
  report "ollama_bind_moves_legacy_state_into_override_target" "$result"
}

test_ollama_volume_imports_legacy_state() {
  local root volume out result="fail"
  root="$(mktemp -d)"
  volume="$(mktemp -d)"
  mkdir -p "$root/data/ollama/models"
  printf 'blob' >"$root/data/ollama/models/model.bin"

  if out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=volume LIT_LEDGER_OLLAMA_VOLUME_MOUNT="$volume" 2>&1)"; then
    if [ -f "$volume/models/model.bin" ] \
      && [ -f "$volume/.lit-ledger-ollama-import.json" ] \
      && [ -f "$root/data/ollama/models/model.bin" ]; then
      result="pass"
    else
      echo "DEBUG(ollama volume import): output=$out"
      find "$root" -maxdepth 5 -print
      find "$volume" -maxdepth 5 -print
    fi
  else
    echo "DEBUG(ollama volume import): script failed output=$out"
  fi
  rm -rf "$root" "$volume"
  report "ollama_volume_imports_legacy_state" "$result"
}

test_ollama_bind_refuses_unwritable_target() {
  local root out status result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/.dev/state/ollama"
  chmod 0555 "$root/.dev/state/ollama"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"Ollama bind data dir"* ]]; then
    result="pass"
  else
    echo "DEBUG(ollama unwritable): status=$status output=$out"
  fi
  chmod 0755 "$root/.dev/state/ollama" || true
  rm -rf "$root"
  report "ollama_bind_refuses_unwritable_target" "$result"
}

test_ollama_bind_refuses_file_target() {
  local root out status result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/data/ollama" "$root/.dev/state"
  printf 'legacy-cache' >"$root/data/ollama/cache.bin"
  printf 'conflict\n' >"$root/.dev/state/ollama"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"Ollama bind-mode import target conflicts with existing path=$root/.dev/state/ollama"* ]]; then
    result="pass"
  else
    echo "DEBUG(ollama file target): status=$status output=$out"
  fi
  rm -rf "$root"
  report "ollama_bind_refuses_file_target" "$result"
}

test_ollama_bind_refuses_symlink_target() {
  local root out status result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/data/ollama" "$root/.dev/state" "$root/elsewhere"
  printf 'legacy-cache' >"$root/data/ollama/cache.bin"
  ln -s "$root/elsewhere" "$root/.dev/state/ollama"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"Ollama bind-mode import target conflicts with existing path=$root/.dev/state/ollama"* ]]; then
    result="pass"
  else
    echo "DEBUG(ollama symlink target): status=$status output=$out"
  fi
  rm -rf "$root"
  report "ollama_bind_refuses_symlink_target" "$result"
}

test_ollama_bind_refuses_symlink_target_without_legacy_state() {
  local root out status result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/.dev/state" "$root/elsewhere"
  ln -s "$root/elsewhere" "$root/.dev/state/ollama"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"Ollama bind data dir target conflicts with existing path=$root/.dev/state/ollama"* ]]; then
    result="pass"
  else
    echo "DEBUG(ollama symlink target no legacy): status=$status output=$out"
  fi
  rm -rf "$root"
  report "ollama_bind_refuses_symlink_target_without_legacy_state" "$result"
}

test_calibre_refuses_unwritable_default_library_dir() {
  local root out status result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/data/calibre-config/Calibre Library"
  chmod 0555 "$root/data/calibre-config/Calibre Library"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] \
    && [[ "$out" == *"Calibre default library dir"* ]] \
    && [[ "$out" == *"is not writable by"* ]]; then
    result="pass"
  else
    echo "DEBUG(calibre unwritable library): status=$status output=$out"
  fi
  chmod 0755 "$root/data/calibre-config/Calibre Library" || true
  rm -rf "$root"
  report "calibre_refuses_unwritable_default_library_dir" "$result"
}

test_calibre_marker_refuses_repopulated_legacy_dir() {
  local root out status result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/data/calibre-config" "$root/data/calibre-libraries"
  printf '{}\n' >"$root/data/calibre-config/.lit-ledger-calibre-migration.json"
  printf 'old' >"$root/data/calibre-libraries/metadata.db"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"Calibre migration marker exists"* ]]; then
    result="pass"
  else
    echo "DEBUG(calibre marker stale legacy): status=$status output=$out"
  fi
  rm -rf "$root"
  report "calibre_marker_refuses_repopulated_legacy_dir" "$result"
}

test_ollama_bind_marker_refuses_repopulated_legacy_dir() {
  local root out status result="fail"
  root="$(mktemp -d)"
  mkdir -p "$root/.dev/state/ollama" "$root/data/ollama"
  printf '{}\n' >"$root/.dev/state/ollama/.lit-ledger-ollama-import.json"
  printf 'old' >"$root/data/ollama/cache.bin"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"Ollama bind-mode import marker exists"* ]]; then
    result="pass"
  else
    echo "DEBUG(ollama marker stale legacy): status=$status output=$out"
  fi
  rm -rf "$root"
  report "ollama_bind_marker_refuses_repopulated_legacy_dir" "$result"
}

test_ollama_volume_marker_refuses_repopulated_legacy_dir() {
  local root volume out status result="fail"
  root="$(mktemp -d)"
  volume="$(mktemp -d)"
  mkdir -p "$root/data/ollama" "$volume"
  printf '{}\n' >"$volume/.lit-ledger-ollama-import.json"
  printf 'old' >"$root/data/ollama/cache.bin"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=volume LIT_LEDGER_OLLAMA_VOLUME_MOUNT="$volume" 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"Ollama volume-mode import marker exists"* ]]; then
    result="pass"
  else
    echo "DEBUG(ollama volume marker stale legacy): status=$status output=$out"
  fi
  rm -rf "$root" "$volume"
  report "ollama_volume_marker_refuses_repopulated_legacy_dir" "$result"
}

test_removed_calibre_env_is_rejected() {
  local root out status result="fail"
  root="$(mktemp -d)"

  set +e
  out="$(run_script "$root" SUPERVISOR_OLLAMA_STORAGE_MODE=bind SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH=/tmp/legacy 2>&1)"
  status=$?
  set -e

  if [ "$status" -ne 0 ] && [[ "$out" == *"SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed"* ]]; then
    result="pass"
  else
    echo "DEBUG(removed calibre env): status=$status output=$out"
  fi
  rm -rf "$root"
  report "removed_calibre_env_is_rejected" "$result"
}

test_calibre_migrates_legacy_library
test_calibre_refuses_ambiguous_migration
test_ollama_bind_moves_legacy_state
test_ollama_bind_moves_legacy_state_into_empty_target_dir
test_ollama_bind_moves_legacy_state_into_override_target
test_ollama_volume_imports_legacy_state
test_ollama_bind_refuses_unwritable_target
test_ollama_bind_refuses_file_target
test_ollama_bind_refuses_symlink_target
test_ollama_bind_refuses_symlink_target_without_legacy_state
test_calibre_refuses_unwritable_default_library_dir
test_calibre_marker_refuses_repopulated_legacy_dir
test_ollama_bind_marker_refuses_repopulated_legacy_dir
test_ollama_volume_marker_refuses_repopulated_legacy_dir
test_removed_calibre_env_is_rejected

echo
echo "Passed: $PASS"
echo "Failed: $FAIL"

if [ "$FAIL" -ne 0 ]; then
  exit 1
fi
