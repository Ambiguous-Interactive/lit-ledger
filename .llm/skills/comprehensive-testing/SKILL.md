---
name: "comprehensive-testing"
description: "Multi-tier testing strategy: positive, negative, edge, concurrency, fuzz, property-based"
metadata:
  trigger: "testing-strategy, comprehensive-test, fuzz, property-test, edge-case"
  category: "feature"
---

# Skill: Comprehensive Testing

**Trigger**: When designing or reviewing test coverage for a feature,
module, or bug fix.

---

## When to Use

- Designing tests for a new feature or module
- Reviewing whether existing test coverage is sufficient
- After a bug fix to ensure comprehensive regression coverage
- When asked to improve test quality

## When NOT to Use

- Simple getter/setter tests (use table-driven basics)
- Prototype or spike code that will be rewritten

---

## Test Tiers

### Tier 1: Positive Tests (Happy Path)

Verify the code works correctly with valid input:

- [ ] Primary use case works end-to-end
- [ ] All documented behavior is covered
- [ ] Return values match expected types and values
- [ ] Side effects (DB writes, file creation) are verified
- [ ] Multiple valid input variations tested

### Tier 2: Negative Tests (Invalid Input)

Verify the code rejects bad input correctly:

- [ ] Invalid types or formats return appropriate errors
- [ ] Out-of-range values are rejected with clear messages
- [ ] Missing required fields produce specific errors
- [ ] Malformed input does not cause panics or corruption
- [ ] Error messages are actionable (tell the user what to fix)

### Tier 3: Error Path Tests

Verify errors propagate and wrap correctly:

- [ ] Each error return path has a test
- [ ] Errors are wrapped with context: `fmt.Errorf("op: %w", err)`
- [ ] Sentinel errors are checked with `errors.Is()`
- [ ] Error types are checked with `errors.As()`
- [ ] Downstream failures (DB, network) are simulated and handled

### Tier 4: Edge Case Tests

Boundary conditions and unusual inputs:

- [ ] Zero, one, max-int, min-int, negative values
- [ ] Empty string, nil pointer, nil slice, nil map
- [ ] Single-element and maximum-size collections
- [ ] Unicode: multi-byte chars, emoji, zero-width, RTL
- [ ] Concurrent first-access (lazy initialization race)
- [ ] Time boundaries: midnight, DST transition, epoch zero

### Tier 5: Concurrency Tests

Race conditions and synchronization:

- [ ] Run with `go test -race` to detect data races
- [ ] Test concurrent read/write to shared state
- [ ] Test goroutine lifecycle (start, cancel, cleanup)
- [ ] Test channel close ordering and nil channel behavior
- [ ] Test mutex contention under parallel access
- [ ] Verify no goroutine leaks with `goleak` or runtime checks

Tiers 6 (fuzz) and 7 (property-based), plus the table-driven structure,
SQLite-specific checks, and anti-flake patterns, live in this skill's
children:

## Children

| Child                                                                                  | Covers                                                                                   |
| -------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| [comprehensive-testing-fuzz-property](../comprehensive-testing-fuzz-property/SKILL.md) | Tier 6 fuzz testing + repo fuzz smoke; Tier 7 property-based testing with rapid/synctest |
| [comprehensive-testing-test-design](../comprehensive-testing-test-design/SKILL.md)     | Table-driven test structure, SQLite-specific testing, anti-flake patterns                |

---

See [go-testing-patterns](../go-testing-patterns/SKILL.md) for the canonical test structure.

## Related Skills

- [go-testing-patterns](../go-testing-patterns/SKILL.md)
- [create-test](../create-test/SKILL.md)
- [go-concurrency](../go-concurrency/SKILL.md)
- [go-sqlite](../go-sqlite/SKILL.md)
- [go-sqlite-operations](../go-sqlite-operations/SKILL.md)
