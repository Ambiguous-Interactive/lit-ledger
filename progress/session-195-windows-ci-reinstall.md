# Session 195: Windows CI reinstall latency

## Scope

- Keep the Windows ARM64 auto-heal smoke test's real clean-and-reinstall path.
- Make its CI-only npm reinstall prefer the runner cache and skip audit/funding
  network work, reducing avoidable latency while preserving workspace healing.
- Keep the workflow contract fixture synchronized with the production command.

## Verification

- `node --test scripts/check-ci-workflow-guards.test.mjs`
- `git diff --check`
