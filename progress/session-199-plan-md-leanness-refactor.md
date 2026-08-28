# Session 199 — PLAN.md leanness refactor

## Scope

Audit `PLAN.md`, cut it back to remaining work only, delegate durable context to
`.llm/`, archive completed work under `progress/`, and add an executable
contract so the bloat cannot silently return.

## Problem, measured

`PLAN.md` was 4379 lines / 265 KB and read into agent context at the start of
most sessions. Measurements before the change:

| Signal                     | Value                        |
| -------------------------- | ---------------------------- |
| Total lines                | 4379                         |
| Checkboxes                 | 321 (297 `[x]`, 24 `[ ]`)    |
| Share already complete     | 92.5%                        |
| `✅` evidence markers      | 344                          |
| Largest single bullet body | 461 lines                    |
| Bullets over 10 body lines | 38                           |
| Phase 3 alone              | 1594 lines, 44 done / 1 open |

The file had become a work log: completed items carried multi-paragraph
implementation reports naming files, test functions, and regression rationale.
The signal — 24 open items — was buried under roughly 40x its volume in
history. `GOAL.md` already said "keep PLAN.md current," but nothing enforced it.

Spot-checked five distinctive completed claims (`TestMegaBackupRepositoryContract`,
`TestCalibreRepositoryContract`, `generate-dep-image-tags`,
`RunMigrationsWithDialect`, `sqlite_only_query_contract_test`); every one was
already recorded in `progress/`, so the inline detail was duplication.

## Approach (red → green)

1. **Red.** Added `scripts/check-plan-leanness.mjs` and ran it against the
   existing `PLAN.md`: 31 findings across five rule classes, including the
   line-budget overrun and both missing delegation pointers.
2. **Green.** Archived the completed phase content verbatim, rewrote `PLAN.md`,
   moved standing context into skills, then re-ran every PLAN contract.

## Changes

**New contract**

- `scripts/check-plan-leanness.mjs` — fails on any `- [x]` item, any `✅`
  evidence marker, any bullet body over 10 continuation lines, retrospective
  session-log sections, missing pointers to `progress/` / `.llm/` /
  `CHANGELOG.md`, and a total over the 800-line budget. Fenced code blocks are
  exempt so examples can still show a checked box.
- `scripts/check-plan-leanness.test.mjs` — 22 tests covering each rule, the
  fence exemption, bullet-body attribution, boundary cases at exactly the limit,
  nested-bullet reset, per-rule truncation, arg parsing, and a guard that the
  real `PLAN.md` satisfies the contract.
- Wired as `make lint-plan-leanness` / `make test-plan-leanness` and added to
  the existing `plan-doc-consistency` CI job.

**PLAN.md: 4379 → 634 lines (−85.5%)**

- Removed all 297 completed items and 344 evidence markers.
- Replaced landed phases 1–6.6 with a single phase-status table.
- Consolidated the 24 open items (two were duplicates across phases 6.5/6.6;
  one — library membership filtering "deferred to Phase 6" — was resolved by
  Phase 6 landing) into a "Carried-Forward Work From Landed Phases" section.
- Kept phases 7–12 as forward specs, condensed except Phase 10.
- Added a header stating what the file is and is not, with delegation pointers.
- Normalized Phase 7 implementation bullets to `- [ ]` so sibling style is
  consistent; `check-plan-checkbox-consistency` is back to 0 warnings.

**Phase 10 was deliberately left verbatim.** `check-plan-aws-lowcost.mjs` pins
~35 required patterns, a 10-row bill of materials summing to `$34.73`, and two
`Locked Decisions` rows inside that section. Condensing it would have broken a
green contract, so it was spliced through unchanged.

**Context delegated out of PLAN.md**

- `.llm/skills/platform-invariants.md` — security, privacy, operations, product
  design, positioning, and the "must not" list (was `Cross-Cutting
Requirements` + `Implementation Notes`).
- `.llm/skills/platform-test-matrix.md` — standing per-surface coverage
  expectations (was `Global Test Matrix`).
- `.llm/skills/lean-planning-docs.md` — the rule itself, why it matters with
  the measured numbers, what to do when an item completes, and the enforcement
  list.

**History archived**

- `progress/plan-archive-completed-phases-1-through-6.6.md` — verbatim record of
  the removed completed content (295 of the 297 `[x]` items; the other two sat
  in still-active sections). Nothing was discarded.

**Guidance updated**

- `.llm/context.md` — PLAN.md rule now says "delete, don't check," pointing at
  the new skill; the previous checkbox rule is retained for other docs.
- `GOAL.md` — "Progress Tracking" now names the enforcement command.

## Verification

- `node scripts/check-plan-leanness.mjs` → pass; `node --test
scripts/check-plan-leanness.test.mjs` → 22/22.
- `node scripts/check-plan-aws-lowcost.mjs` → pass; its tests → 12/12.
- `node scripts/check-plan-checkbox-consistency.mjs` → 0 warnings (was 0 before,
  briefly 6 mid-refactor, restored); its tests → 51/51.
- `make lint-skill-sizes` → 0 errors, `context.md` 269/300 lines.
- `make lint-llm-instructions` → passed; `make generate-skills-index`
  regenerated at 68 skills.
- Prettier applied to every touched Markdown file.
- Audited all 24 original open items against the new file; every one is present.

## Follow-ups

- The 800-line budget is a backstop, not a target. Phase 10 is 215 of the
  current 634 lines; if it condenses later, tighten the budget with it.
- Three pre-existing skills sit within 20 lines of the 300-line cap
  (`dependency-autohost`, `quick-launch-dev`, `quick-launch-dev-troubleshooting`)
  and will need splitting soon. Untouched here.
