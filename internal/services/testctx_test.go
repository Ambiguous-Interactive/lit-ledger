package services

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

// cancelOnNthErrCtx wraps a context.Context so its (afterN+1)th call to Err()
// triggers self-cancellation. Tests use it to deterministically exercise
// "loop checks ctx.Err() per iteration" invariants without relying on
// wall-clock timing (which flakes on slow CI hosts like Windows, where
// default timer resolution is ~15 ms and goroutine scheduling can delay
// a sleep-then-cancel goroutine by tens of milliseconds — often past the
// work it meant to interrupt).
//
// Cancellation fires on observed behavior of the code under test, not on
// a timer: if the code checks ctx.Err() per iteration, cancellation lands
// on a known iteration; if it doesn't, the counter never rises and
// cancellation never fires.
//
// Only Err() is overridden. Done() returns the embedded context's channel,
// which closes the moment cancel() runs, so consumers that select on Done
// (e.g. database drivers) observe cancellation correctly.
//
// Single-consumer assumption: the counter uses atomic increment, but the
// "counter crossed afterN" decision is racey across concurrent Err()
// callers. Two goroutines may both observe count > afterN and both call
// cancel() (harmless — context.CancelFunc is idempotent and synchronous),
// and one may read c.Context.Err() before the other's cancel completes.
// Tests using this helper should drive Err() from a single consumer
// (e.g. the loop under test) to keep the "cancellation fires exactly at
// iteration afterN+1" invariant exact.
type cancelOnNthErrCtx struct {
	context.Context
	cancel context.CancelFunc
	afterN int64
	count  atomic.Int64
}

// newCancelOnNthErr mirrors context.WithCancel: it returns the wrapped
// context and a cancel function the caller must invoke (typically via
// defer) to release resources. Panics if afterN is negative.
func newCancelOnNthErr(parent context.Context, afterN int64) (*cancelOnNthErrCtx, context.CancelFunc) {
	if afterN < 0 {
		panic("newCancelOnNthErr: afterN must be >= 0")
	}
	ctx, cancel := context.WithCancel(parent)
	c := &cancelOnNthErrCtx{Context: ctx, cancel: cancel, afterN: afterN}
	return c, cancel
}

func (c *cancelOnNthErrCtx) Err() error {
	if c.count.Add(1) > c.afterN {
		c.cancel()
	}
	return c.Context.Err()
}

// ErrCalls returns the observed number of Err() invocations, for
// diagnostic messages. ErrCalls == 0 means the code never checked
// cancellation at all.
func (c *cancelOnNthErrCtx) ErrCalls() int64 { return c.count.Load() }

// --- direct tests for the helper ---

// TestCancelOnNthErr_AfterZero verifies that afterN=0 means the very first
// Err() call fires cancellation.
func TestCancelOnNthErr_AfterZero(t *testing.T) {
	t.Parallel()
	ctx, cancel := newCancelOnNthErr(context.Background(), 0)
	defer cancel()
	if err := ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("first Err() with afterN=0 = %v, want context.Canceled", err)
	}
	if n := ctx.ErrCalls(); n != 1 {
		t.Fatalf("ErrCalls() = %d, want 1", n)
	}
}

// TestCancelOnNthErr_AfterThree verifies that the first afterN calls return
// nil and the (afterN+1)th returns cancelled.
func TestCancelOnNthErr_AfterThree(t *testing.T) {
	t.Parallel()
	ctx, cancel := newCancelOnNthErr(context.Background(), 3)
	defer cancel()
	for i := 1; i <= 3; i++ {
		if err := ctx.Err(); err != nil {
			t.Fatalf("Err() call %d = %v, want nil", i, err)
		}
	}
	if err := ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("4th Err() = %v, want context.Canceled", err)
	}
}

// TestCancelOnNthErr_ParentAlreadyCancelled verifies that a pre-cancelled
// parent surfaces immediately — the wrapper does not mask parent state —
// and that the counter still increments.
func TestCancelOnNthErr_ParentAlreadyCancelled(t *testing.T) {
	t.Parallel()
	parent, parentCancel := context.WithCancel(context.Background())
	parentCancel()
	ctx, cancel := newCancelOnNthErr(parent, 5)
	defer cancel()
	if err := ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("first Err() with cancelled parent = %v, want context.Canceled", err)
	}
	if n := ctx.ErrCalls(); n != 1 {
		t.Fatalf("ErrCalls() = %d, want 1", n)
	}
}

// TestCancelOnNthErr_DoneClosesOnSelfCancel verifies that consumers
// watching Done() (DB drivers, select-loops) observe cancellation after the
// wrapper self-cancels.
func TestCancelOnNthErr_DoneClosesOnSelfCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := newCancelOnNthErr(context.Background(), 1)
	defer cancel()
	select {
	case <-ctx.Done():
		t.Fatal("Done() closed before Err() budget exhausted")
	default:
	}
	_ = ctx.Err() // call 1: still under budget (afterN=1)
	select {
	case <-ctx.Done():
		t.Fatal("Done() closed after call 1 (still under budget)")
	default:
	}
	_ = ctx.Err() // call 2: crosses threshold, triggers self-cancel
	select {
	case <-ctx.Done():
	default:
		t.Fatal("Done() did not close after self-cancel")
	}
}

// TestCancelOnNthErr_ConcurrentCallers exercises -race to confirm atomic
// counter use is safe under concurrent Err() callers. We deliberately do
// not assert exact cancellation iteration here: multiple goroutines mean
// the "afterN+1 call cancels" invariant holds only for single consumers.
func TestCancelOnNthErr_ConcurrentCallers(t *testing.T) {
	t.Parallel()
	const callers = 8
	const callsEach = 100
	ctx, cancel := newCancelOnNthErr(context.Background(), 50)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < callsEach; j++ {
				_ = ctx.Err()
			}
		}()
	}
	wg.Wait()

	if got, want := ctx.ErrCalls(), int64(callers*callsEach); got != want {
		t.Fatalf("ErrCalls() = %d, want %d", got, want)
	}
	if err := ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("final Err() = %v, want context.Canceled", err)
	}
}

// TestCancelOnNthErr_NegativePanics verifies defensive validation.
func TestCancelOnNthErr_NegativePanics(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("newCancelOnNthErr with afterN=-1 did not panic")
		}
	}()
	_, _ = newCancelOnNthErr(context.Background(), -1)
}
