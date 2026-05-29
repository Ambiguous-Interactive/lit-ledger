#!/usr/bin/env bash
set -euo pipefail

git ls-files -z -- '*.go' \
    ':(exclude)vendor/**' \
    ':(exclude)node_modules/**' \
    ':(exclude)web/node_modules/**' |
    while IFS= read -r -d '' file; do
        dir="$(dirname "$file")"
        if [[ "$dir" == "." ]]; then
            printf '.\n'
        else
            printf './%s\n' "$dir"
        fi
    done |
    LC_ALL=C sort -u
