# Skill: Investigate & Debug

<!-- trigger: debug, investigate, bug, error, failure, broken | Concrete decision tree for debugging | Core -->

**Trigger**: When diagnosing a bug, test failure, or unexpected behavior.

---

## When to Use

- A test is failing and the cause is unknown
- Runtime error or unexpected behavior reported
- Build or CI failure to diagnose

## When NOT to Use

- You already know the fix — just fix it
- Feature requests or new development

---

## Core Rule

**NO FIXES WITHOUT ROOT CAUSE INVESTIGATION FIRST.**

Do not propose, apply, or suggest a fix until you can explain WHY the
bug exists. Fixing symptoms creates new bugs. If you cannot explain
the root cause, you do not understand the bug yet.

---

## Structured Investigation Phases

### Phase 1: Symptoms

Gather all observable evidence before forming any hypothesis:

- [ ] Exact error message and stack trace
- [ ] Steps to reproduce (or evidence that it is intermittent)
- [ ] When it started (check `git log` for recent changes)
- [ ] What environment it occurs in (OS, Go version, SQLite version)
- [ ] What data triggers the failure

```bash
# Write a failing test FIRST -- this is your anchor
go test -v -run TestReproduceBug ./package/...
```

### Phase 2: Hypotheses

Form up to 3 specific, testable hypotheses:

1. Hypothesis A: [specific claim about what is wrong]
2. Hypothesis B: [alternative explanation]
3. Hypothesis C: [least likely but possible]

Each hypothesis must predict an observable outcome that
distinguishes it from the others.

### Phase 3: Evidence

Test each hypothesis with targeted investigation:

- [ ] Read the code path that the error traverses
- [ ] Check recent changes: `git log -10 --oneline -- <file>`
- [ ] Check inputs: what data triggers the failing path?
- [ ] Add targeted logging or use `dlv` to inspect state
- [ ] Eliminate hypotheses one at a time with evidence

### Phase 4: Root Cause

State the root cause clearly:

```text
Root cause: [specific mechanism that causes the failure]
Evidence: [what confirmed this and eliminated alternatives]
Scope: [what other code paths are affected by the same issue]
```

If you cannot state the root cause, return to Phase 2 with new
hypotheses. Do NOT proceed to fixing.

### Phase 5: Fix

Apply the minimal correct fix:

- [ ] Fix targets the root cause, not the symptom
- [ ] Write a test that fails before the fix, passes after
- [ ] Check for the same bug elsewhere:
  [apply-completeness](./apply-completeness.md)
- [ ] Module scope freeze: only touch modules affected by the bug

### Phase 6: Verify

Confirm the fix is correct and complete:

- [ ] The reproducer test passes
- [ ] `go test -race ./...` passes (full suite, race detector)
- [ ] No new test failures introduced
- [ ] The fix does not change unrelated behavior

---

## Three-Strike Rule

If 3 hypotheses fail to explain the bug:

1. **Stop.** Do not form a 4th hypothesis without new information
2. **Summarize** what was tried and what was observed
3. **Escalate** to the user with:
   - The 3 hypotheses tested and evidence against each
   - What additional information or access would help
   - Suggested next steps (different tool, expert consult, etc.)

Bad work is worse than no work. Escalation is not failure.

---

## Module Scope Freeze

During investigation, do NOT touch unrelated code:

- Only modify files in the affected module/package
- Do not "clean up" adjacent code while debugging
- Do not refactor as part of a bug fix
- If you find unrelated issues, note them separately

---

## Mandatory Regression Test

Every bug fix MUST include a regression test:

```go
func TestBugfix_DescriptiveNameOfIssue(t *testing.T) {
    // This test reproduces the bug fixed in [commit/issue].
    // Setup: conditions that triggered the original bug
    // Act: the operation that failed
    // Assert: the correct behavior after the fix
}
```

---

## Debugging Commands

```bash
# Recent changes to a file
git log -10 --oneline -- path/to/file.go

# Run a single test with verbose output
go test -v -run TestName ./package/...

# Run with race detector
go test -race ./...

# Check what a function does
go doc ./package.FunctionName

# Delve debugger (if available)
dlv test ./package -- -test.run TestName

# SQLite debugging
sqlite3 database.db "PRAGMA integrity_check;"
sqlite3 database.db "PRAGMA journal_mode;"
```

## Common Pitfalls

| Symptom                           | Likely Cause                                   |
| --------------------------------- | ---------------------------------------------- |
| `nil pointer dereference`         | Unchecked error return, missing nil guard      |
| `index out of range`              | Empty slice assumption, off-by-one             |
| Test passes alone, fails in batch | Shared state, missing `t.Parallel()` isolation |
| Flaky test                        | Race condition, time dependency, external I/O  |
| `context deadline exceeded`       | Missing timeout, slow dependency               |
| `database is locked`              | WAL mode off, missing busy timeout, long txn   |
| `SQLITE_BUSY`                     | Concurrent writes without retry logic          |

## Anti-Patterns

- Fixing the symptom without understanding the cause
- Proposing a fix before reading the surrounding code
- Each fix reveals a new problem elsewhere (you're not at the root)
- Changing multiple things at once (cannot isolate what helped)
- Skipping the regression test ("it's obvious it works now")

---

## Related Skills

- [search-codebase](./search-codebase.md)
- [review-code-changes](./review-code-changes.md)
- [apply-completeness](./apply-completeness.md)
