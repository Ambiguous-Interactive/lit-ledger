---
name: "synctest-patterns-conversion"
description: "Before/after recipes for converting flaky timing tests to testing/synctest — time.Sleep+assert loops and eventually-poll loops become deterministic synctest.Wait + channel reads under a fake clock"
metadata:
  trigger: "conversion recipe, time.Sleep test, eventually loop, polling loop, flaky timing test, synctest.Wait, fake clock, deterministic test"
  category: "feature"
---

# Skill: Synctest Patterns — Conversion Recipes

Parent skill: [synctest-patterns](../synctest-patterns/SKILL.md)

**Trigger**: When converting an existing `time.Sleep` or
eventually-poll test to a deterministic synctest bubble.

---

## Conversion Recipe: time.Sleep + assert → synctest.Wait

Before:

```go
func TestStopCancelsLoop(t *testing.T) {
    rec := newReconciler()
    go rec.Start(ctx)
    time.Sleep(20 * time.Millisecond) // hope the goroutine entered the loop
    rec.Stop()
    select {
    case <-rec.Done():
    case <-time.After(time.Second):
        t.Fatal("Start did not return within 1s after Stop")
    }
}
```

After:

```go
func TestStopCancelsLoop(t *testing.T) {
    synctest.Test(t, func(t *testing.T) {
        rec := newReconciler()
        done := make(chan struct{})
        go func() { _ = rec.Start(ctx); close(done) }()
        synctest.Wait() // loop has reached its select{} on ticker/ctx.Done
        rec.Stop()
        <-done // deterministic in fake-time; no real-clock deadline needed
    })
}
```

The original test's `1 * time.Second` real-clock ceiling vanishes —
the read on `done` either succeeds or the bubble never quiesces and
synctest reports the offending parked goroutine.

## Conversion Recipe: eventually loop → synctest.Wait + read

Before:

```go
deadline := time.Now().Add(3 * time.Second)
for time.Now().Before(deadline) {
    if state.Done() { return }
    time.Sleep(20 * time.Millisecond)
}
t.Fatal("never reached Done within 3s")
```

After:

```go
synctest.Wait()
if !state.Done() {
    t.Fatalf("state.Done()=false after every bubble goroutine parked")
}
```

The fake clock advances inside the bubble whenever every goroutine is
parked, so a `time.Sleep(N)` in the code under test resolves
deterministically when synctest yields.
