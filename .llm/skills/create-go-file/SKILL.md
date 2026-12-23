---
name: "create-go-file"
description: "Creating any new .go file"
metadata:
  trigger: "go, new-file, create-file, golang"
  category: "core"
---

# Skill: Create Go File

**Trigger**: When creating any new `.go` source file.

---

## When to Use

- Creating a new Go source file
- Creating a new Go test file
- Adding a new package

## When NOT to Use

- Editing existing Go files (just edit them directly)
- Creating non-Go files

---

## File Template

```go
package <packagename>

// TypeName does X.
type TypeName struct {
    field Type
}
```

## Rules

1. **Package name matches directory** — `catalog/` → `package catalog`
2. **One primary type per file** — file name matches the type
   (`book.go` contains `type Book struct`)
3. **Exported names get doc comments** — `// FuncName does X.`
4. **Use goimports** — run immediately after creating:
   `goimports -w <file>`
5. **Create test file** — for `book.go`, create `book_test.go`
6. **Error types** — use `fmt.Errorf` with `%w` for wrapping
   (see [go-error-handling](../go-error-handling/SKILL.md) for the canonical error handling patterns)
7. **No init() functions** unless truly necessary
8. **Interfaces** — define where they're consumed, not where
   they're implemented

## After Creating

```bash
goimports -w <new-file>
go vet ./...
```

---

## Related Skills

- [create-test](../create-test/SKILL.md)
- [go-project-structure](../go-project-structure/SKILL.md)
- [defensive-programming](../defensive-programming/SKILL.md)
