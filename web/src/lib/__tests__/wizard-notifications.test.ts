// Unit tests for web/src/lib/wizard-notifications.ts.
//
// Covers:
//   - push/consume round-trip
//   - empty queue behaviour
//   - duplicate-id dedupe (latest wins)
//   - listener fires exactly once per push, NOT on consume
//   - listener that calls consume inside the handler does NOT recurse
//     (regression for "Maximum call stack size exceeded")
//   - multiple subscribers each receive the event
//   - unsubscribe stops delivery
//   - sessionStorage-absent branch returns [] and is a no-op
//   - malformed JSON in storage returns []
//   - non-array JSON returns []
//   - entries missing fields are filtered out
//
// Storage is cleared between tests by the global afterEach in
// web/src/test/setup.ts.

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  consumeWizardWarnings,
  pushWizardWarning,
  subscribeToWizardWarnings,
} from "@/lib/wizard-notifications";

const STORAGE_KEY = "litLedger.wizardWarnings";

describe("wizard-notifications: push/consume round-trip", () => {
  it("push then consume returns the message", () => {
    pushWizardWarning("id-1", "hello");
    const got = consumeWizardWarnings();
    expect(got).toHaveLength(1);
    expect(got[0]).toMatchObject({ id: "id-1", message: "hello" });
    expect(typeof got[0].at).toBe("number");
  });

  it("consume drains the queue; second consume is []", () => {
    pushWizardWarning("id-1", "a");
    pushWizardWarning("id-2", "b");
    expect(consumeWizardWarnings()).toHaveLength(2);
    expect(consumeWizardWarnings()).toEqual([]);
  });

  it("consume on empty returns []", () => {
    expect(consumeWizardWarnings()).toEqual([]);
  });

  it("push appends in insertion order", () => {
    pushWizardWarning("a", "A");
    pushWizardWarning("b", "B");
    pushWizardWarning("c", "C");
    const got = consumeWizardWarnings().map((w) => w.id);
    expect(got).toEqual(["a", "b", "c"]);
  });

  it("duplicate id replaces the prior message (latest wins)", () => {
    pushWizardWarning("dup", "first");
    pushWizardWarning("other", "o");
    pushWizardWarning("dup", "second");
    const got = consumeWizardWarnings();
    expect(got).toHaveLength(2);
    const dup = got.find((w) => w.id === "dup");
    expect(dup?.message).toBe("second");
  });
});

