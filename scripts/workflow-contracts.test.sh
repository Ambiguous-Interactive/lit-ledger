#!/usr/bin/env bash
set -euo pipefail

readonly CI_WORKFLOW=".github/workflows/ci.yml"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assert_pattern() {
    local pattern="$1"
    local description="$2"
    if ! grep -Eq "$pattern" "$CI_WORKFLOW"; then
        fail "$description"
    fi
}

if [[ ! -f "$CI_WORKFLOW" ]]; then
    fail "missing $CI_WORKFLOW"
fi

# Data-driven contract checks for workflow invariants.
while IFS='|' read -r pattern description; do
    assert_pattern "$pattern" "$description"
done <<'EOF'
^[[:space:]]*lint-workflows:|ci workflow missing lint-workflows job
actionlint|ci workflow missing actionlint usage
go install github\.com/rhysd/actionlint/cmd/actionlint@v1\.7\.12|workflow lint job must install actionlint via pinned go install
yamllint|ci workflow missing yamllint usage
ubuntu-latest|ci workflow missing ubuntu-latest coverage
macos-latest|ci workflow missing macos-latest coverage
windows-latest|ci workflow missing windows-latest coverage
^[[:space:]]*run:[[:space:]]*/usr/bin/bash[[:space:]]+scripts/check-workflows\.sh[[:space:]]*$|workflow lint step must invoke scripts/check-workflows.sh via /usr/bin/bash
^[[:space:]]*name:[[:space:]]+Build Artifacts[[:space:]]*$|build job name must avoid unresolved matrix macro placeholders
scripts/list-backend-packages\.sh|ci workflow must use shared backend package listing helper
go-version-file:[[:space:]]*go\.mod|ci workflow must source Go version from go.mod via setup-go
go install github\.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2\.11\.4|ci workflow must install golangci-lint via pinned go install
golangci-lint run --timeout=5m|ci workflow must run golangci-lint in backend lint job
go install honnef\.co/go/tools/cmd/staticcheck@v0\.7\.0|ci workflow must install staticcheck v0.7.0 for Go 1.26 support
^[[:space:]]*name:[[:space:]]+Test Backend \(\$\{\{ matrix\.os \}\}\)[[:space:]]*$|backend test job name must include matrix os interpolation
^[[:space:]]*name:[[:space:]]+Test Frontend \(\$\{\{ matrix\.os \}\}\)[[:space:]]*$|frontend test job name must include matrix os interpolation
Backend matrix diagnostics: matrix\.os=\$\{\{ matrix\.os \}\}|backend matrix tests must emit matrix diagnostics
Frontend matrix diagnostics: matrix\.os=\$\{\{ matrix\.os \}\}|frontend matrix tests must emit matrix diagnostics
needs\.lint-backend\.result|backend tests must gate on lint-backend result diagnostics
needs\.lint-frontend\.result|frontend tests must gate on lint-frontend result diagnostics
always\(\) && \(github\.event_name != 'pull_request'|matrix test jobs must use always() guard for consistent expansion diagnostics
web/peer-deps-report\.json|frontend lint artifact upload must include peer dependency diagnostics
web/eslint-stack-report\.json|frontend lint artifact upload must include eslint stack diagnostics
^[[:space:]]*-[[:space:]]*target:[[:space:]]*linux-amd64[[:space:]]*$|build matrix must include linux-amd64 target
^[[:space:]]*-[[:space:]]*target:[[:space:]]*linux-arm64[[:space:]]*$|build matrix must include linux-arm64 target
^[[:space:]]*-[[:space:]]*target:[[:space:]]*darwin-amd64[[:space:]]*$|build matrix must include darwin-amd64 target
^[[:space:]]*-[[:space:]]*target:[[:space:]]*darwin-arm64[[:space:]]*$|build matrix must include darwin-arm64 target
^[[:space:]]*-[[:space:]]*target:[[:space:]]*windows-amd64[[:space:]]*$|build matrix must include windows-amd64 target
^[[:space:]]*id:[[:space:]]*build-backend[[:space:]]*$|build backend step must expose stable id for artifact path wiring
^[[:space:]]*CGO_ENABLED:[[:space:]]*"0"[[:space:]]*$|build backend must disable CGO for reliable cross-compilation
artifact_path=\$\{out\}.*\$\{GITHUB_OUTPUT\}|build backend step must publish artifact_path output
^[[:space:]]*name:[[:space:]]+lit-ledger-\$\{\{ matrix\.target \}\}[[:space:]]*$|artifact name must include matrix target interpolation
^[[:space:]]*path:[[:space:]]*\$\{\{ steps\.build-backend\.outputs\.artifact_path \}\}[[:space:]]*$|artifact upload must use explicit build output path
EOF

if grep -Eq 'download-actionlint\.bash' "$CI_WORKFLOW"; then
    fail "workflow must not use download-actionlint.bash installer script"
fi

if grep -Eq 'curl.*[|].*(bash|sh)' "$CI_WORKFLOW"; then
    fail "workflow must not pipe curl output to bash or sh"
fi

if grep -Eq 'curl.*(&&|;).*(bash|sh)' "$CI_WORKFLOW"; then
    fail "workflow must not chain curl downloads into shell execution"
fi

if awk '
    { sub(/\r$/, "", $0) }
    prev_curl_cont && (/\|[[:space:]]*(bash|sh)([[:space:]]|$)/ || /(&&|;)[[:space:]]*(bash|sh)([[:space:]]|$)/) { found=1 }
    { prev_curl_cont = ($0 ~ /curl/ && $0 ~ /\\[[:space:]]*$/) }
    END { exit found ? 0 : 1 }
' "$CI_WORKFLOW"; then
    fail "workflow must not continue curl-to-shell installs on a following line"
fi

if grep -Eq '^[[:space:]]*PATH:[[:space:]]*\$\{\{[[:space:]]*env\.PATH[[:space:]]*\}\}:' "$CI_WORKFLOW"; then
    fail "workflow must not prepend undefined env.PATH when setting PATH"
fi

echo "workflow contracts passed"
