---
name: "investigate-debug"
description: "Concrete decision tree for debugging"
metadata:
  trigger: "debug, investigate, bug, error, failure, broken"
  category: "core"
---

# Skill: Investigate & Debug

**Trigger**: When diagnosing a bug, test failure, or unexpected behavior.

---

## When to Use

- A test is failing and the cause is unknown
- Runtime error or unexpected behavior reported
- Build or CI failure to diagnose

## When NOT to Use

- You already know the fix — just fix it
- Feature requests or new development

---

## Core Rule

**NO FIXES WITHOUT ROOT CAUSE INVESTIGATION FIRST.**

Do not propose, apply, or suggest a fix until you can explain WHY the
bug exists. Fixing symptoms creates new bugs. If you cannot explain
the root cause, you do not understand the bug yet.

---

## Children

| Child                                                              | Covers                                                                                     |
| ------------------------------------------------------------------ | ------------------------------------------------------------------------------------------ |
| [investigate-debug-phases](../investigate-debug-phases/SKILL.md)   | The six investigation phases: symptoms → hypotheses → evidence → root cause → fix → verify |
| [investigate-debug-toolkit](../investigate-debug-toolkit/SKILL.md) | Regression-test template, debugging commands, common-pitfall table, anti-patterns          |

---

## Three-Strike Rule

If 3 hypotheses fail to explain the bug:

1. **Stop.** Do not form a 4th hypothesis without new information
2. **Summarize** what was tried and what was observed
3. **Escalate** to the user with:
   - The 3 hypotheses tested and evidence against each
   - What additional information or access would help
   - Suggested next steps (different tool, expert consult, etc.)

Bad work is worse than no work. Escalation is not failure.

---

## Module Scope Freeze

During investigation, do NOT touch unrelated code:

- Only modify files in the affected module/package
- Do not "clean up" adjacent code while debugging
- Do not refactor as part of a bug fix
- If you find unrelated issues, note them separately

---

## Related Skills

- [search-codebase](../search-codebase/SKILL.md)
- [review-code-changes](../review-code-changes/SKILL.md)
- [apply-completeness](../apply-completeness/SKILL.md)
