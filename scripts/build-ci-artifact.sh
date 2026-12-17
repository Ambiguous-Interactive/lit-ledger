#!/usr/bin/env bash
set -euo pipefail

mkdir -p bin
out="bin/lit-ledger-${GOOS}-${GOARCH}"
if [[ "$GOOS" == windows ]]; then
    out="${out}.exe"
fi

echo "building ${out}"
go build -tags fts5 -o "$out" ./cmd/server
if [[ ! -f "$out" ]]; then
    echo "::error::expected build output missing: ${out}" >&2
    exit 1
fi
python3 scripts/verify-frontend-dist.py web/dist "$out"

if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
    printf 'artifact_path=%s\n' "$out" >> "$GITHUB_OUTPUT"
fi
