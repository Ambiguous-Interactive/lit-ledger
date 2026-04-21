#!/usr/bin/env bash
set -euo pipefail

readonly CI_WORKFLOW=".github/workflows/ci.yml"
readonly DEPENDABOT_WORKFLOW=".github/workflows/dependabot-auto-merge.yml"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assert_pattern_in_file() {
    local pattern="$1"
    local description="$2"
    local file="$3"
    if ! grep -Eq "$pattern" "$file"; then
        fail "$description"
    fi
}

assert_pattern() {
    local pattern="$1"
    local description="$2"
    assert_pattern_in_file "$pattern" "$description" "$CI_WORKFLOW"
}

if [[ ! -f "$CI_WORKFLOW" ]]; then
    fail "missing $CI_WORKFLOW"
fi

if [[ ! -f "$DEPENDABOT_WORKFLOW" ]]; then
    fail "missing $DEPENDABOT_WORKFLOW"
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

while IFS='|' read -r pattern description; do
    assert_pattern_in_file "$pattern" "$description" "$DEPENDABOT_WORKFLOW"
done <<'EOF'
^[[:space:]]*checks:[[:space:]]*read[[:space:]]*$|dependabot workflow must grant checks: read permission
^[[:space:]]*statuses:[[:space:]]*read[[:space:]]*$|dependabot workflow must grant statuses: read permission
^[[:space:]]*-[[:space:]]*name:[[:space:]]+Evaluate overall check state[[:space:]]*$|dependabot workflow check gate step name must match overall check evaluation behavior
gh api "/repos/\$REPO/commits/\$HEAD_SHA/check-runs\?per_page=100&filter=latest"|dependabot workflow must query latest check-runs via REST API
gh api "/repos/\$REPO/commits/\$HEAD_SHA/status"|dependabot workflow must query commit statuses via REST API
CURRENT_JOB_NAME|dependabot workflow must exclude its own running check from CI gating
CURRENT_WORKFLOW_NAME|dependabot workflow must scope status filtering to the current workflow
group_by\(\.context // ""\)|dependabot workflow must deduplicate status contexts to latest result
sort_by\(\(\.context // ""\), \(\.updated_at // ""\), \(\.id // 0\)\)|dependabot workflow must sort statuses by context before group_by deduplication
check_timeout_seconds=540|dependabot workflow must document bounded CI wait timeout
deadline="\$\(\( \$\(date \+%s\) \+ check_timeout_seconds \)\)"|dependabot workflow must compute CI timeout from declared constant
zero_check_grace_seconds=60|dependabot workflow must define a grace window before zero-check fast-fail
zero_check_grace_deadline="\$\(\( \$\(date \+%s\) \+ zero_check_grace_seconds \)\)"|dependabot workflow must compute zero-check grace deadline
No checks were reported for this commit after \$\{zero_check_grace_seconds\}s; refusing to enable auto-merge|dependabot workflow must emit explicit zero-check failure diagnostics
Waiting for checks to appear \(grace window \$\{zero_check_grace_seconds\}s\)\.\.\.|dependabot workflow must log zero-check grace polling diagnostics
Timed out waiting for checks to complete|dependabot workflow must fail when CI wait loop times out
sleep 15|dependabot workflow must poll while waiting for CI completion
gh pr merge --auto --squash|dependabot workflow must enable squash auto-merge
EOF

if grep -Eq 'gh pr checks' "$DEPENDABOT_WORKFLOW"; then
    fail "dependabot workflow must avoid gh pr checks GraphQL query path"
fi

if grep -Eq 'gh api graphql' "$DEPENDABOT_WORKFLOW"; then
    fail "dependabot workflow must not use GraphQL API checks"
fi

if grep -Eq 'gh pr merge --auto --merge' "$DEPENDABOT_WORKFLOW"; then
    fail "dependabot workflow must not use merge commit mode for auto-merge"
fi

echo "workflow contracts passed"
