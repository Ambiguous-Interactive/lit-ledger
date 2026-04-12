# GitHub Copilot Instructions

See the [AI Agent Guidelines](../.llm/context.md) for all AI agent guidelines.

Critical: prefer `npm run stage:safe -- <paths>` for first staging action on potentially user-visible or reliability-sensitive work.
If using plain `git add`, run `npm run preflight:all-early` before first `git add`.

For changelog policy sequencing and required completion gates, follow [AGENTS.md](../AGENTS.md).
