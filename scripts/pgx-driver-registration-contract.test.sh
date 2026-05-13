#!/usr/bin/env bash
# Complementary Go-level enforcement: TestPgxDriverRegistrationCentralized
# in internal/api/driver_registration_contract_test.go
set -euo pipefail

readonly ALLOWED_REGISTRATION_FILE="internal/db/db.go"

# Catch any reference to the import path -- all import forms (blank, named,
# default, dot) trigger init() driver registration. Exclude the Go AST
# contract test itself, which contains the path string in a comparison literal.
# (The Go AST test needs no exclusion because parser.ImportsOnly only inspects
# import specs, not string literals in expressions.)
matches_raw="$(git grep -lF '"github.com/jackc/pgx/v5/stdlib"' -- '*.go' \
  ':!*driver_registration_contract*' || true)"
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
    echo "FAIL: missing centralized pgx driver registration in $ALLOWED_REGISTRATION_FILE" >&2
    exit 1
fi

if [[ ${#disallowed_files[@]} -gt 0 ]]; then
    echo "FAIL: github.com/jackc/pgx/v5/stdlib must only be imported by $ALLOWED_REGISTRATION_FILE" >&2
    printf '  %s\n' "${disallowed_files[@]}" >&2
    exit 1
fi

echo "pgx driver registration contract passed"
