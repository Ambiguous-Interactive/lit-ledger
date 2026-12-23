---
name: "investigate-debug-toolkit"
description: "Debugging command reference, common pitfall symptom/cause table, anti-pattern list, and the mandatory regression test template for every bug fix"
metadata:
  trigger: "debugging commands, dlv, delve, git log debug, common pitfalls, nil pointer, flaky test, SQLITE_BUSY, regression test template"
  category: "core"
---

# Skill: Investigate & Debug — Toolkit

Parent skill: [investigate-debug](../investigate-debug/SKILL.md)

**Trigger**: When picking debugging commands, recognizing common failure
symptoms, or writing the regression test for a fix.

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
