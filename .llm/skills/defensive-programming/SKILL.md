---
name: "defensive-programming"
description: "ALL code - handle errors gracefully, never panic"
metadata:
  trigger: "defensive, error-handling, safety, robust"
  category: "core"
---

# Skill: Defensive Programming

**Trigger**: When writing any code — always handle errors gracefully.

---

## When to Use

- ALL code, always
- Especially at system boundaries (I/O, network, user input)

## When NOT to Use

- Never skip this — defensive programming is always applicable

---

## Go Patterns

### Always Check Errors

```go
// WRONG
result, _ := someFunction()

// RIGHT
result, err := someFunction()
if err != nil {
    return fmt.Errorf("context: %w", err)
}
```

### Validate Inputs at Boundaries

```go
func AddBook(title string, pages int) error {
    if title == "" {
        return fmt.Errorf("title cannot be empty")
    }
    if pages <= 0 {
        return fmt.Errorf("pages must be positive, got %d", pages)
    }
    // ... proceed
}
```

### Never Panic in Libraries

`Must*` patterns ARE acceptable for compile-time constants and
package-level initialization (e.g., `regexp.MustCompile` with a string
literal). NEVER use `Must*` for runtime/user input.

```go
// WRONG — panics on user input
func MustParse(s string) Book {
    b, err := Parse(s)
    if err != nil {
        panic(err)
    }
    return b
}

// RIGHT — return error to caller for runtime input
func Parse(s string) (Book, error) {
    // ...
}

// ACCEPTABLE — compile-time constant, runs once at init
var isbnPattern = regexp.MustCompile(`^\d{3}-\d{10}$`)
```

### Use defer for Cleanup

```go
f, err := os.Open(path)
if err != nil {
    return fmt.Errorf("opening %s: %w", path, err)
}
defer f.Close()
```

## Python Patterns

### Specific Exception Handling

```python
# WRONG
try:
    result = process(data)
except:
    pass

# RIGHT
try:
    result = process(data)
except ValueError as e:
    logger.error("Invalid data: %s", e)
    raise
```

---

See [go-error-handling](../go-error-handling/SKILL.md) for the canonical error handling patterns.

## Related Skills

- [go-error-handling](../go-error-handling/SKILL.md)
- [create-test](../create-test/SKILL.md)
