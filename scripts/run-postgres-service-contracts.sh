#!/usr/bin/env bash
set -euo pipefail

if [[ ! ${LIT_LEDGER_TEST_POSTGRES_DSN:-} =~ [^[:space:]] ]]; then
    echo 'Set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable PostgreSQL database named lit_ledger_test.' >&2
    exit 1
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
exec go test -tags fts5 ./internal/services -run '^Test.*ServiceDBContract$' -count=1