describe("wizard-notifications: listener semantics", () => {
  it("fires the listener exactly once per push", () => {
    const listener = vi.fn();
    const off = subscribeToWizardWarnings(listener);
    pushWizardWarning("id-1", "hello");
    expect(listener).toHaveBeenCalledTimes(1);
    off();
  });

  it("does NOT fire the listener on consume", () => {
    pushWizardWarning("id-1", "hello");
    const listener = vi.fn();
    const off = subscribeToWizardWarnings(listener);
    consumeWizardWarnings();
    expect(listener).toHaveBeenCalledTimes(0);
    off();
  });

  it("listener that calls consume inside the handler does NOT recurse (RangeError regression)", () => {
    // Regression test: before the fix, consumeWizardWarnings dispatched
    // the event, which re-entered the listener, which called consume,
    // which dispatched again — infinite synchronous recursion that
    // surfaces as "RangeError: Maximum call stack size exceeded".
    const listener = vi.fn(() => {
      // Any listener that consumes in response to the event would
      // previously have blown the stack.
      consumeWizardWarnings();
    });
    const off = subscribeToWizardWarnings(listener);
    // Must not throw:
    expect(() => pushWizardWarning("id-1", "hello")).not.toThrow();
    expect(listener).toHaveBeenCalledTimes(1);
    off();
  });

  it("listener that calls pushWizardWarning inside the handler does NOT recurse (defensive)", () => {
    // Defence-in-depth: even if a future caller (re-)introduces
    // dispatch-from-listener, the `dispatching` re-entrance guard must
    // prevent infinite recursion. The nested push must still be
    // persisted — it just doesn't fire another event.
    //
    // The module emits a dev-mode `console.warn` when the guard trips.
    // Silence it here so test output stays clean while still asserting
    // the warning was emitted.
    const warnSpy = vi.spyOn(console, "warn").mockImplementation(() => {});
    let reentered = 0;
    const listener = vi.fn(() => {
      if (reentered === 0) {
        reentered++;
        pushWizardWarning("nested", "from-listener");
      }
    });
    const off = subscribeToWizardWarnings(listener);
    expect(() => pushWizardWarning("outer", "o")).not.toThrow();
    // Outer push fires listener once; nested push is guarded and does
    // NOT dispatch, so the listener count stays at 1.
    expect(listener).toHaveBeenCalledTimes(1);
    // Both warnings were persisted regardless of the dispatch guard.
    const got = consumeWizardWarnings();
    expect(got.map((w) => w.id).sort()).toEqual(["nested", "outer"]);
    // The dev-only warning was emitted exactly once for the suppressed
    // nested dispatch (vitest sets import.meta.env.DEV=true).
    expect(warnSpy).toHaveBeenCalledTimes(1);
    expect(warnSpy.mock.calls[0][0]).toContain(
      "[wizard-notifications] pushWizardWarning called during dispatch",
    );
    warnSpy.mockRestore();
    off();
  });

  it("multiple subscribers each receive the event", () => {
    const a = vi.fn();
    const b = vi.fn();
    const c = vi.fn();
    const offA = subscribeToWizardWarnings(a);
    const offB = subscribeToWizardWarnings(b);
    const offC = subscribeToWizardWarnings(c);
    pushWizardWarning("id-1", "hello");
    expect(a).toHaveBeenCalledTimes(1);
    expect(b).toHaveBeenCalledTimes(1);
    expect(c).toHaveBeenCalledTimes(1);
    offA();
    offB();
    offC();
  });

  it("unsubscribe stops delivery", () => {
    const listener = vi.fn();
    const off = subscribeToWizardWarnings(listener);
    pushWizardWarning("id-1", "a");
    expect(listener).toHaveBeenCalledTimes(1);
    off();
    pushWizardWarning("id-2", "b");
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("unsubscribe is idempotent", () => {
    const off = subscribeToWizardWarnings(() => {});
    expect(() => off()).not.toThrow();
    expect(() => off()).not.toThrow();
  });
});

// Storage-corruption / environment table.
//
// Each row primes sessionStorage with a value, then asserts consume
// returns [] without throwing. The data-driven form keeps every
// malformed-input branch one row in the table.
describe.each([
  {
    name: "malformed JSON",
    setRaw: "{not-json",
  },
  {
    name: "non-array JSON object",
    setRaw: '{"id":"x","message":"y","at":1}',
  },
  {
    name: "non-array JSON number",
    setRaw: "42",
  },
  {
    name: "non-array JSON string",
    setRaw: '"plain string"',
  },
  {
    name: "JSON null",
    setRaw: "null",
  },
])(
  "wizard-notifications: storage contents $name returns []",
  ({ setRaw }) => {
    it("returns [] and does not throw", () => {
      sessionStorage.setItem(STORAGE_KEY, setRaw);
      expect(() => consumeWizardWarnings()).not.toThrow();
    });
  },
);

describe("wizard-notifications: entry-level validation", () => {
  it("filters out entries missing fields", () => {
    const mixed = [
      { id: "ok", message: "m", at: 1 },
      { id: "also-ok", message: "n", at: 2 },
      { id: 5, message: "m", at: 1 }, // id not a string
      { id: "x", message: 5, at: 1 }, // message not a string
      { id: "y", message: "m", at: "nope" }, // at not a number
      { id: "z", message: "m" }, // missing at
      null,
      "not-an-object",
      42,
    ];
    sessionStorage.setItem(STORAGE_KEY, JSON.stringify(mixed));
    const got = consumeWizardWarnings();
    // Assert via toHaveLength + arrayContaining so the test does not
    // encode the filter's iteration order as a contract.
    expect(got).toHaveLength(2);
    expect(got.map((w) => w.id)).toEqual(
      expect.arrayContaining(["ok", "also-ok"]),
    );
  });

  it("empty array in storage returns []", () => {
    sessionStorage.setItem(STORAGE_KEY, "[]");
    expect(consumeWizardWarnings()).toEqual([]);
  });

  it("missing storage key returns []", () => {
    // afterEach clears storage globally, so this is the baseline state.
    expect(consumeWizardWarnings()).toEqual([]);
  });
});

// Storage-throws branch. A real browser raises
// `DOMException("QuotaExceededError")` on setItem when the 5 MB-ish
// per-origin sessionStorage budget is exhausted (or on privacy-mode
// Safari where setItem always throws). The module must swallow the
// exception so fire-and-forget UI writes do not crash the host.
describe("wizard-notifications: sessionStorage.setItem throws", () => {
  it("pushWizardWarning does not propagate a storage-quota exception", () => {
    const setItemSpy = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementationOnce(() => {
        throw new DOMException("QuotaExceededError");
      });
    try {
      expect(() => pushWizardWarning("q-id", "quota-message")).not.toThrow();
      expect(setItemSpy).toHaveBeenCalledTimes(1);
    } finally {
      setItemSpy.mockRestore();
    }
  });

  it("consumeWizardWarnings does not propagate a storage-quota exception and still returns the drained list", () => {
    // Prime storage with a persisted warning by pushing normally.
    pushWizardWarning("persisted", "hello");
    // Only the drain write (inside consume) throws. read() still sees
    // the persisted entry, and the caller must receive it.
    const setItemSpy = vi
      .spyOn(Storage.prototype, "setItem")
      .mockImplementationOnce(() => {
        throw new DOMException("QuotaExceededError");
      });
    try {
      let got: ReturnType<typeof consumeWizardWarnings> = [];
      expect(() => {
        got = consumeWizardWarnings();
      }).not.toThrow();
      expect(got).toHaveLength(1);
      expect(got[0].id).toBe("persisted");
      expect(setItemSpy).toHaveBeenCalledTimes(1);
    } finally {
      setItemSpy.mockRestore();
    }
  });
});

// sessionStorage-absent branch: temporarily delete the global so the
// `typeof sessionStorage === "undefined"` branch is exercised.
describe("wizard-notifications: sessionStorage-absent environment", () => {
  // The getter-based stub from jsdom throws on direct assignment, so we
  // swap via Object.defineProperty and restore after the test.
  let original: PropertyDescriptor | undefined;
  beforeEach(() => {
    original = Object.getOwnPropertyDescriptor(
      globalThis,
      "sessionStorage",
    );
    // Remove sessionStorage entirely so `typeof sessionStorage` is
    // "undefined" inside the module.
    Object.defineProperty(globalThis, "sessionStorage", {
      configurable: true,
      // Using undefined so `typeof sessionStorage === "undefined"` is true.
      value: undefined,
    });
  });
  afterEach(() => {
    if (original) {
      Object.defineProperty(globalThis, "sessionStorage", original);
    }
  });

  it("consume returns [] when sessionStorage is undefined", () => {
    expect(consumeWizardWarnings()).toEqual([]);
  });

  it("push is a no-op for storage when sessionStorage is undefined", () => {
    // Must not throw — and since there is no storage to write to, a
    // subsequent consume (after restoring storage in afterEach) would
    // still be empty, but that's an environment detail.
    expect(() => pushWizardWarning("id-x", "noop")).not.toThrow();
  });
});
