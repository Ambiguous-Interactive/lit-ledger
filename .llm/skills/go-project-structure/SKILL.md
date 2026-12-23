---
name: "go-project-structure"
description: "Organizing Go packages and modules"
metadata:
  trigger: "project, structure, package, module, organization"
  category: "feature"
---

# Skill: Go Project Structure

**Trigger**: When organizing Go packages, creating new modules, or
restructuring the project.

---

## When to Use

- Creating a new Go package
- Deciding where to place new code
- Restructuring existing packages

## When NOT to Use

- For individual file creation (use create-go-file)

---

## Package Organization Principles

1. **Group by domain, not by type** — prefer `catalog/` over
   `models/`, `handlers/`, `services/`
2. **Keep packages small and focused** — one responsibility per package
3. **Avoid circular dependencies** — use interfaces at boundaries
4. **Internal packages** — use `internal/` for implementation details
5. **Package name = directory name** — always

## Recommended Layout

```text
cmd/                       # Application entry points
  lit-ledger/            # Main binary
    main.go
internal/                  # Private application code
  catalog/                 # Book catalog domain
  borrowing/               # Borrowing/lending domain
  storage/                 # Persistence layer
pkg/                       # Public library code (if any)
scripts/                   # Build and automation scripts
```

## Interface Placement

Define interfaces where they're **consumed**, not where implemented:

```go
// In the borrowing package (consumer)
type BookLookup interface {
    FindByISBN(isbn string) (*Book, error)
}

// In the catalog package (implementation)
type Catalog struct { /* ... */ }
func (c *Catalog) FindByISBN(isbn string) (*Book, error) { /* ... */ }
```

---

## Related Skills

- [create-go-file](../create-go-file/SKILL.md)
- [go-error-handling](../go-error-handling/SKILL.md)
