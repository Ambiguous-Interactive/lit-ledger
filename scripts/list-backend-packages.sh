#!/usr/bin/env bash
set -euo pipefail

# On Windows (CI run 46822497418), services took 312s alongside api. The
# second shard finished in 206s. Give services a runner to itself and keep
# new packages in the second shard until hosted timings warrant a rebalance.
shard="${1:-1/1}"
case "$shard" in
    1/1|1/2|2/2) ;;
    *) printf 'Unknown backend test shard: %s\n' "$shard" >&2; exit 2 ;;
esac

git ls-files -z -- '*.go' \
    ':(exclude)vendor/**' \
    ':(exclude)node_modules/**' \
    ':(exclude)web/node_modules/**' |
    while IFS= read -r -d '' file; do
        case "$file" in
            */*) dir="./${file%/*}" ;;
            *) dir=. ;;
        esac
        case "$dir" in
            ./internal/services) group=1/2 ;;
            *) group=2/2 ;;
        esac
        if [[ "$shard" == 1/1 || "$shard" == "$group" ]]; then
            printf '%s\n' "$dir"
        fi
    done |
    LC_ALL=C sort -u
