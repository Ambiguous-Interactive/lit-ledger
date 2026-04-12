# Repository Guidelines

See the [AI Agent Guidelines](./.llm/context.md) for all AI agent guidelines.

## Changelog Workflow (Mandatory for Agents)

When work may be user-visible (`internal/*`, `cmd/*`, `web/src/*`) or reliability-sensitive:

1. Prefer `npm run stage:safe -- <paths>` for first staging action (runs `npm run preflight:all-early` before `git add`).
   - If using plain `git add`, run `npm run preflight:all-early` before first `git add`.
2. `npm run preflight:all-early` includes `npm run preflight:changelog`; do not stage until it passes in the working tree.
   - Note: this is a working-tree preflight; pre-commit enforces staged mode, so stage `CHANGELOG.md` with user-visible changes.
3. Before handoff/merge, run `make changelog-check` (use `CHANGELOG_DIFF_RANGE="<base>...HEAD"` if auto range detection is ambiguous).
4. For guardrail workflow changes, run `make agent-workflow-checks`.

Skipping step 1 shifts failure discovery to hook-time staged checks, which is explicitly disallowed by shift-left policy.
