#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
GO_MOD="$REPO_ROOT/go.mod"
DOCKERFILE="$REPO_ROOT/docker/Dockerfile"
SUPERVISOR_DOCKERFILE="$REPO_ROOT/docker/Dockerfile.supervisor"
OIDC_TEST_ISSUER_DOCKERFILE="$REPO_ROOT/docker/Dockerfile.oidc-test-issuer"
DEVCONTAINER_DOCKERFILE="$REPO_ROOT/.devcontainer/Dockerfile"

fail() {
  echo "FAIL: $1"
  exit 1
}

go_version="$(awk '/^go[[:space:]]+/ {print $2; exit}' "$GO_MOD")"
if [[ -z "$go_version" ]]; then
  fail "missing go directive in $GO_MOD"
fi

# Go tooling may emit canonical 1.N.0 while hand-edited files often use 1.N.
# Accept both, but reject non-zero patch directives (for example 1.24.5).
if [[ ! "$go_version" =~ ^1\.[0-9]+(\.0)?$ ]]; then
  fail "go directive must be 1.N or 1.N.0 (non-zero patch versions are not allowed); found: $go_version"
fi

toolchain_version="$(awk '/^toolchain[[:space:]]+/ {print $2; exit}' "$GO_MOD")"
if [[ -z "$toolchain_version" ]]; then
  fail "go.mod must pin a toolchain directive so CI, govulncheck, and Docker builds use the same patched stdlib"
fi
if [[ ! "$toolchain_version" =~ ^go1\.[0-9]+\.[0-9]+$ ]]; then
  fail "toolchain directive must pin a patch-level Go release like go1.N.P so stdlib vulnerability fixes are explicit; found: $toolchain_version"
fi

toolchain_go_version="${toolchain_version#go}"
toolchain_major_minor="${toolchain_go_version%.*}"

escape_ere() {
  printf '%s' "$1" | sed -e 's/[][\\.^$*+?{}()|]/\\&/g'
}

toolchain_go_version_ere="$(escape_ere "$toolchain_go_version")"
toolchain_major_minor_ere="$(escape_ere "$toolchain_major_minor")"

pin_checks=(
  "$DOCKERFILE|^FROM golang:${toolchain_go_version_ere}-alpine AS backend-builder$|docker/Dockerfile backend builder must match go.mod toolchain"
  "$SUPERVISOR_DOCKERFILE|^FROM golang:${toolchain_go_version_ere}-alpine AS builder$|docker/Dockerfile.supervisor builder must match go.mod toolchain"
  "$OIDC_TEST_ISSUER_DOCKERFILE|^FROM golang:${toolchain_go_version_ere}-alpine AS builder$|docker/Dockerfile.oidc-test-issuer builder must match go.mod toolchain"
  "$DEVCONTAINER_DOCKERFILE|^FROM mcr\\.microsoft\\.com/devcontainers/go:[0-9]+(\\.[0-9]+){0,2}-${toolchain_major_minor_ere}-bookworm$|devcontainer Go base image must match go.mod toolchain major.minor"
)

for check in "${pin_checks[@]}"; do
  IFS='|' read -r file pattern description <<< "$check"
  if [[ ! -f "$file" ]]; then
    fail "$description; file missing: $file"
  fi
  if ! grep -Eq "$pattern" "$file"; then
    fail "$description; expected pattern '$pattern' in $file"
  fi
done

# The SQLite driver documents an exact libc pairing. Read the selected driver's
# manifest so a coordinated upgrade can pass without editing the check.
cd "$REPO_ROOT"
export GOWORK=off
sqlite_mod="$(go list -m -mod=readonly -f '{{.GoMod}}' modernc.org/sqlite)"
if [[ -z "$sqlite_mod" ]]; then
  fail "could not locate the selected modernc.org/sqlite module manifest"
fi
required_libc="$(go mod edit -json "$sqlite_mod" | node --input-type=module -e '
  import { readFileSync } from "node:fs";
  const { Require } = JSON.parse(readFileSync(0, "utf8"));
  const libc = Require?.find(({ Path }) => Path === "modernc.org/libc");
  if (!libc?.Version) process.exit(1);
  console.log(libc.Version);
')" ||
  fail "could not read the SQLite driver's modernc.org/libc requirement"
# List all modules so Go resolves the graph before reporting the selected libc.
selected_libc="$(go list -m -mod=readonly -f '{{if eq .Path "modernc.org/libc"}}{{with or .Replace .}}{{.Path}}{{if .Version}}@{{.Version}}{{end}}{{end}}{{end}}' all)" ||
  fail "could not resolve the Go module graph for the SQLite/libc pairing check"
if [[ "$selected_libc" != "modernc.org/libc@$required_libc" ]]; then
  fail "modernc.org/sqlite requires modernc.org/libc@$required_libc, but the build selects ${selected_libc:-no libc module}"
fi

echo "PASS: Go toolchain, runtime image pins, and SQLite/libc pairing are valid"
