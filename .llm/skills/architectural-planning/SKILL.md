---
name: "architectural-planning"
description: "Multi-perspective architectural planning with role-based reviews and ADRs"
metadata:
  trigger: "architecture, planning, design, ADR, decision"
  category: "feature"
---

# Skill: Architectural Planning

**Trigger**: When designing a new feature, module, or significant
refactor that affects system architecture.

---

## When to Use

- New feature that adds packages, tables, or API endpoints
- Refactor that changes module boundaries or data flow
- Technology choice or dependency addition
- Performance optimization that changes architecture
- Any change that affects more than 3 packages

## When NOT to Use

- Bug fixes within existing architecture
- Small features that fit cleanly in existing patterns
- Documentation or test-only changes

---

## Planning Workflow

### Step 1: Define the Problem

Before any design work:

- [ ] Write a 1-2 sentence problem statement
- [ ] List the constraints (performance, compatibility, timeline)
- [ ] Identify who is affected (users, other modules, CI)
- [ ] Research existing solutions: check the codebase, stdlib, and
      well-known Go libraries before writing new code

### Step 2: Multi-Perspective Review

Run the proposed design through each review lens — see
[architectural-planning-reviews](../architectural-planning-reviews/SKILL.md)
for the five lens checklists (Architect, Security Engineer, User
Advocate, Future Developer, Performance Engineer).

### Step 3: Write an ADR

For significant decisions, create an Architecture Decision Record:

```markdown
# ADR-NNN: [Title]

## Status

Proposed | Accepted | Deprecated | Superseded by ADR-NNN

## Context

What is the issue? What forces are at play?

## Decision

What is the change being proposed?

## Consequences

### Positive

- [benefit]

### Negative

- [tradeoff]

### Neutral

- [observation]
```

Store ADRs in `docs/adr/` with sequential numbering.

---

## Children

| Child                                                                                | Covers                                                                           |
| ------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------- |
| [architectural-planning-reviews](../architectural-planning-reviews/SKILL.md)         | The five role-based review lenses with per-lens checklists                       |
| [architectural-planning-go-guidance](../architectural-planning-go-guidance/SKILL.md) | Go-specific package boundaries, dependency injection, and SQLite schema planning |

---

## Decision Checklist

Before proceeding with implementation:

- [ ] Problem statement written and agreed
- [ ] At least 2 alternative approaches considered
- [ ] Each review perspective addressed (or explicitly N/A)
- [ ] ADR written for non-obvious decisions
- [ ] Test strategy defined (reference
      [comprehensive-testing](../comprehensive-testing/SKILL.md))
- [ ] Migration plan defined (if changing existing data/schema)
- [ ] Rollback plan defined (what if this needs to be reverted?)

---

## Related Skills

- [scope-before-building](../scope-before-building/SKILL.md)
- [comprehensive-testing](../comprehensive-testing/SKILL.md)
- [security-review](../security-review/SKILL.md)
- [roles-and-perspectives](../roles-and-perspectives/SKILL.md)
- [go-project-structure](../go-project-structure/SKILL.md)
