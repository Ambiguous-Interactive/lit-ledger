# Skill: Create Test

<!-- trigger: test, testing, unit-test, create-test | Writing or modifying test files | Core -->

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

See [go-testing-patterns](./go-testing-patterns.md) for the canonical test structure.

## Rules

1. **Table-driven tests** — use `[]struct` with `t.Run` subtests
2. **Test file naming** — `foo.go` → `foo_test.go`
3. **Package** — use `_test` suffix for black-box testing
4. **Test function naming** — `TestTypeName_MethodName` or
   `TestFunctionName`
5. **No test helpers without `t.Helper()`** — always mark helpers
6. **Check errors explicitly** — never ignore returned errors
7. **Use `t.Parallel()`** where safe for faster test runs

## After Creating

```bash
go test ./... -v -count=1
```

---

## Related Skills

- [go-testing-patterns](./go-testing-patterns.md)
- [create-go-file](./create-go-file.md)
