# Repository Guidelines

See the [AI Agent Guidelines](./.llm/context.md) for all AI agent guidelines.

## Staging & Validation Workflow (Mandatory for Agents)

When work may be user-visible (`internal/*`, `cmd/*`, `web/src/*`) or reliability-sensitive:

1. Prefer `npm run stage:safe -- <paths>` for first staging action (runs `npm run preflight:all-early` before `git add`).
   - If using plain `git add`, run `npm run preflight:all-early` before first `git add`.
2. `npm run preflight:all-early` must pass in the working tree before first stage.
3. For guardrail workflow changes, run `make agent-workflow-checks` before handoff/merge.

Skipping step 1 shifts failure discovery to hook-time staged checks, which is explicitly disallowed by shift-left policy.
