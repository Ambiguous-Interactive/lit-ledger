---
name: "architectural-planning-reviews"
description: "The five role-based architecture review lenses — Architect, Security Engineer, User Advocate, Future Developer, Performance Engineer — each with a per-lens checklist for design review"
metadata:
  trigger: "multi-perspective review, architect review, security review lens, UX review, maintainability review, performance review, N+1, threat model, design checklist"
  category: "feature"
---

# Skill: Architectural Planning — Review Lenses

Parent skill: [architectural-planning](../architectural-planning/SKILL.md)

**Trigger**: When running the multi-perspective review (Step 2 of the
planning workflow) over a proposed design.

---

## Multi-Perspective Review

Run the proposed design through each review lens:

### Technical Review (Architect)

- [ ] Are package boundaries clean (no circular dependencies)?
- [ ] Are interfaces defined where consumers need them (not producers)?
- [ ] Is the dependency direction correct (stable -> unstable)?
- [ ] Are there clear extension points for future needs?
- [ ] Does this follow existing patterns in the codebase?
- [ ] Is the data model normalized appropriately for the access patterns?

### Security Review (Security Engineer)

- [ ] What is the threat model for this feature?
- [ ] What is the attack surface (new endpoints, inputs, data flows)?
- [ ] Where does user input enter and how is it validated?
- [ ] Are there new authorization boundaries to enforce?
- [ ] How is sensitive data stored and transmitted?
- [ ] Reference: [security-review](../security-review/SKILL.md)

### UX Review (User Advocate)

- [ ] Is the API intuitive (method names, parameter order)?
- [ ] Are error messages actionable (tell the user what to do)?
- [ ] Is the default behavior safe and unsurprising?
- [ ] Is the UI accessible? Reference: [web-accessibility](../web-accessibility/SKILL.md)
- [ ] Does the feature degrade gracefully when dependencies fail?

### Maintainability Review (Future Developer)

- [ ] Can a new developer understand this without tribal knowledge?
- [ ] Are all non-obvious decisions documented (ADR or comments)?
- [ ] Is the change isolated (can be modified without ripple effects)?
- [ ] Are there clear test patterns to follow for new additions?
- [ ] Is the debugging experience good (logs, errors, traces)?

### Performance Review (Performance Engineer)

- [ ] Will this scale with data growth (10x, 100x current size)?
- [ ] Are there N+1 query patterns?
- [ ] Is index coverage sufficient for new queries?
- [ ] Are there unbounded operations (loading all rows into memory)?
- [ ] Is caching needed? If so, what is the invalidation strategy?
- [ ] Are there hot paths that need benchmarking?
