# Skill: Search Codebase

<!-- trigger: search, find, grep, locate, codebase | Finding code, files, or patterns | Core -->

**Trigger**: When looking for code, files, or patterns in the repository.

---

## When to Use

- Finding where a function/type is defined or used
- Searching for patterns across the codebase
- Understanding code structure before making changes

## When NOT to Use

- When you already know the exact file and location

---

## Preferred Tools

| Task                    | Tool       | Example                        |
| ----------------------- | ---------- | ------------------------------ |
| Text search             | `rg`       | `rg "pattern" --type go`       |
| File search             | `fd`       | `fd "book" --extension go`     |
| Go symbol lookup        | `go doc`   | `go doc ./catalog.Book`        |
| File viewing            | `bat`      | `bat --paging=never file.go`   |

## Fallbacks

If preferred tools aren't available:

| Preferred | Fallback              |
| --------- | --------------------- |
| `rg`      | `grep -rn`            |
| `fd`      | `find . -name`        |
| `bat`     | `cat`                 |

## Search Patterns

```bash
# Find all usages of a type
rg "Book" --type go

# Find function definitions
rg "^func.*AddBook" --type go

# Find files by name
fd "book" --extension go

# Find TODOs
rg "TODO|FIXME|HACK" --type go
```

---

## Related Skills

- [review-code-changes](./review-code-changes.md)
