#!/usr/bin/env bash
set -euo pipefail

# install-govulncheck.sh — install the SHA-pinned govulncheck binary,
# skipping the recompile when the job cache already restored it.
#
# Extracted from the `Install govulncheck` step of the vulncheck-backend
# job in .github/workflows/ci.yml so the install lives in a runnable,
# testable script instead of inline workflow YAML (#23), following the
# scripts/ensure-go-lint-tool.sh argv-pin convention.
#
# The SHA IS the security contract: the pin is the immutable commit SHA
# underlying the v1.10.0 tag of github.com/golang/vuln, so a moved tag
# (or a hostile module-proxy cache re-aliasing the tag) cannot swap the
# binary out from under CI. The job's actions/cache key embeds the same
# SHA, so a bump invalidates the cache, and the command -v guard below
# skips the recompile only for the same pinned build. The Go module
# checksum DB (sum.golang.org) is the secondary backstop. Bump
# intentionally + reproducibly via PR after re-resolving the new tag's
# underlying commit (gh api repos/golang/vuln/git/refs/tags/<tag>).
#
# Usage:
#   bash scripts/install-govulncheck.sh golang.org/x/vuln/cmd/govulncheck@<40-hex commit SHA>
#
# Exit codes: 2 usage error (unexpected arguments, non-package spec, or a
# pin that is not a 40-hex commit SHA — tags and versions are refused so
# the SHA contract cannot silently erode); 1 missing spec argument, a
# failed `go install`, or a missing binary after a claimed install.

if [[ $# -ne 1 ]]; then
    echo "install-govulncheck: usage: $0 golang.org/x/vuln/cmd/govulncheck@<40-hex commit SHA>" >&2
    exit 2
fi
spec="$1"
case "$spec" in
    *@*@* | @*)
        echo "install-govulncheck: expected package@pin, got: $spec" >&2
        exit 2
        ;;
esac
pin="${spec##*@}"
package="${spec%@*}"
if [[ -z "$package" || -z "$pin" ]]; then
    echo "install-govulncheck: expected package@pin, got: $spec" >&2
    exit 2
fi
if [[ "$package" != "golang.org/x/vuln/cmd/govulncheck" ]]; then
    echo "install-govulncheck: this helper only installs golang.org/x/vuln/cmd/govulncheck, got: $package" >&2
    exit 2
fi
if [[ ! "$pin" =~ ^[0-9a-f]{40}$ ]]; then
    echo "install-govulncheck: the pin must be the 40-hex immutable commit SHA (never a tag or version), got: $pin" >&2
    exit 2
fi

if command -v govulncheck >/dev/null 2>&1; then
    echo "Using cached govulncheck for $pin"
    exit 0
fi

go install "$spec"
command -v govulncheck >/dev/null 2>&1 || {
    echo "install-govulncheck: govulncheck is not on PATH after go install $spec; check GOBIN/GOFLAGS" >&2
    exit 1
}
