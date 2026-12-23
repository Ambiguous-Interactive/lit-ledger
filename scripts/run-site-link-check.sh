#!/usr/bin/env bash
set -euo pipefail

# run-site-link-check.sh — serve a built docs site on localhost and crawl
# it with scripts/check_site_links.py.
#
# Extracted from the `Check site links` step of the `Site Link Check` job
# in .github/workflows/ci.yml so the serve-wait-crawl sequence lives in a
# runnable, testable script instead of inline workflow YAML. The server
# binds 127.0.0.1 only (never network-exposed) and the EXIT trap always
# kills it, so a failing crawl can never leak a background process into
# the job.
#
# Usage:
#   bash scripts/run-site-link-check.sh <site-dir> [port]   # port defaults to 8123
#
# Readiness waits up to 60 x 0.5s for /index.html before the crawl starts;
# a site whose index never answers (or a port already held by another
# server) fails the run instead of crawling whatever is listening there.
# SITE_LINK_READINESS_ATTEMPTS overrides the 60-attempt window (tests use
# it to keep failure paths fast). The checker resolves
# scripts/check_site_links.py relative to this script's location (the
# repository root), so the same invocation works from any working
# directory. Exit code is the checker's: 0 green, 1 when at least one link
# check failed or readiness never succeeded.

if [[ $# -lt 1 || $# -gt 2 ]]; then
    echo "run-site-link-check: usage: $0 <site-dir> [port]" >&2
    exit 2
fi

site_dir="${1:-}"
port="${2:-8123}"

if [[ ! "$port" =~ ^[0-9]+$ ]]; then
    echo "run-site-link-check: port must be numeric, got: $port" >&2
    exit 2
fi
if [[ ! -d "$site_dir" ]]; then
    echo "run-site-link-check: site directory not found: $site_dir" >&2
    exit 1
fi

# Absolutize against the caller's cwd before moving to the repository
# root, so a relative site-dir keeps meaning what the caller meant.
site_dir="$(cd "$site_dir" && pwd)"

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/.." && pwd)"
cd "$repo_root"

python3 -B -m http.server "$port" --bind 127.0.0.1 --directory "$site_dir" &
server_pid=$!
trap 'kill "$server_pid" 2>/dev/null || true' EXIT

ready=0
for _ in $(seq 1 "${SITE_LINK_READINESS_ATTEMPTS:-60}"); do
    # Guard against a port squatter: if another server holds the port, the
    # python server fails to bind and exits — and readiness could otherwise
    # succeed against the wrong listener. A dead server refuses the crawl.
    if ! kill -0 "$server_pid" 2>/dev/null; then
        echo "run-site-link-check: the local server exited before answering on 127.0.0.1:$port (port already in use?); refusing to crawl whatever is listening there" >&2
        exit 1
    fi
    if curl -sf "http://127.0.0.1:$port/index.html" >/dev/null; then
        ready=1
        break
    fi
    sleep 0.5
done
if [[ "$ready" -ne 1 ]]; then
    echo "run-site-link-check: $site_dir never answered on 127.0.0.1:$port within the readiness window; refusing to crawl whatever is listening there" >&2
    exit 1
fi

python3 -B scripts/check_site_links.py --base-url "http://127.0.0.1:$port"
