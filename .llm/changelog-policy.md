# Changelog Policy

## Scope

`CHANGELOG.md` records user-visible behavior changes from released versions.

User-visible changes include:

- API behavior, routes, payloads, response status/messages.
- Frontend UI behavior in `web/src`.
- Runtime config semantics and defaults.
- Database schema or migration behavior.
- Release packaging or deployment behavior visible to operators.
- Deletions under user-visible paths (for example `internal/*`, `cmd/server/*`, `web/src/*`) unless explicitly proven internal-only.

Internal-only changes that usually do not require changelog entries:

- Test-only changes.
- LLM instruction/skill/rule changes with no runtime behavior impact.
- Internal refactors preserving external behavior.
- Documentation typo fixes.

## Required Process

After every work item:

1. Classify whether behavior changed relative to the latest released tag.
2. If behavior changed, add or update an `[Unreleased]` entry in `CHANGELOG.md`.
3. Run `npm run preflight:all-early` before first `git add`.
   - Required first staging action for agents: `npm run stage:safe -- <paths>`.
   - Default hooks are fast and changed-path scoped; full guardrails stay in explicit Make/npm/CI gates.
4. Run `npm run preflight:changelog` early (working-tree mode) to catch changelog mismatches before staged checks.
5. Run `make changelog-check`.
6. Do not merge or push if the gate fails.

## Release Rule

Before cutting a tag release, ensure `CHANGELOG.md` contains a version section for the release tag (for example `## [v1.2.3] - YYYY-MM-DD`).
