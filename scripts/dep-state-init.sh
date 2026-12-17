#!/usr/bin/env sh
set -eu

repo_root_default() {
  CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd
}

log() {
  printf '[dep-state-init] %s\n' "$*"
}

die() {
  printf '[dep-state-init] ERROR: %s\n' "$*" >&2
  exit 1
}

dir_has_entries() {
  dir="$1"
  [ -d "$dir" ] || return 1
  set -- "$dir"/.[!.]* "$dir"/..?* "$dir"/*
  for path in "$@"; do
    if [ -e "$path" ]; then
      return 0
    fi
  done
  return 1
}

resolve_ollama_bind_dir() {
  repo_root="$1"
  if [ -n "${SUPERVISOR_OLLAMA_DATA_HOST_PATH:-}" ]; then
    printf '%s\n' "$SUPERVISOR_OLLAMA_DATA_HOST_PATH"
    return 0
  fi
  if [ -n "${LIT_LEDGER_OLLAMA_BIND_DIR:-}" ]; then
    printf '%s\n' "$LIT_LEDGER_OLLAMA_BIND_DIR"
    return 0
  fi
  printf '%s\n' "$repo_root/.dev/state/ollama"
}

ollama_bind_target_state() {
  bind_dir="$1"
  if [ -L "$bind_dir" ]; then
    printf 'conflict-object\n'
    return 0
  fi
  if [ ! -e "$bind_dir" ]; then
    printf 'missing\n'
    return 0
  fi
  if [ ! -d "$bind_dir" ]; then
    printf 'conflict-object\n'
    return 0
  fi
  if dir_has_entries "$bind_dir"; then
    printf 'nonempty-dir\n'
    return 0
  fi
  printf 'empty-dir\n'
}

write_marker() {
  marker_path="$1"
  action="$2"
  source_path="$3"
  target_path="$4"
  timestamp="$(date -u '+%Y-%m-%dT%H:%M:%SZ' 2>/dev/null || printf '%s' unknown)"
  cat >"$marker_path" <<EOF
{"action":"$action","source":"$source_path","target":"$target_path","completedAt":"$timestamp"}
EOF
}

ensure_writable_dir() {
  dir="$1"
  label="$2"
  mkdir -p "$dir" || die "$label: unable to create $dir"
  probe="$dir/.lit-ledger-write-test.$$"
  if ! ( : >"$probe" ) 2>/dev/null; then
    die "$label: $dir is not writable by $(id -u 2>/dev/null || printf '%s' unknown):$(id -g 2>/dev/null || printf '%s' unknown)"
  fi
  rm -f "$probe" || die "$label: unable to clean up writability probe in $dir"
}

copy_dir_contents() {
  src="$1"
  dst="$2"
  mkdir -p "$dst" || return 1
  (cd "$src" && tar cf - .) | (cd "$dst" && tar xf -)
}

migrate_calibre() {
  repo_root="$1"
  legacy_dir="${LIT_LEDGER_CALIBRE_LEGACY_DIR:-$repo_root/data/calibre-libraries}"
  config_root="${LIT_LEDGER_CALIBRE_CONFIG_DIR:-$repo_root/data/calibre-config}"
  library_dir="$config_root/Calibre Library"
  marker_path="$config_root/.lit-ledger-calibre-migration.json"

  legacy_has_data=0
  new_has_data=0
  if dir_has_entries "$legacy_dir"; then
    legacy_has_data=1
  fi
  if dir_has_entries "$config_root"; then
    new_has_data=1
  fi
  log "Calibre migration state: legacy_dir=$legacy_dir legacy_has_data=$legacy_has_data config_root=$config_root new_has_data=$new_has_data library_dir=$library_dir"

  if [ -f "$marker_path" ]; then
    if [ "$legacy_has_data" -eq 1 ]; then
      die "Calibre migration marker exists, but legacy path $legacy_dir still contains data. Remediation: keep only the migrated $config_root tree or remove the stale legacy copy, then re-run startup."
    fi
    mkdir -p "$config_root"
    mkdir -p "$library_dir"
    ensure_writable_dir "$config_root" "Calibre config root"
    ensure_writable_dir "$library_dir" "Calibre default library dir"
    return 0
  fi

  if [ "$legacy_has_data" -eq 1 ] && [ "$new_has_data" -eq 1 ]; then
    die "Calibre migration is ambiguous: both $legacy_dir and $config_root contain data. Remediation: move or remove one side, then re-run startup."
  fi

  mkdir -p "$config_root" || die "unable to create $config_root"
  if [ "$legacy_has_data" -eq 1 ]; then
    if [ -e "$library_dir" ]; then
      die "Calibre migration cannot move into existing $library_dir. Remediation: remove or rename the target, then re-run startup."
    fi
    log "migrating Calibre data from $legacy_dir to $library_dir"
    mv "$legacy_dir" "$library_dir" || die "Calibre migration failed while moving $legacy_dir to $library_dir"
    write_marker "$marker_path" "calibre-config-cutover" "$legacy_dir" "$library_dir"
  else
    mkdir -p "$library_dir" || die "unable to create $library_dir"
  fi

  ensure_writable_dir "$config_root" "Calibre config root"
  ensure_writable_dir "$library_dir" "Calibre default library dir"
}

migrate_ollama_bind() {
  repo_root="$1"
  legacy_dir="${LIT_LEDGER_OLLAMA_LEGACY_DIR:-$repo_root/data/ollama}"
  bind_dir="$(resolve_ollama_bind_dir "$repo_root")"
  marker_path="$bind_dir/.lit-ledger-ollama-import.json"

  legacy_has_data=0
  target_state="missing"
  if dir_has_entries "$legacy_dir"; then
    legacy_has_data=1
  fi
  target_state="$(ollama_bind_target_state "$bind_dir")"
  log "Ollama bind migration state: legacy_dir=$legacy_dir legacy_has_data=$legacy_has_data bind_dir=$bind_dir target_state=$target_state"

  if [ -f "$marker_path" ]; then
    if [ "$legacy_has_data" -eq 1 ]; then
      die "Ollama bind-mode import marker exists, but legacy path $legacy_dir still contains data. Remediation: keep only the imported $bind_dir tree or remove the stale legacy copy, then re-run startup."
    fi
    ensure_writable_dir "$bind_dir" "Ollama bind data dir"
    return 0
  fi

  mkdir -p "$(dirname -- "$bind_dir")" || die "unable to create parent dir for $bind_dir"
  if [ "$legacy_has_data" -eq 1 ]; then
    case "$target_state" in
      empty-dir)
        rmdir "$bind_dir" || die "Ollama bind-mode import could not remove empty target directory path=$bind_dir. Remediation: repair permissions or remove the empty target, then re-run startup."
        ;;
      nonempty-dir)
        die "Ollama bind-mode import is ambiguous: both $legacy_dir and $bind_dir contain data. Remediation: keep only the preferred source, then re-run startup."
        ;;
      conflict-object)
        die "Ollama bind-mode import target conflicts with existing path=$bind_dir. Remediation: remove or rename the target, then re-run startup."
        ;;
    esac
    log "migrating Ollama bind data from $legacy_dir to $bind_dir"
    mv "$legacy_dir" "$bind_dir" || die "Ollama bind-mode import failed while moving $legacy_dir to $bind_dir"
    write_marker "$marker_path" "ollama-bind-import" "$legacy_dir" "$bind_dir"
  else
    if [ "$target_state" = "conflict-object" ]; then
      die "Ollama bind data dir target conflicts with existing path=$bind_dir. Remediation: remove or rename the target, then re-run startup."
    fi
    mkdir -p "$bind_dir" || die "unable to create $bind_dir"
  fi

  ensure_writable_dir "$bind_dir" "Ollama bind data dir"
}

migrate_ollama_volume() {
  repo_root="$1"
  legacy_dir="${LIT_LEDGER_OLLAMA_LEGACY_DIR:-$repo_root/data/ollama}"
  volume_dir="${LIT_LEDGER_OLLAMA_VOLUME_MOUNT:-}"
  marker_path=""

  [ -n "$volume_dir" ] || die "volume-mode Ollama import requires LIT_LEDGER_OLLAMA_VOLUME_MOUNT"
  marker_path="$volume_dir/.lit-ledger-ollama-import.json"

  legacy_has_data=0
  volume_has_data=0
  if dir_has_entries "$legacy_dir"; then
    legacy_has_data=1
  fi
  if dir_has_entries "$volume_dir"; then
    volume_has_data=1
  fi
  log "Ollama volume migration state: legacy_dir=$legacy_dir legacy_has_data=$legacy_has_data volume_dir=$volume_dir volume_has_data=$volume_has_data"

  if [ -f "$marker_path" ]; then
    if [ "$legacy_has_data" -eq 1 ]; then
      die "Ollama volume-mode import marker exists, but legacy path $legacy_dir still contains data. Remediation: keep only the imported $volume_dir tree or remove the stale legacy copy, then re-run startup."
    fi
    ensure_writable_dir "$volume_dir" "Ollama volume data dir"
    return 0
  fi

  if [ "$legacy_has_data" -eq 1 ] && [ "$volume_has_data" -eq 1 ]; then
    die "Ollama volume-mode import is ambiguous: both $legacy_dir and $volume_dir contain data. Remediation: remove the stale source or target copy, then re-run startup."
  fi

  mkdir -p "$volume_dir" || die "unable to create $volume_dir"
  if [ "$legacy_has_data" -eq 1 ]; then
    log "importing Ollama data from $legacy_dir into $volume_dir"
    copy_dir_contents "$legacy_dir" "$volume_dir" || die "Ollama volume-mode import failed while copying $legacy_dir into $volume_dir"
    write_marker "$marker_path" "ollama-volume-import" "$legacy_dir" "$volume_dir"
  fi

  ensure_writable_dir "$volume_dir" "Ollama volume data dir"
}

main() {
  repo_root="${LIT_LEDGER_REPO_ROOT:-$(repo_root_default)}"
  storage_mode="${SUPERVISOR_OLLAMA_STORAGE_MODE:-bind}"
  log "starting dep state init: repo_root=$repo_root storage_mode=$storage_mode uid=$(id -u 2>/dev/null || printf '%s' unknown) gid=$(id -g 2>/dev/null || printf '%s' unknown)"

  if [ -n "${SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH:-}" ]; then
    die "SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed; use SUPERVISOR_CALIBRE_CONFIG_HOST_PATH instead"
  fi

  case "$storage_mode" in
    bind|volume) ;;
    *)
      die "SUPERVISOR_OLLAMA_STORAGE_MODE=$storage_mode is invalid (allowed: bind, volume)"
      ;;
  esac

  migrate_calibre "$repo_root"
  case "$storage_mode" in
    bind) migrate_ollama_bind "$repo_root" ;;
    volume) migrate_ollama_volume "$repo_root" ;;
  esac
}

main "$@"
