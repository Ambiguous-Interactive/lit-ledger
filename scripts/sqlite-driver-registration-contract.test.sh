#!/usr/bin/env bash
set -euo pipefail

readonly ALLOWED_REGISTRATION_FILE="internal/db/db.go"

matches_raw="$(git grep -lE '_[[:space:]]*"modernc.org/sqlite"' -- '*.go' || true)"
found_allowed=false
disallowed_files=()

while IFS= read -r match; do
    [[ -z "$match" ]] && continue
    if [[ "$match" == "$ALLOWED_REGISTRATION_FILE" ]]; then
        found_allowed=true
        continue
    fi
    disallowed_files+=("$match")
done <<< "$matches_raw"

if [[ "$found_allowed" != true ]]; then
    echo "FAIL: missing centralized SQLite driver registration in $ALLOWED_REGISTRATION_FILE" >&2
    exit 1
fi

if [[ ${#disallowed_files[@]} -gt 0 ]]; then
    echo "FAIL: modernc.org/sqlite must only be imported by $ALLOWED_REGISTRATION_FILE" >&2
    printf '  %s\n' "${disallowed_files[@]}" >&2
    exit 1
fi

echo "sqlite driver registration contract passed"
