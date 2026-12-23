---
name: "go-testing-patterns"
description: "Table-driven tests, mocks, test helpers"
metadata:
  trigger: "test-patterns, table-driven, mock, testify, benchmark"
  category: "feature"
---

# Skill: Go Testing Patterns

**Trigger**: When implementing advanced testing patterns in Go.

---

## When to Use

- Writing table-driven tests
- Creating test helpers and fixtures
- Setting up mocks or fakes
- Writing benchmarks
- Writing DB repository contract tests — isolate contract rows from seed/other data in `List()` assertions (filter by prefix or offset by a pre-insert baseline; see Go Code Rule 32)

## When NOT to Use

- Basic test creation (use create-test)

---

## Table-Driven Tests

The standard pattern for Go tests:

```go
func TestParseISBN(t *testing.T) {
    tests := []struct {
        name    string
        input   string
        want    ISBN
        wantErr bool
    }{
        {name: "valid ISBN-13", input: "978-0-306-40615-7", want: isbn13},
        {name: "valid ISBN-10", input: "0-306-40615-2", want: isbn10},
        {name: "empty string", input: "", wantErr: true},
        {name: "too short", input: "123", wantErr: true},
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            got, err := ParseISBN(tt.input)
            if (err != nil) != tt.wantErr {
                t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
            }
            if !tt.wantErr && got != tt.want {
                t.Errorf("got %v, want %v", got, tt.want)
            }
        })
    }
}
```

## Test Helpers

Always mark helpers with `t.Helper()`:

```go
func newTestCatalog(t *testing.T) *Catalog {
    t.Helper()
    c, err := NewCatalog(t.TempDir())
    if err != nil {
        t.Fatalf("creating test catalog: %v", err)
    }
    return c
}
```

## Parallel Tests

Use `t.Parallel()` for independent tests:

```go
func TestConcurrentAccess(t *testing.T) {
    t.Parallel()
    // test body
}
```

## Benchmarks

```go
func BenchmarkSearch(b *testing.B) {
    catalog := setupBenchmarkCatalog(b)
    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        catalog.Search("golang")
    }
}
```

## Benchmark Patterns

Use sub-benchmarks to compare implementations:

```go
func BenchmarkLookup(b *testing.B) {
    catalog := setupBenchmarkCatalog(b)
    for _, size := range []int{10, 100, 1000} {
        b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
            b.ReportAllocs()
            b.ResetTimer()
            for i := 0; i < b.N; i++ {
                catalog.SearchN("golang", size)
            }
        })
    }
}
```

Run benchmarks: `go test -bench=. -benchmem ./...`

---

## Related Skills

- [create-test](../create-test/SKILL.md)
- [go-concurrency](../go-concurrency/SKILL.md)
- [go-error-handling](../go-error-handling/SKILL.md)
