#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

cd "$REPO_ROOT"
mkdir -p "$REPO_ROOT/.cache/go-build"
export GOCACHE="${GOCACHE:-$REPO_ROOT/.cache/go-build}"

# Keep tags aligned with the project's backend test/lint entrypoints.
# internal/api compiles with SQLite FTS5-enabled code paths in this repo.
go test -tags fts5 ./internal/api -run '^TestRuntimeAPIDisallowsStdlibLogImport$' -count=1

echo "PASS: runtime API code avoids stdlib log package usage"
