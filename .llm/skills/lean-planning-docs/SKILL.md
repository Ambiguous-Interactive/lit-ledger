---
name: "lean-planning-docs"
description: "Keep PLAN.md a lean forward-looking backlog; route finished work and durable context elsewhere"
metadata:
  trigger: "plan, PLAN.md, roadmap, backlog, planning-doc, plan-bloat"
  category: "core"
---

# Skill: Lean Planning Docs

**Trigger**: When adding to, completing items in, or reorganizing `PLAN.md` or
any roadmap/backlog document.

---

## When to Use

- Finishing a work item that `PLAN.md` tracks
- Adding a new phase, milestone, or backlog item
- Writing a session wrap-up that touches `PLAN.md`
- Reviewing a PR that edits `PLAN.md`

## When NOT to Use

- Editing `progress/session-NNN-*.md` files (those are append-only history)
- Editing `CHANGELOG.md` (see [changelog-policy](../../changelog-policy.md))
- Editing skills themselves (see [manage-skills](../manage-skills/SKILL.md))

---

## The Rule

**`PLAN.md` answers one question: what is left to do?**

It is a backlog, not a work log and not a knowledge base. Every line that is
not remaining work belongs somewhere else:

| Content                                    | Home                              |
| ------------------------------------------ | --------------------------------- |
| Finished work, evidence, test names, files | `progress/session-NNN-*.md`       |
| User-visible change history                | `CHANGELOG.md`                    |
| Durable "how we build things" context      | `.llm/context.md`, `.llm/skills/` |
| Architectural rationale and alternatives   | `docs/adr/`                       |
| Remaining work, phase specs, acceptance    | `PLAN.md`                         |

## Why This Matters

`PLAN.md` is read into agent context at the start of most sessions. Bloat there
is paid on every future task, not once. Left unenforced, this repository's
`PLAN.md` grew to 4379 lines / 265 KB, of which **297 of 321 checkboxes (92.5%)
were already complete**, carrying 344 `✅` evidence markers and a single bullet
with a 461-line body. That is context rot: the signal (24 open items) was
buried under ~40x its own volume in history.

## Completing An Item

When work lands, do **not** check the box in `PLAN.md`. Instead:

1. Record what shipped in `progress/session-NNN-brief-description.md`, including
   the evidence (files, test names) that would have gone in the plan bullet.
2. Add a `CHANGELOG.md` entry if the change is user-visible.
3. **Delete** the item from `PLAN.md`.
4. If the whole phase is done, replace its section with a one-row status entry
   and archive the section body under `progress/`.

## Focus Queue And Item Issues

The `## Focus queue` section at the top of `PLAN.md` is the ordered work list
that `/goal` sessions run ([GOAL.md](https://github.com/Ambiguous-Interactive/lit-ledger-cloud/blob/main/GOAL.md),
[prompt](../../prompts/goal.md)). Each line is one session-sized item with an ID,
one sentence and its issue number. The tracker issue mirrors the queue with
checkboxes. A landed item is deleted from `PLAN.md` and shown checked on the
tracker. `[owner]` items wait on the "Waiting on the owner" list.

Each item issue holds the detail: context with file paths, scope, and one block
that every session updates:

```
Hypothesis: <change and expected effect>
Metric: <one number or one before/after capture> | Baseline: <value @ sha>
Gate: <the value that counts as done>
Next: <one action that fits one session>
```

Split an item that can't fit one session into lettered items (S3a, S3b) in
both places before starting it.

## Writing A New Item

- State intent and acceptance, not implementation. One bullet, at most a few
  continuation lines.
- If it needs more explanation than that, the explanation is durable context:
  put it in a skill or an ADR and link to it.
- Do not paste code, test output, file inventories, or reviewer transcripts.

## Enforcement

`make lint-plan-leanness` (and its unit tests, `make test-plan-leanness`) fails
the build on:

- any `- [x]` item in `PLAN.md`
- any `✅` completion-evidence marker
- any bullet body over 10 continuation lines
- retrospective session-log sections
- a missing pointer to `progress/`, `.llm/`, or `CHANGELOG.md`
- total length over the 800-line budget

Fenced code blocks are exempt, so examples can still show a checked box.

Raising the budget is not the fix for a failing build. Archive finished work
first; only raise the ceiling when genuinely new forward-looking scope needs the
room, and say so in the PR.

## Related Skills

- [apply-completeness](../apply-completeness/SKILL.md)
- [architectural-planning](../architectural-planning/SKILL.md)
- [manage-skills](../manage-skills/SKILL.md)
- [platform-invariants](../platform-invariants/SKILL.md)
- [zero-knowledge-handoff](../zero-knowledge-handoff/SKILL.md)
