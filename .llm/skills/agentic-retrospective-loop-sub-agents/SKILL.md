---
name: "agentic-retrospective-loop-sub-agents"
description: "The four sequential sub-agent specs of the retrospective loop: implementation-review (validate delivered change), adversarial-review (try to break it), remediation (minimal high-signal fixes), and adversarial-recheck (verify fixes, find regressions) — each with goal, checks, and required Actionable/Informational/score outputs. Use when executing or reviewing a retrospective loop run."
metadata:
  trigger: "implementation-review, adversarial-review, remediation sub-agent, adversarial-recheck, sub-agent loop, review outputs, quality score, adversarial score"
  category: "core"
---

# Skill: Agentic Retrospective Loop — Sub-Agents

Child of [agentic-retrospective-loop](SKILL.md); the round logic,
escalation template, and completion checklist live in the parent.

## Required Sub-Agent Loop

Use sub-agents sequentially (no parallel jumps).

### 1. Implementation-Review Sub-Agent

Goal: Validate the delivered change against requirements.

Check:

- Correctness of behavior vs request
- Error handling and edge paths
- Test adequacy for changed behavior
- Convention alignment

Output:

- `Actionable` findings
- `Informational` findings
- Short quality score (0-100)

### 2. Adversarial-Review Sub-Agent

Goal: Try to break the change.

Check:

- Failure modes under malformed/empty/boundary input
- Security and misuse paths
- Concurrency/race/resource risks
- Regression risk at integration boundaries

Output:

- `Actionable` findings
- `Informational` findings
- Short adversarial score (0-100)

### 3. Remediation Sub-Agent

Goal: Address actionable findings with minimal, high-signal changes.

Rules:

- Fix actionable items first, highest severity first
- Add or update tests when behavior/risk requires it
- Keep diffs scoped to the finding
- Do not perform git staging/commits

Output:

- What was fixed
- What remains and why
- Updated score estimate

### 4. Adversarial-Recheck Sub-Agent

Goal: Verify fixes and search for regressions.

Output:

- New actionable findings (if any)
- Informational notes
- Recheck score (0-100)

## Related Skills

- [agentic-retrospective-loop](SKILL.md) — parent skill: round logic,
  consensus/stop rules, escalation template, recursion guard.
- [review-code-changes](../review-code-changes/SKILL.md) — the
  review discipline the implementation-review agent applies.
- [security-review](../security-review/SKILL.md) — checklist for the
  adversarial-review agent on security-sensitive changes.
