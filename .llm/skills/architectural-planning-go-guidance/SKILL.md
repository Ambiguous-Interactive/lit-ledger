---
name: "architectural-planning-go-guidance"
description: "Go-specific architecture guidance for planning — package boundary rules, dependency injection conventions, and SQLite schema planning checklist"
metadata:
  trigger: "package boundaries, accept interfaces return structs, functional options, constructor NewService, SQLite schema planning, migration planning, WAL, schema evolution"
  category: "feature"
---

# Skill: Architectural Planning — Go Guidance

Parent skill: [architectural-planning](SKILL.md)

**Trigger**: When the design being planned touches Go package layout,
dependency wiring, or the SQLite schema.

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
