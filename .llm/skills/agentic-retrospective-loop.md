# Skill: Agentic Retrospective Loop

<!-- trigger: retrospective, post-work, adversarial-review, self-improvement, large-change | Mandatory post-large-work sub-agent loop with adversarial rechecks and self-improvement updates | Core -->

**Trigger**: After implementation when work meets large-change criteria in
[context.md](../context.md).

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

---

## Round Logic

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

## Self-Improvement Step (Mandatory)

Run after consensus OR escalation.

### A. Improve LLM Guidance

If a recurring/core pattern was found:

- Update existing `.llm/skills/*.md` with a new checklist item or rule, or
- Add a new skill if no existing skill fits

Guidelines:

- Keep changes minimal and specific
- Reference the concrete finding that motivated the update
- Regenerate skills index when skills change

### B. Capture Durable Repo Knowledge

If a stable, reusable fact was verified:

- Document learnings in the PR description or commit message
- Include `subject`, `fact`, `citations`, `reason`, `category`

### C. Capture Non-Durable Trivia

If useful but not durable:

- Include in task summary
- Optionally store in session memory when active

---

## Recursion Guard

- Run this skill once per task completion scope
- Do not re-trigger this skill because of its own `.llm/` updates in the
  same task
- Additional retrospective runs require new user request or new large
  change scope

---

## Validation After LLM-Instruction Updates

When `.llm/` files changed:

```bash
pwsh -NoProfile -File scripts/generate-skills-index.ps1
pwsh -NoProfile -File scripts/lint-skill-sizes.ps1
pwsh -NoProfile -File scripts/lint-llm-instructions.ps1
```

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

## Related Skills

- [scope-before-building](./scope-before-building.md)
- [review-code-changes](./review-code-changes.md)
- [security-review](./security-review.md)
- [manage-skills](./manage-skills.md)
- [validate-before-commit](./validate-before-commit.md)
