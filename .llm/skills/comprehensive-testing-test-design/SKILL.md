---
name: "comprehensive-testing-test-design"
description: "Test design hygiene for the multi-tier strategy: the canonical table-driven test structure with required fields and extreme inputs, SQLite-specific testing checklist (transactions, WAL, SQLITE_BUSY, migrations, integrity_check, per-test DBs), and anti-flake patterns mapping flaky constructs to deterministic fixes. Use when structuring tests or eliminating flaky tests."
metadata:
  trigger: "table-driven tests, test table structure, wantErr, sqlite testing, SQLITE_BUSY, integrity_check, goleak, anti-flake, time.Sleep in tests, t.Setenv, t.TempDir"
  category: "feature"
---

# Skill: Comprehensive Testing — Test Design

Child of [comprehensive-testing](SKILL.md); tiers 1-5 and the
fuzz/property tiers live in the parent and in
[comprehensive-testing-fuzz-property](../comprehensive-testing-fuzz-property/SKILL.md).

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

## SQLite-Specific Testing

- [ ] Test transaction isolation: concurrent reads during write
- [ ] Test WAL mode behavior under load
- [ ] Test busy handler retry logic (simulate SQLITE_BUSY)
- [ ] Test schema migration up and down paths
- [ ] Test foreign key constraint enforcement
- [ ] Test with `PRAGMA integrity_check` after data operations
- [ ] Use separate test databases (`:memory:` or temp file per test)
- [ ] Clean up: close DB connections in `t.Cleanup()`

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

## Related Skills

- [comprehensive-testing](SKILL.md) — parent skill: the 7-tier strategy.
- [go-testing-patterns](../go-testing-patterns/SKILL.md) — canonical
  test structure.
- [go-sqlite](../go-sqlite/SKILL.md) — driver, PRAGMAs, connection
  pooling.
- [go-sqlite-operations](../go-sqlite-operations/SKILL.md) — schema,
  types, indexing, backups.
