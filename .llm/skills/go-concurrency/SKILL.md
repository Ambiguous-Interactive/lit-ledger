---
name: "go-concurrency"
description: "Race conditions, mutex, channels, goroutine safety"
metadata:
  trigger: "concurrency, goroutine, mutex, channel, race, sync"
  category: "feature"
---

# Skill: Go Concurrency

**Trigger**: When writing or reviewing concurrent Go code.

---

## When to Use

- Launching goroutines
- Sharing data between goroutines
- Using channels, mutexes, or sync primitives
- Reviewing code for race conditions

## When NOT to Use

- Single-goroutine, sequential code

---

## Rules

1. **Never share mutable state without synchronization**
2. **Prefer channels for communication, mutexes for state protection**
3. **Always run `go test -race` before landing concurrent code**
4. **Every goroutine must have a clear shutdown path**

## Channel Patterns

```go
// Fan-out with errgroup (`golang.org/x/sync/errgroup`):
// distribute work with error propagation
func process(ctx context.Context, items []Item) error {
    g, ctx := errgroup.WithContext(ctx)
    for _, item := range items {
        g.Go(func() error {
            return handle(ctx, item)
        })
    }
    return g.Wait()
}
```

## Mutex Patterns

```go
type SafeCache struct {
    mu    sync.RWMutex
    items map[string]Item
}

func (c *SafeCache) Get(key string) (Item, bool) {
    c.mu.RLock()
    defer c.mu.RUnlock()
    item, ok := c.items[key]
    return item, ok
}

func (c *SafeCache) Set(key string, item Item) {
    c.mu.Lock()
    defer c.mu.Unlock()
    c.items[key] = item
}
```

## Common Race Conditions

| Pattern                    | Problem                              | Fix                          |
| -------------------------- | ------------------------------------ | ---------------------------- |
| Loop variable capture      | Goroutine reads stale `i`            | Use parameter or Go 1.22+    |
| Map concurrent write       | `fatal error: concurrent map writes` | `sync.RWMutex` or `sync.Map` |
| Slice append in goroutines | Data corruption                      | Collect via channel or mutex |
| Check-then-act             | TOCTOU race                          | Hold lock across both ops    |

## Goroutine Lifecycle

```go
// Always ensure goroutines can exit
func worker(ctx context.Context, ch <-chan Job) {
    for {
        select {
        case <-ctx.Done():
            return
        case job, ok := <-ch:
            if !ok {
                return
            }
            process(job)
        }
    }
}
```

## Testing Concurrent Code

```bash
# Always run the race detector
go test -race ./...

# Stress-test for flaky races
go test -race -count=10 ./package/...
```

---

## Related Skills

- [go-testing-patterns](../go-testing-patterns/SKILL.md)
- [defensive-programming](../defensive-programming/SKILL.md)
