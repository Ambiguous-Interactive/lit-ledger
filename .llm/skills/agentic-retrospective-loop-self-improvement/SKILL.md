---
name: "agentic-retrospective-loop-self-improvement"
description: "The mandatory self-improvement step after retrospective consensus or escalation: improve LLM guidance (update existing skills or add one), capture durable repo knowledge with subject/fact/citations/reason/category, record non-durable trivia, then validate .llm changes with generate-skills-index, lint-skill-sizes, and lint-llm-instructions. Use after any retrospective loop run."
metadata:
  trigger: "self-improvement, improve llm guidance, durable knowledge, trivia capture, skills update after retrospective, generate-skills-index, lint-skill-sizes, lint-llm-instructions"
  category: "core"
---

# Skill: Agentic Retrospective Loop — Self-Improvement

Child of [agentic-retrospective-loop](SKILL.md); the loop itself and
the escalation template live in the parent and in
[agentic-retrospective-loop-sub-agents](../agentic-retrospective-loop-sub-agents/SKILL.md).

## Self-Improvement Step (Mandatory)

Run after consensus OR escalation.

### A. Improve LLM Guidance

If a recurring/core pattern was found:

- Update existing `.llm/skills/*/SKILL.md` with a new checklist item or rule, or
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

## Validation After LLM-Instruction Updates

When `.llm/` files changed:

```bash
make generate-skills-index
make lint-skill-sizes
make lint-llm-instructions
```

## Related Skills

- [agentic-retrospective-loop](SKILL.md) — parent skill: the loop,
  round logic, and completion checklist.
- [manage-skills](../manage-skills/SKILL.md) — how to update or add
  skills correctly (frontmatter, size limits, index regeneration).
