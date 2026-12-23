---
name: "create-test"
description: "Writing or modifying test files"
metadata:
  trigger: "test, testing, unit-test, create-test"
  category: "core"
---

# Skill: Create Test

**Trigger**: When writing new tests or modifying existing test files.

---

## When to Use

- Creating tests for new functionality
- Adding test cases to existing tests
- Fixing broken tests

## When NOT to Use

- Running tests only (just use `go test ./...`)

---

## Go Test Template

```go
package <packagename>_test

import (
    "testing"
)

func TestFunctionName(t *testing.T) {
    tests := []struct {
        name     string
        input    InputType
        want     OutputType
        wantErr  bool
    }{
        {
            name:     "valid input",
            input:    validInput,
            want:     expectedOutput,
        },
        {
            name:    "invalid input",
            input:   invalidInput,
            wantErr: true,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got, err := FunctionName(tt.input)
            if (err != nil) != tt.wantErr {
                t.Errorf("error = %v, wantErr %v", err, tt.wantErr)
                return
            }
            if got != tt.want {
                t.Errorf("got %v, want %v", got, tt.want)
            }
        })
    }
}
```

See [go-testing-patterns](../go-testing-patterns/SKILL.md) for the canonical test structure.

## Rules

1. **Table-driven tests** — use `[]struct` with `t.Run` subtests
2. **Test file naming** — `foo.go` → `foo_test.go`
3. **Package** — use `_test` suffix for black-box testing
4. **Test function naming** — `TestTypeName_MethodName` or
   `TestFunctionName`
5. **No test helpers without `t.Helper()`** — always mark helpers
6. **Check errors explicitly** — never ignore returned errors
7. **Use `t.Parallel()`** where safe for faster test runs

## Source-Level Contract Tests (Narrow Exemptions Only)

Contract tests that scan Go source MUST use AST + token positions (rule 17),
resolve package names via `testutil.ImportLocalNames` (rule 19), and walk via
`testutil.WalkGoSourceFiles` (rule 23).

When a real false positive needs exempting, exempt the **narrow shape**, never
a whole file. A whole-file skip hides every _future_ violation added to that
file — the contract quietly stops protecting it (rule 59).

- ❌ `if filepath.Base(path) == "foo.go" { continue }` — whole-file skip; banned
  by `TestContractTestsDoNotWholeFileSkip`. The `!=` only-this-file and bare
  `path == "foo.go"` forms are equally banned.
- ✅ Function-level `(path,func)` map — new functions in the same file stay
  covered. See `stat_before_open_contract_test.go`.
- ✅ Token-position range — exempt only `[fn.Pos(), fn.End())` of the one
  sanctioned helper. See `serializable_tx_contract_test.go`.
- ✅ Snippet allowlist with **stale-entry detection** — fail when any entry
  matches nothing. See `sql_limit_order_contract_test.go`.

Don't scope a scan to one located function's body either: anchor to a stable
call seam scanned across the whole package (e.g. `validateHostBindPath`), so a
read in a callee is still covered. Carry a detector unit test (in-memory source,
exact violation counts) so a refactor can't silently disarm the contract.

## After Creating

```bash
go test ./... -v -count=1
```

---

## Related Skills

- [go-testing-patterns](../go-testing-patterns/SKILL.md)
- [create-go-file](../create-go-file/SKILL.md)
