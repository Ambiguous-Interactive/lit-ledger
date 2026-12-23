---
name: "go-error-handling"
description: "Error wrapping, sentinel errors, custom types"
metadata:
  trigger: "error, errors, error-handling, wrapping, sentinel"
  category: "feature"
---

# Skill: Go Error Handling

**Trigger**: When implementing error handling patterns in Go code.

---

## When to Use

- Defining new error types or sentinel errors
- Wrapping errors with context
- Choosing between error strategies

## When NOT to Use

- Simple error checks (just use `if err != nil`)

---

## Error Wrapping

Always add context when propagating errors:

```go
result, err := db.Query(query)
if err != nil {
    return fmt.Errorf("querying books by author %q: %w", author, err)
}
```

## Sentinel Errors

Define package-level errors for expected conditions:

```go
var (
    ErrNotFound    = errors.New("not found")
    ErrDuplicate   = errors.New("duplicate entry")
    ErrInvalidISBN = errors.New("invalid ISBN")
)
```

Check with `errors.Is`:

```go
if errors.Is(err, catalog.ErrNotFound) {
    // handle not found
}
```

## Custom Error Types

Use when errors need structured data:

```go
type ValidationError struct {
    Field   string
    Message string
}

func (e *ValidationError) Error() string {
    return fmt.Sprintf("validation: %s: %s", e.Field, e.Message)
}
```

Check with `errors.As`:

```go
var ve *ValidationError
if errors.As(err, &ve) {
    log.Printf("field %s: %s", ve.Field, ve.Message)
}
```

## Rules

1. **Never ignore errors** — no `_` for error returns
2. **Wrap with `%w`** to preserve the error chain
3. **Add context** — which operation failed and with what input
4. **Use sentinel errors** for expected, recoverable conditions
5. **Use custom types** when callers need structured error data
6. **Never panic** in library code

## One-use operations

Before committing a write that consumes an invitation or rotates a session, make
sure the response needs no further fallible database reads. Return the committed
grant and session details from the write path when the transaction already has
them. Test a read failure and check which credential the caller can still use.
See the [invitation redemption regression](https://github.com/Ambiguous-Interactive/lit-ledger-archive/blob/main/progress/session-212-invitation-redemption.md).

---

## Related Skills

- [defensive-programming](../defensive-programming/SKILL.md)
- [create-go-file](../create-go-file/SKILL.md)
