# Skill: Roles and Perspectives

<!-- trigger: roles, perspectives, reviewer, specialist | Defines specialist review roles with specific checklists and focus areas | Feature -->

**Trigger**: When performing a multi-perspective review or planning
session and you need to adopt a specific specialist role.

---

## When to Use

- During [architectural-planning](./architectural-planning.md) reviews
- During [review-code-changes](./review-code-changes.md) specialist passes
- When asked to review from a specific perspective
- When a review feels shallow and needs depth in a specific area

## When NOT to Use

- Quick reviews of trivial changes
- When only one perspective is relevant (use that skill directly)

---

## Specialist Roles

### Architect

**Focus**: System design, boundaries, abstractions, and evolution.

- [ ] Are module boundaries clean and well-defined?
- [ ] Do interfaces represent the right abstraction level?
- [ ] Is the dependency graph acyclic and shallow?
- [ ] Does this change follow or intentionally diverge from existing
  patterns?
- [ ] Will this design accommodate foreseeable changes?
- [ ] Are package responsibilities clear and singular?

**Go-specific**:
- [ ] Interfaces in consumer packages, not provider packages?
- [ ] Constructor functions accept interfaces, return concrete types?
- [ ] No circular imports between packages?

### Security Engineer

**Focus**: Threat modeling, input validation, authentication, and
authorization.

- [ ] What is the trust boundary for this code?
- [ ] Is all user input validated on the server side?
- [ ] Are SQL queries parameterized (no string concatenation)?
- [ ] Are file paths sanitized against traversal attacks?
- [ ] Are secrets excluded from logs and error messages?
- [ ] Is authentication checked before authorization?
- [ ] Are CORS, CSP, and security headers configured?

**Reference**: [security-review](./security-review.md)

### QA Engineer

**Focus**: Test coverage, edge cases, regression, and flake prevention.

- [ ] Is every public function tested?
- [ ] Are error paths tested (not just happy path)?
- [ ] Are edge cases covered (nil, empty, boundary values)?
- [ ] Are tests deterministic (no time.Now, no sleep, no random)?
- [ ] Do tests clean up after themselves?
- [ ] Would a regression in this code be caught by existing tests?
- [ ] Are integration boundaries tested?

**Reference**: [comprehensive-testing](./comprehensive-testing.md)

### Performance Engineer

**Focus**: Profiling, benchmarks, resource usage, and scalability.

- [ ] Are there N+1 query patterns?
- [ ] Are database queries using appropriate indexes?
- [ ] Are there unbounded allocations (loading all rows into memory)?
- [ ] Is there unnecessary serialization/deserialization?
- [ ] Are hot paths identified and benchmarked?
- [ ] Does memory usage grow linearly with input size?
- [ ] Are connections, file handles, and goroutines bounded?

**Go-specific**:
- [ ] Are allocations minimized in hot paths (`sync.Pool`, pre-alloc)?
- [ ] Are benchmarks included: `func BenchmarkX(b *testing.B)`?
- [ ] Is `pprof` accessible for production profiling?

### Red Team

**Focus**: Adversarial analysis, breaking assumptions, finding what
others missed.

- [ ] What happens if every external call fails?
- [ ] What happens with malicious input at every entry point?
- [ ] What happens under extreme load or resource pressure?
- [ ] What assumptions does this code make that are not validated?
- [ ] What did the other reviewers miss?

**Reference**: [red-team-review](./red-team-review.md)

### Maintainer

**Focus**: Code clarity, documentation, onboarding ease, and long-term
health.

- [ ] Can a new developer understand this code without asking anyone?
- [ ] Are function names self-documenting?
- [ ] Are non-obvious decisions explained in comments (why, not what)?
- [ ] Is the code DRY without being over-abstracted?
- [ ] Are error messages helpful to the person debugging at 2 AM?
- [ ] Is there a clear path to modify this code safely?
- [ ] Are all exported symbols documented with Go doc comments?

---

## How to Use Roles in Review

### Quick Review (1-2 roles)

For small changes, pick the most relevant roles:

- Data mutation? -> Security Engineer + QA Engineer
- New API? -> Architect + Maintainer
- Performance fix? -> Performance Engineer + QA Engineer
- Bug fix? -> QA Engineer + Red Team

### Full Review (all roles)

For significant changes, run all roles sequentially:

1. **Architect** -- is the design sound?
2. **Security Engineer** -- is it safe?
3. **QA Engineer** -- is it tested?
4. **Performance Engineer** -- will it scale?
5. **Maintainer** -- is it clear?
6. **Red Team** -- can it be broken?

### Output Format

For each role, produce:

```text
### [Role Name] Review
Status: PASS | CONCERNS | BLOCK
Findings:
- [item] (severity: low/medium/high/critical)
```

---

## Related Skills

- [review-code-changes](./review-code-changes.md)
- [architectural-planning](./architectural-planning.md)
- [red-team-review](./red-team-review.md)
- [comprehensive-testing](./comprehensive-testing.md)
- [security-review](./security-review.md)
