---
name: "agentic-retrospective-loop"
description: "Mandatory post-large-work sub-agent loop with adversarial rechecks and self-improvement updates"
metadata:
  trigger: "retrospective, post-work, adversarial-review, self-improvement, large-change"
  category: "core"
---

# Skill: Agentic Retrospective Loop

**Trigger**: After implementation when work meets large-change criteria in
[context.md](../../context.md).

---

## When to Use

- After large features, refactors, or broad bugfixes
- After security/auth/data-integrity/performance-sensitive changes
- When user asks for adversarial review and iterative hardening
- Before marking large tasks complete

## When NOT to Use

- Typo-only or formatting-only changes
- Single-file isolated edits with trivial risk
- Incomplete exploratory work that is not ready for review

---

## Quality Target

Target "110/100" quality in practice:

- No known actionable defects remain
- Adversarial rechecks cannot find a concrete break path
- Required validations pass for changed artifacts
- Useful learnings are captured for future tasks

---

## Finding Types

| Type            | Definition                                    | Loop Behavior |
| --------------- | --------------------------------------------- | ------------- |
| `Actionable`    | Concrete, bounded, testable fix is needed now | Must loop     |
| `Informational` | Useful note, but no immediate bounded fix     | Document only |

If unsure, classify as `Actionable` and escalate if ambiguous.

---

## Loop Overview

Run the sub-agent loop sequentially (no parallel jumps). Round 1 =
implementation-review → adversarial-review → remediation →
adversarial-recheck; each sub-agent's goal, checks, and required outputs are
specified in [agentic-retrospective-loop-sub-agents](../agentic-retrospective-loop-sub-agents/SKILL.md).

Round logic:

- Initial pass order = steps 1 -> 2 -> 3 -> 4
- Round 1+ = steps 2 -> 3 -> 4
- Max rounds: 3
- Loop only if recheck returns actionable findings
- If a recheck is clean (0 actionable), run one additional adversarial
  validation pass (step 4 only). If that validation finds actionable
  findings, start a new full round from Step 2.

Consensus rule:

- Consensus is achieved only after 2 consecutive adversarial rechecks
  with 0 actionable findings

Stop rules:

- If consensus achieved: complete
- If round 3 still has actionable findings: escalate to user
- If findings are ambiguous/spec-level: escalate immediately

---

## Escalation Template

When escalation is required, provide:

```markdown
## Escalation Summary

- Blockers:
  - [finding]
- Attempted fixes:
  - [fix 1]
  - [fix 2]
- Why blocked:
  - [constraint or ambiguity]
- Options:
  1. [option A]
  2. [option B]
```

---

## Recursion Guard

- Run this skill once per task completion scope
- Do not re-trigger this skill because of its own `.llm/` updates in the
  same task
- Additional retrospective runs require new user request or new large
  change scope

---

## Completion Checklist

- [ ] Large-change trigger was met
- [ ] Sub-agents executed in required order
- [ ] Actionable vs informational findings classified
- [ ] Up to 3 rounds run as needed
- [ ] Consensus reached OR escalation issued
- [ ] Self-improvement step completed
- [ ] `.llm/` validation commands passed (if applicable)

---

## Children

| Child                                                                                                  | Covers                                                                                     |
| ------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------ |
| [agentic-retrospective-loop-sub-agents](../agentic-retrospective-loop-sub-agents/SKILL.md)             | The four sub-agent specs (implementation-review, adversarial-review, remediation, recheck) |
| [agentic-retrospective-loop-self-improvement](../agentic-retrospective-loop-self-improvement/SKILL.md) | Mandatory self-improvement steps A/B/C and post-update `.llm/` validation                  |

---

## Related Skills

- [scope-before-building](../scope-before-building/SKILL.md)
- [review-code-changes](../review-code-changes/SKILL.md)
- [security-review](../security-review/SKILL.md)
- [manage-skills](../manage-skills/SKILL.md)
- [validate-before-commit](../validate-before-commit/SKILL.md)
