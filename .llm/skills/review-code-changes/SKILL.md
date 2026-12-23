---
name: "review-code-changes"
description: "Pre-landing code review with analysis"
metadata:
  trigger: "review, code-review, diff, changes"
  category: "core"
---

## When to Use

- Before finalizing any set of changes
- When asked to review a diff or PR
- Self-review before marking work as complete

## When NOT to Use

- For initial exploration (use search-codebase instead)

---

## Multi-Specialist Review Process

### Pass 1: Critical (Blocking)

Issues here are merge blockers. Check every item:

- [ ] SQL queries parameterized (no `fmt.Sprintf` into queries)
- [ ] Race conditions: shared state protected or documented as safe
- [ ] Error handling: every error checked, wrapped with context
- [ ] Input validation: all user input validated server-side
- [ ] Resource cleanup: every open/acquire has a matching defer close
- [ ] No panics in library code (panics only in main/CLI entry)

### Pass 2: Specialist Reviews

Run each specialist lens — full checklists in [roles-and-perspectives](../roles-and-perspectives/SKILL.md).

**Testing** (reference [comprehensive-testing](../comprehensive-testing/SKILL.md)):

- [ ] Happy path, error path, and edge cases tested
- [ ] New public API has at least one test per exported function
- [ ] Tests are deterministic (no flake patterns)
- [ ] Existing tests still pass: `go test -race ./...`

**Security** (reference [security-review](../security-review/SKILL.md)):

- [ ] Does this change touch user input, auth, or I/O?
- [ ] Secrets excluded from logs and error messages?
- [ ] File paths validated (no traversal)?

**Performance**:

- [ ] No N+1 query patterns introduced
- [ ] No unbounded memory allocations (loading all rows, etc.)
- [ ] Index coverage for new queries verified

**Maintainability**:

- [ ] Names descriptive and consistent
- [ ] Code DRY without over-abstraction
- [ ] Non-obvious decisions explained in comments (why, not what)
- [ ] Doc comments on all exported symbols

**API Contract**:

- [ ] Public API changes are backward-compatible (or versioned)
- [ ] Error types and messages are part of the contract
- [ ] Breaking changes documented in CHANGELOG

### Pass 3: Adversarial (Red Team)

Invoke [red-team-review](../red-team-review/SKILL.md) for:

- [ ] Happy path attacks (what if the DB is slow? input is huge?)
- [ ] Silent failure detection (swallowed errors, partial writes)
- [ ] Trust assumption exploitation (frontend-only validation)
- [ ] Edge case breaking (nil, empty, max values, double-submit)
- [ ] Go-specific: race detector, goroutine leaks, channel deadlocks
- [ ] SQLite-specific: WAL issues, busy timeout, concurrent writes

### Pass 4: Verification (Zero-Knowledge Handoff)

For significant changes, invoke [zero-knowledge-handoff](../zero-knowledge-handoff/SKILL.md):

- [ ] Can a fresh reviewer understand the change from code alone?
- [ ] Are all assumptions documented or validated in code?
- [ ] Are error messages helpful for debugging?
- [ ] Does the "new developer test" pass?

---

## Auto-Fix vs Ask-Human Heuristic

**Auto-fix** (agent can fix without asking):

- Formatting issues (`gofmt`, `goimports`)
- Missing error wrapping context
- Missing `defer close` for opened resources
- Unused imports or variables
- Missing doc comments on exported symbols

**Ask human** (present options, let user decide):

- Architecture changes (new packages, new interfaces)
- Behavior changes (different error handling strategy)
- Performance tradeoffs (caching strategy, index changes)
- Security policy decisions (auth model, input validation rules)
- Removing or deprecating public API

---

## Suppression List

These patterns are known false positives. Do not flag:

- `_ = file.Close()` after read-only operations (close errors irrelevant on read-only handles)
- `//nolint` directives with documented justification
- Test files using `t.Fatal` instead of error returns
- Generated code (files with `// Code generated` header)

---

## Final Checklist

- [ ] All errors checked (no `_` discards on write paths)
- [ ] Tests pass: `go test -race ./...`
- [ ] Formatted: `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 gofmt -w`
      then `git ls-files -z -- '*.go' ':(exclude)vendor/**' ':(exclude)web/node_modules/**' | xargs -0 goimports -w`
- [ ] No hardcoded paths or secrets
- [ ] Doc comments on exported symbols
- [ ] No unnecessary dependencies added
- [ ] CHANGELOG / README updated if user-facing behavior changed
- [ ] `make changelog-check` passes when user-facing behavior changed
- [ ] All mandatory gates pass (see [mandatory-gates](../mandatory-gates/SKILL.md))

---

## Related Skills

- [security-review](../security-review/SKILL.md)
- [red-team-review](../red-team-review/SKILL.md)
- [zero-knowledge-handoff](../zero-knowledge-handoff/SKILL.md)
- [comprehensive-testing](../comprehensive-testing/SKILL.md)
- [roles-and-perspectives](../roles-and-perspectives/SKILL.md)
- [mandatory-gates](../mandatory-gates/SKILL.md)
- [validate-before-commit](../validate-before-commit/SKILL.md)
- [create-test](../create-test/SKILL.md)
