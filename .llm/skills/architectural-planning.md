# Skill: Architectural Planning

<!-- trigger: architecture, planning, design, ADR, decision | Multi-perspective architectural planning with role-based reviews and ADRs | Feature -->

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

Run the proposed design through each review lens:

#### Technical Review (Architect)

- [ ] Are package boundaries clean (no circular dependencies)?
- [ ] Are interfaces defined where consumers need them (not producers)?
- [ ] Is the dependency direction correct (stable -> unstable)?
- [ ] Are there clear extension points for future needs?
- [ ] Does this follow existing patterns in the codebase?
- [ ] Is the data model normalized appropriately for the access patterns?

#### Security Review (Security Engineer)

- [ ] What is the threat model for this feature?
- [ ] What is the attack surface (new endpoints, inputs, data flows)?
- [ ] Where does user input enter and how is it validated?
- [ ] Are there new authorization boundaries to enforce?
- [ ] How is sensitive data stored and transmitted?
- [ ] Reference: [security-review](./security-review.md)

#### UX Review (User Advocate)

- [ ] Is the API intuitive (method names, parameter order)?
- [ ] Are error messages actionable (tell the user what to do)?
- [ ] Is the default behavior safe and unsurprising?
- [ ] Is the UI accessible? Reference: [web-accessibility](./web-accessibility.md)
- [ ] Does the feature degrade gracefully when dependencies fail?

#### Maintainability Review (Future Developer)

- [ ] Can a new developer understand this without tribal knowledge?
- [ ] Are all non-obvious decisions documented (ADR or comments)?
- [ ] Is the change isolated (can be modified without ripple effects)?
- [ ] Are there clear test patterns to follow for new additions?
- [ ] Is the debugging experience good (logs, errors, traces)?

#### Performance Review (Performance Engineer)

- [ ] Will this scale with data growth (10x, 100x current size)?
- [ ] Are there N+1 query patterns?
- [ ] Is index coverage sufficient for new queries?
- [ ] Are there unbounded operations (loading all rows into memory)?
- [ ] Is caching needed? If so, what is the invalidation strategy?
- [ ] Are there hot paths that need benchmarking?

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

## Go-Specific Architecture Guidance

### Package Boundaries

- One responsibility per package
- Package name matches directory name
- Interfaces live in the consumer package, not the provider
- Avoid `internal/` unless genuinely needed for encapsulation
- No package should import more than 7 direct dependencies

### Dependency Injection

- Accept interfaces, return structs
- Use constructor functions: `func NewService(deps) *Service`
- Configuration via functional options or config structs
- No global state; pass dependencies explicitly

### SQLite Schema Planning

- [ ] Define tables with explicit column types and constraints
- [ ] Plan indexes based on query patterns (not "add later")
- [ ] Design migrations as versioned, reversible steps
- [ ] Consider WAL mode implications for read/write patterns
- [ ] Plan for schema evolution (additive changes preferred)

---

## Decision Checklist

Before proceeding with implementation:

- [ ] Problem statement written and agreed
- [ ] At least 2 alternative approaches considered
- [ ] Each review perspective addressed (or explicitly N/A)
- [ ] ADR written for non-obvious decisions
- [ ] Test strategy defined (reference
  [comprehensive-testing](./comprehensive-testing.md))
- [ ] Migration plan defined (if changing existing data/schema)
- [ ] Rollback plan defined (what if this needs to be reverted?)

---

## Related Skills

- [scope-before-building](./scope-before-building.md)
- [comprehensive-testing](./comprehensive-testing.md)
- [security-review](./security-review.md)
- [roles-and-perspectives](./roles-and-perspectives.md)
- [go-project-structure](./go-project-structure.md)
