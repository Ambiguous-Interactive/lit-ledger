# Skill: synctest Patterns

<!-- trigger: synctest, time-sleep-test, eventually-poll, deterministic-time, goroutine-park | When to use Go's testing/synctest bubble vs polling/eventually for timing-sensitive tests | Feature -->

**Trigger**: When writing or refactoring a test that involves timers,
ticker-driven loops, context-cancellation deadlines, backoff schedules,
or any "wait until goroutine X reaches state Y" assertion.

---

## When to Use

- The code under test uses `time.Sleep`, `time.NewTicker`,
  `time.After`, `time.AfterFunc`, or `context.WithTimeout` and you need
  to assert behavior at specific simulated time points.
- The current test uses `time.Sleep(N ms)` to "let goroutines settle"
  before asserting state — a textbook source of CI flake.
- The current test uses an `eventually(t, fn, timeout, poll)` loop to
  wait for a state change.
- You want a goroutine-leak assertion baked in: synctest's bubble
  refuses to exit until every spawned goroutine has returned.

## When NOT to Use

- The test uses real network sockets, real `*sql.DB`, real
  subprocess execution, or any other handle that pulls in goroutines
  the test code did not spawn. Those goroutines live OUTSIDE the
  bubble and synctest cannot wait on them.
- Pure-CPU table-driven tests with no goroutines or timers — there's
  nothing to gain from the bubble.
- Tests that need to assert wall-clock latency (e.g. "this finishes
  in <100ms"). synctest's `time.Now` is fake; you cannot measure real
  elapsed time inside the bubble.

---

## Core API (Go 1.25+ stable, also in our 1.26.2 toolchain)

```go
import "testing/synctest"

func TestThing(t *testing.T) {
    synctest.Test(t, func(t *testing.T) {
        // Code here runs in the "bubble". time.Now() starts at
        // 2000-01-01 00:00:00 UTC. time.Sleep, ticker timing,
        // context deadlines all advance against the bubble's
        // fake clock — only when every goroutine in the bubble
        // is durably blocked.
        go worker()
        synctest.Wait() // blocks until every bubble goroutine is parked
        // …assertion that the worker has reached the expected state.
    })
}
```

**`synctest.Wait()`** is the load-bearing primitive. It returns when
every goroutine started inside the bubble (including the test's own
goroutine prior to calling Wait) is "durably blocked": parked on a
channel/mutex/select/syscall whose only possible wake-up is from
inside the bubble. At that point the test code has exclusive
observation rights — no goroutine can move state out from under your
assertions.

**`synctest.Test`** owns the bubble lifecycle. The function returns
only after every goroutine in the bubble has exited. A leaked
goroutine fails the test — synctest doubles as a goroutine-leak
detector.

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

---

## Common Pitfalls

1. **Real `time` mixed into the bubble.** `time.Now()` inside the
   bubble reads the fake clock (starts 2000-01-01). Do NOT compute
   real wall-clock deadlines from it.
2. **Goroutines spawned outside the bubble.** Anything started by a
   package-level `init` or a previously-fired `sync.Once` is invisible
   to `synctest.Wait()`. Refactor singleton background goroutines to
   per-instance goroutines the bubble can observe.
3. **Network / OS handles.** Real `net.Listen`, `*sql.DB`, `os/exec`
   pull in non-bubble goroutines. Prefer in-memory fakes; reach for
   `httptest` only when the server itself is the unit under test.
4. **`t.Parallel` and `synctest.Test`.** Compatible — each bubble has
   its own clock, so parallel bubbled tests interleave fine.

---

## Pilot Reference

`internal/deps/reconciler_test.go::TestReconciler_StopCancelsLoop`
(PR-D3) converts a `time.Sleep(20ms)` + `select { case
<-time.After(1s) }` pair into `synctest.Wait()` + a bare channel
receive. Passes deterministically in O(microseconds) regardless of
host load — the original was the classic flake shape (1s ceiling on
a paused CI runner).

## Related Skills

- [comprehensive-testing](./comprehensive-testing.md) — Tier 5
  (Concurrency) and Tier 7 (Property-Based) reference this skill for
  the deterministic-time idiom.
- [go-testing-patterns](./go-testing-patterns.md) — table-driven
  patterns inside a synctest bubble.
- [go-concurrency](./go-concurrency.md) — the bubble doubles as a
  goroutine-leak guard for the patterns documented there.
