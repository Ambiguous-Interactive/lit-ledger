#!/usr/bin/env bash
set -euo pipefail

# assemble-docs-site.sh — build the static docs site artifact.
#
# This script is the single source of truth for BOTH consumers of the
# artifact:
#   - the required `Site Link Check` job in .github/workflows/ci.yml
#     (C6), which crawls the artifact before a change can merge, and
#   - the `Pages site` workflow (.github/workflows/pages.yml), which
#     uploads the same layout as the deploy artifact.
#
# The site links relatively (project Pages serve under a subpath), so the
# artifact is exactly the site tree plus the API spec at the path api.html
# references — nothing is rewritten, bundled or pruned here.
#
# Usage:
#   bash scripts/assemble-docs-site.sh [dest-dir]    # dest defaults to _site
#
# Reads site/ and docs/openapi.yaml relative to the current directory, so
# run it from a repository checkout root, exactly as both workflows do.

if [[ $# -gt 1 ]]; then
    echo "assemble-docs-site: expected at most one argument (dest dir), got $*" >&2
    exit 2
fi

dest="${1:-_site}"

if [[ ! -d site ]]; then
    echo "assemble-docs-site: site/ not found under $(pwd); run from the repository root" >&2
    exit 1
fi
if [[ ! -f docs/openapi.yaml ]]; then
    echo "assemble-docs-site: docs/openapi.yaml not found under $(pwd); run from the repository root" >&2
    exit 1
fi

mkdir -p "$dest/api"
cp -r site/. "$dest/"
cp docs/openapi.yaml "$dest/api/openapi.yaml"
