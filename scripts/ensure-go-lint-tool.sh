#!/usr/bin/env bash
# Restore only binaries built by the selected Go toolchain for this runner.
set -euo pipefail

spec="${1:?expected a Go command package@version}"
package="${spec%@*}"
version="${spec##*@}"
if [[ "$package" == "$spec" || -z "$version" ]]; then
    echo "Expected a versioned Go command package, got: $spec" >&2
    exit 2
fi
export GOBIN
GOBIN="$(go env GOPATH)/bin"
binary="$GOBIN/${package##*/}"

if [[ -f "$binary" && -x "$binary" ]] && go version -m -json "$binary" | jq -e \
    --arg compiler "$(go env GOVERSION)" --arg os "$(go env GOHOSTOS)" \
    --arg arch "$(go env GOHOSTARCH)" --arg package "$package" --arg version "$version" \
    '(.Settings | from_entries) as $build |
     .GoVersion == $compiler and .Path == $package and .Main.Version == $version and
     $build.GOOS == $os and $build.GOARCH == $arch' >/dev/null; then
    echo "Using cached $spec"
else
    go install "$spec"
fi
