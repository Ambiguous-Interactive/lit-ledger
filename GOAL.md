# Goal

Land verified work from PLAN.md

## Objective

- Merge latest origin/main
- Carry forward any in-progress work.
- Address any [Open Issues](https://github.com/Ambiguous-Interactive/lit-ledger/issues), ordered by most-gameplay impacting first.
- Drive any open dependency to green (incorporate) if relevant.
- Ensure main CI is green; if it is not, RCA the issue and implement a comprehensive fix.
- See if there were any draft/in-progress PRs from previous sessions and drive those to completion.
- Advance `PLAN.md` toward the next milestones. Open a PR, drive its current revision to green, and merge it when [the pre-merge gates](.llm/skills/mandatory-gates.md#tier-3-full-verify--pre-merge) pass. This is standing authorization to merge in-scope PRs without owner approval. Confirm the merge in GitHub and inspect CI on the resulting main commit.
- Aggregate all of one session's work into one PR, do not stack PRs.
- Open detailed issues for any issues or follow-up items.

## Work Style

- **Task-based, red-green, data-backed, exploratory, science-driven.**
- Commit and push freely. Small, coherent commits.
- Address all non-trivial reviewer feedback and CI failures before moving to the next task.

## Fix Philosophy

| Failure type                | Fix target           |
| --------------------------- | -------------------- |
| Production bug              | Production code      |
| Test bug                    | Test code            |
| Fragile / unnecessary check | Remove or rewrite it |

- Prefer **data-driven tests** over repeated similar test cases.
- Add **diagnostics** when an issue is hard to understand without them.
- When a bug is found, **sweep the codebase** for the same class of problem and fix all instances — eliminate the entire failure mode, not just the immediate symptom.
- **Simplify aggressively.** Do not add tests, scripts, or abstractions unless they prevent a real, recurring issue.

## Quality Bar

Every change must be:

- **Robust and reliable** — not fragile or coupled to implementation details.
- **Complete** — the whole class of problem is addressed, not just the one example.
- **Non-bloating** — no unnecessary files, tests, or scaffolding.

Target: consensus among all reviewers that the result needs zero revisions.

## Progress Tracking

- Log work in `progress/session-NNN-brief-description.md` (literal `progress/` at repo root).
- Unified formatting; descriptive names for easy discovery.
- Keep `PLAN.md` lean: it tracks remaining work only. Delete completed or obsolete items after each session rather than checking them off — the detail belongs in the session file. Enforced by `make lint-plan-leanness`; see [.llm/skills/lean-planning-docs.md](./.llm/skills/lean-planning-docs.md).

## Sub-agent Loop

1. Use sub-agents for parallel or specialized work.
2. After a sub-agent completes, have an **adversarial sub-agent** review it critically.
3. If recommendations exist, have another sub-agent evaluate and implement them.
4. Repeat until all sub-agents agree the result is exceptional with zero issues (minor or otherwise).
5. If not using sub-agents, apply this adversarial review loop on the main thread.
