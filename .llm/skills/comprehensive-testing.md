# Skill: Comprehensive Testing

<!-- trigger: testing-strategy, comprehensive-test, fuzz, property-test, edge-case | Multi-tier testing strategy: positive, negative, edge, concurrency, fuzz, property-based | Feature -->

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

### Tier 6: Fuzz Testing

Automated input generation for crash discovery:

```go
func FuzzParseInput(f *testing.F) {
    // Seed corpus with known-good and edge-case inputs
    f.Add("valid input")
    f.Add("")
    f.Add(strings.Repeat("a", 10000))

    f.Fuzz(func(t *testing.T, input string) {
        result, err := ParseInput(input)
        if err != nil {
            return // errors are acceptable, panics are not
        }
        // Verify invariants on successful parse
        if result.ID == "" {
            t.Error("successful parse must produce non-empty ID")
        }
    })
}
```

- [ ] Seed corpus includes valid, empty, and large inputs
- [ ] Fuzz target checks invariants, not specific values
- [ ] No panics, no nil dereferences, no infinite loops
- [ ] Run: `go test -fuzz=FuzzParseInput -fuzztime=30s`

### Tier 7: Property-Based Testing

Test invariants that must hold for all inputs (using `rapid` library — `pgregory.net/rapid`):

```go
func TestSortedOutput(t *testing.T) {
    rapid.Check(t, func(t *rapid.T) {
        input := rapid.SliceOf(rapid.Int()).Draw(t, "input")
        result := SortInts(input)

        // Property: output length equals input length
        if len(result) != len(input) {
            t.Fatalf("length changed: %d -> %d", len(input), len(result))
        }
        // Property: output is sorted
        for i := 1; i < len(result); i++ {
            if result[i] < result[i-1] {
                t.Fatal("not sorted")
            }
        }
    })
}
```

- [ ] Identify invariants: what must ALWAYS be true?
- [ ] Use generators for realistic random inputs
- [ ] Test round-trip properties (encode/decode, serialize/deserialize)
- [ ] Test idempotency (applying twice equals applying once)

---

## Table-Driven Test Structure

Every test case must have these fields:

```go
tests := []struct {
    name    string      // descriptive, unique name
    input   InputType   // the input being tested
    want    OutputType  // expected output (zero value if error expected)
    wantErr bool        // whether an error is expected
    errMsg  string      // substring of expected error message (if wantErr)
}{
    {name: "valid book", input: validBook, want: expectedResult},
    {name: "empty title", input: emptyTitle, wantErr: true, errMsg: "title required"},
    {name: "max length title", input: maxTitle, want: truncatedResult},
    {name: "nil input", input: nil, wantErr: true, errMsg: "nil input"},
}
```

Include extreme inputs in every table:

- Minimum valid input
- Maximum valid input
- Just-past-boundary invalid input
- Unicode and special characters
- Very large input (stress test)

---

## SQLite-Specific Testing

- [ ] Test transaction isolation: concurrent reads during write
- [ ] Test WAL mode behavior under load
- [ ] Test busy handler retry logic (simulate SQLITE_BUSY)
- [ ] Test schema migration up and down paths
- [ ] Test foreign key constraint enforcement
- [ ] Test with `PRAGMA integrity_check` after data operations
- [ ] Use separate test databases (`:memory:` or temp file per test)
- [ ] Clean up: close DB connections in `t.Cleanup()`

---

## Anti-Flake Patterns

Tests must be deterministic. These patterns prevent flaky tests:

| Anti-Pattern                | Fix                                          |
| --------------------------- | -------------------------------------------- |
| `time.Sleep(100ms)`         | Use channels, sync.WaitGroup, or polling     |
| `time.Now()` in assertions  | Inject a clock interface                     |
| Random ordering assumptions | Sort before comparing or use `ElementsMatch` |
| Shared test database        | Use `t.TempDir()` or `:memory:` per test     |
| Port conflicts              | Use `net.Listen(":0")` for random port       |
| Env var dependencies        | Set and restore in `t.Setenv()` (Go 1.17+)   |
| `os.Exit` in tested code    | Restructure to return errors instead         |

---

See [go-testing-patterns](./go-testing-patterns.md) for the canonical test structure.

## Related Skills

- [go-testing-patterns](./go-testing-patterns.md)
- [create-test](./create-test.md)
- [go-concurrency](./go-concurrency.md)
- [go-sqlite](./go-sqlite.md)
- [go-sqlite-operations](./go-sqlite-operations.md)
