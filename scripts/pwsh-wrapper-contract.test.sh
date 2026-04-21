#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

cd "$REPO_ROOT"

orchestrator_files=(
  ".githooks/pre-commit"
  ".githooks/pre-push"
  "Makefile"
  "package.json"
  ".github/workflows/llm-instructions-lint.yml"
)

violations=0

for file in "${orchestrator_files[@]}"; do
  if ! [[ -f "$file" ]]; then
    echo "FAIL: expected orchestration file missing: $file"
    violations=1
    continue
  fi

  if grep -nE '(^|[[:space:]])pwsh[[:space:]]+-NoProfile' "$file" >/dev/null 2>&1; then
    echo "FAIL: direct pwsh invocation detected in $file"
    grep -nE '(^|[[:space:]])pwsh[[:space:]]+-NoProfile' "$file" || true
    violations=1
  fi

done

if ! grep -q 'scripts/run-pwsh.sh' Makefile; then
  echo "FAIL: Makefile must use scripts/run-pwsh.sh for PowerShell execution"
  violations=1
fi

if ! grep -q 'make lint-llm-instructions' .githooks/pre-commit; then
  echo "FAIL: pre-commit must invoke make lint-llm-instructions"
  violations=1
fi

if ! grep -q 'make lint-skill-sizes' .githooks/pre-commit; then
  echo "FAIL: pre-commit must invoke make lint-skill-sizes"
  violations=1
fi

if ! grep -q '\.llm/context\.md' .githooks/pre-commit; then
  echo "FAIL: pre-commit Step 9 must include .llm/context.md trigger"
  violations=1
fi

if ! grep -q 'make check-llm-lint-deps' .githooks/pre-commit; then
  echo "FAIL: pre-commit must preflight LLM lint dependencies"
  violations=1
fi

if ! grep -q 'make check-workflow-lint-deps' .githooks/pre-commit; then
  echo "FAIL: pre-commit must preflight workflow lint dependencies"
  violations=1
fi

if ! grep -q 'npm run check:agent-workflow' .githooks/pre-push; then
  echo "FAIL: pre-push must provide agent-workflow remediation guidance"
  violations=1
fi

if grep -q 'make lint-llm-instructions' .githooks/pre-push; then
  echo "FAIL: pre-push must not run make lint-llm-instructions directly"
  violations=1
fi

if grep -q 'make lint-skill-sizes' .githooks/pre-push; then
  echo "FAIL: pre-push must not run make lint-skill-sizes directly"
  violations=1
fi

if grep -q 'make check-workflow-lint-deps' .githooks/pre-push; then
  echo "FAIL: pre-push must not run make check-workflow-lint-deps directly"
  violations=1
fi

if ! grep -q 'scripts/hook-change-categories.sh' .githooks/pre-commit; then
  echo "FAIL: pre-commit must source shared hook change category logic"
  violations=1
fi

if ! grep -q 'scripts/hook-change-categories.sh' .githooks/pre-push; then
  echo "FAIL: pre-push must source shared hook change category logic"
  violations=1
fi

if ! grep -q 'scripts/dev.ps1.test.ps1' Makefile; then
  echo "FAIL: Makefile PowerShell parse checks must include scripts/dev.ps1.test.ps1"
  violations=1
fi

if ! grep -Fq 'Parser]::ParseInput' scripts/run-pwsh.sh; then
  echo "FAIL: run-pwsh.sh --check must validate PowerShell parser availability"
  violations=1
fi

if ! grep -Fq 'pwsh probe ok' scripts/run-pwsh.sh; then
  echo "FAIL: run-pwsh.sh --check must validate PowerShell script execution"
  violations=1
fi

agent_workflow_line="$(grep -E '^agent-workflow-checks:' Makefile || true)"
if [[ -z "$agent_workflow_line" ]]; then
  echo "FAIL: Makefile must define agent-workflow-checks target"
  violations=1
else
  for required_dep in check-agent-workflow-preflights changelog-check lint-workflows test-hook-preflight-contracts lint-backend-after-preflight test-backend-after-preflight dev-reliability-after-preflight; do
    if [[ "$agent_workflow_line" != *"$required_dep"* ]]; then
      echo "FAIL: agent-workflow-checks must include $required_dep"
      violations=1
    fi
  done
fi

if [[ $violations -ne 0 ]]; then
  exit 1
fi

echo "PASS: pwsh wrapper contract satisfied"
