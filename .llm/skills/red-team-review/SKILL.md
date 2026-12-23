---
name: "red-team-review"
description: "Adversarial review that attacks happy paths and finds what other reviewers missed"
metadata:
  trigger: "red-team, adversarial, attack, break, exploit"
  category: "core"
---

**Trigger**: When you need an adversarial review pass that actively
tries to break the code, exploit assumptions, and find silent failures.

---

## When to Use

- As Pass 3 of [review-code-changes](../review-code-changes/SKILL.md)
- Before shipping any user-facing or data-mutating change
- When asked for a "deep review" or "adversarial review"
- After a production incident to audit related code paths

## When NOT to Use

- Trivial formatting or documentation-only changes
- When the code has not passed basic correctness review first

---

## Attack Vectors

### 1. Attack Happy Paths

Ask "what if this goes wrong?" for every assumption:

- [ ] What if the database is slow (>5s query)?
- [ ] What if the input is unexpectedly large (10MB string, 100k rows)?
- [ ] What if 50 concurrent requests hit this endpoint simultaneously?
- [ ] What if the filesystem is full or read-only?
- [ ] What if the network call times out or returns garbage?
- [ ] What if this runs on first launch with zero data?

### 2. Find Silent Failures

Look for code that fails without anyone noticing:

- [ ] Errors swallowed with `_ = someFunc()` or empty `if err != nil`
- [ ] Partial completions (wrote to DB but failed to send response)
- [ ] Inconsistent state (updated table A but not table B)
- [ ] Goroutines that panic silently (no recover, no logging)
- [ ] Deferred closes that ignore errors on write paths
- [ ] `log.Println` used where the caller needs an error returned

### 3. Exploit Trust Assumptions

Find places where the code trusts input it should not:

- [ ] Frontend-only validation with no server-side check
- [ ] Config values used without validation or defaults
- [ ] File paths not sanitized (`../../../etc/passwd`)
- [ ] SQL built with `fmt.Sprintf` instead of parameterized queries
- [ ] User-controlled values in log messages (log injection)
- [ ] HTTP headers or cookies used without validation

### 4. Break Edge Cases

Test boundary conditions systematically:

- [ ] Zero, one, max-int, negative values
- [ ] Empty string, nil, whitespace-only string
- [ ] Unicode edge cases (RTL, zero-width, emoji, 4-byte chars)
- [ ] First-run / empty database scenario
- [ ] Double-submit / duplicate request
- [ ] Clock skew (time.Now() across midnight, DST, leap second)

### 5. Cross-Cutting Concerns

Find issues that span module boundaries:

- [ ] Does this change break any callers or consumers?
- [ ] Are integration boundaries tested (not just unit tests)?
- [ ] Does the error message help the user fix the problem?
- [ ] Are metrics, logs, and traces consistent after this change?
- [ ] Does the migration work forward AND backward?

---

## Go-Specific Attacks

- [ ] Run `go test -race ./...` -- are there data races?
- [ ] Check for goroutine leaks: is every goroutine guaranteed to exit?
- [ ] Check channel operations: can any channel deadlock or block forever?
- [ ] Check `sync.Mutex` usage: is there a lock/unlock mismatch path?
- [ ] Check `context.Context`: is cancellation propagated correctly?
- [ ] Check `defer` ordering: are defers in the correct LIFO order?
- [ ] Check interface nil: `var x MyInterface = (*MyStruct)(nil)` is
      not `== nil`

## SQLite-Specific Attacks

- [ ] WAL mode: can a long-running reader block checkpointing?
- [ ] Busy timeout: what happens when `SQLITE_BUSY` is returned?
- [ ] Concurrent writes: does the code handle write contention?
- [ ] Schema migrations: what if the migration fails halfway?
- [ ] Transaction scope: is the transaction too broad (holding locks)?
- [ ] Foreign keys: are they enabled (`PRAGMA foreign_keys = ON`)?
- [ ] Integer overflow: SQLite integers are 64-bit, Go `int` may differ

---

## Output Format

For each finding, report:

```text
[SEVERITY] Category: Description
  Location: file:line
  Attack: How to trigger the failure
  Impact: What happens when it fails
  Fix: Concrete remediation (or "needs design discussion")
```

Severity levels:

- **CRITICAL**: Data loss, security vulnerability, or crash
- **HIGH**: Silent failure, inconsistent state, or resource leak
- **MEDIUM**: Poor error handling, missing validation, degraded UX
- **LOW**: Code smell, minor edge case, improvement opportunity

---

## Related Skills

- [review-code-changes](../review-code-changes/SKILL.md)
- [security-review](../security-review/SKILL.md)
- [go-concurrency](../go-concurrency/SKILL.md)
- [investigate-debug](../investigate-debug/SKILL.md)
