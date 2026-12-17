#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

tmp_files="$(mktemp)"
# shellcheck disable=SC2317,SC2329  # Invoked indirectly via trap below.
cleanup() {
  rm -f "$tmp_files"
}
trap cleanup EXIT

if ! git -C "$REPO_ROOT" ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' >"$tmp_files"; then
  echo "FAIL: unable to enumerate tracked Go files"
  exit 1
fi

if [[ ! -s "$tmp_files" ]]; then
  echo "PASS: no tracked Go files to check"
  exit 0
fi

if ! output="$(xargs -0 gofmt -l <"$tmp_files" 2>&1)"; then
  echo "$output"
  echo "FAIL: gofmt execution failed"
  exit 1
fi

if [[ -n "$output" ]]; then
  echo "FAIL: gofmt found unformatted tracked Go files"
  echo "$output"

  if [[ "${GITHUB_ACTIONS:-}" == "true" ]]; then
    while IFS= read -r file; do
      [[ -n "$file" ]] || continue
      echo "::error file=$file::File is not gofmt-formatted"
    done <<< "$output"
  fi

  echo "Run: git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w"
  exit 1
fi

echo "PASS: tracked Go files are gofmt-formatted"
