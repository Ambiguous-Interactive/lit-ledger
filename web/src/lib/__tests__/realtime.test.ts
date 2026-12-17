import { setAuthToken } from "@/lib/auth-token";
/**
 * Tests for the singleton RealtimeManager. Each test resets the manager and
 * stubs `EventSource` with a controllable mock so we can drive open/error
 * lifecycle events deterministically.
 */
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type MockInstance,
} from "vitest";

import realtimeManager, {
  KNOWN_TOPICS,
  backoffFor,
  type RealtimeEvent,
} from "@/lib/realtime";

// ---------------------------------------------------------------------------
// Mock EventSource
// ---------------------------------------------------------------------------
//
// jsdom does not provide EventSource and the global setup file installs an
// inert stub that does nothing. We override the stub for this suite with a
// fully-controllable mock so we can:
//
//   - Track every constructor call (URL, instance count).
//   - Fire `open` / `error` events on demand.
//   - Dispatch typed events (`addEventListener("books", ...)`) as well as
//     default-event messages (`onmessage`).
//   - Assert `close()` was called.
//
// A single test never holds more than a handful of instances; we keep them
// in `mockEventSources` and the most recent one is exposed for convenience.

interface MockEventSource {
  url: string;
  onopen: ((this: EventSource, ev: Event) => unknown) | null;
  onmessage: ((this: EventSource, ev: MessageEvent) => unknown) | null;
  onerror: ((this: EventSource, ev: Event) => unknown) | null;
  listeners: Map<string, Set<(ev: Event) => void>>;
  closed: boolean;
  close: () => void;
  addEventListener: (type: string, handler: (ev: Event) => void) => void;
  removeEventListener: (type: string, handler: (ev: Event) => void) => void;
  dispatchEvent: () => boolean;
  readyState: number;
  fireOpen: () => void;
  fireError: () => void;
  fireMessage: (type: string, data: unknown) => void;
}

const mockEventSources: MockEventSource[] = [];

function makeMockEventSource(url: string | URL): MockEventSource {
  const listeners = new Map<string, Set<(ev: Event) => void>>();
  const es: MockEventSource = {
    url: url.toString(),
    onopen: null,
    onmessage: null,
    onerror: null,
    listeners,
    closed: false,
    readyState: 0,
    close() {
      this.closed = true;
      this.readyState = 2;
    },
    addEventListener(type, handler) {
      let set = listeners.get(type);
      if (!set) {
        set = new Set();
        listeners.set(type, set);
      }
      set.add(handler);
    },
    removeEventListener(type, handler) {
      listeners.get(type)?.delete(handler);
    },
    dispatchEvent() {
      return true;
    },
    fireOpen() {
      this.readyState = 1;
      this.onopen?.call(this as unknown as EventSource, new Event("open"));
    },
    fireError() {
      this.onerror?.call(this as unknown as EventSource, new Event("error"));
    },
    fireMessage(type, data) {
      const payload = typeof data === "string" ? data : JSON.stringify(data);
      const ev = new MessageEvent(type, { data: payload });
      if (type === "message") {
        this.onmessage?.call(this as unknown as EventSource, ev);
        return;
      }
      const set = listeners.get(type);
      if (!set) return;
      for (const handler of set) {
        handler(ev);
      }
    },
  };
  return es;
}

class MockEventSourceCtor {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  constructor(url: string | URL, init?: EventSourceInit) {
    void init; // accepted but ignored at this layer; specific tests assert it.
    const es = makeMockEventSource(url);
    mockEventSources.push(es);
    // Returning a non-`this` value from a constructor replaces the `this`
    // binding; consumers see the mock object directly.
    return es as unknown as MockEventSourceCtor;
  }
}

let consoleErrorSpy: MockInstance<typeof console.error> | undefined;

beforeEach(() => {
  mockEventSources.length = 0;
  vi.useFakeTimers();
  vi.stubGlobal("EventSource", MockEventSourceCtor);
  realtimeManager.__resetForTests();
  setAuthToken("initial-test-session");
  consoleErrorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  realtimeManager.__resetForTests();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  consoleErrorSpy?.mockRestore();
});

function lastEs(): MockEventSource {
  const es = mockEventSources[mockEventSources.length - 1];
  if (!es) throw new Error("no mock EventSource was constructed");
  return es;
}

function makeEvent(overrides: Partial<RealtimeEvent> = {}): RealtimeEvent {
  return {
    v: 1,
    topic: "books",
    action: "created",
    ts: "2026-04-27T00:00:00Z",
    seq: 1,
    ...overrides,
  };
}

describe("backoffFor", () => {
  // The schedule is jittered ±20% to break up reconnect cohorts, so we can
  // only assert the delay falls inside `[base * 0.8, base * 1.2]`.
  const cases: ReadonlyArray<{ attempt: number; base: number }> = [
    { attempt: 0, base: 1000 },
    { attempt: 1, base: 2000 },
    { attempt: 2, base: 4000 },
    { attempt: 3, base: 8000 },
    { attempt: 4, base: 16000 },
    { attempt: 5, base: 30000 },
    { attempt: 6, base: 30000 }, // capped
    { attempt: 99, base: 30000 }, // capped
  ];

  it.each(cases)(
    "attempt $attempt falls in the documented jittered window",
    ({ attempt, base }) => {
      // Sample many times to make the bounds assertion robust; with 50 draws
      // it is statistically near-certain that we hit both extremes of the
      // jitter window.
      for (let i = 0; i < 50; i++) {
        const delay = backoffFor(attempt);
        expect(delay).toBeGreaterThanOrEqual(base * 0.8);
        expect(delay).toBeLessThanOrEqual(base * 1.2);
      }
    },
  );

  it("produces a distribution rather than a fixed point", () => {
    // Sanity check that jitter actually varies — if we silently regressed to
    // a constant, this distinct-count assertion would catch it.
    const samples = new Set<number>();
    for (let i = 0; i < 50; i++) {
      samples.add(backoffFor(0));
    }
    expect(samples.size).toBeGreaterThan(5);
  });
});

describe("RealtimeManager.connect / disconnect", () => {
  it("opens a single EventSource regardless of how many subscribers attach", () => {
    realtimeManager.connect();
    expect(mockEventSources).toHaveLength(1);

    realtimeManager.subscribe(["books"], () => {});
    realtimeManager.subscribe(["books"], () => {});
    realtimeManager.subscribe(["books"], () => {});

    // `books` was already in the merged set, so no re-open occurs.
    expect(mockEventSources).toHaveLength(1);
  });

  it("connect() is idempotent", () => {
    realtimeManager.connect();
    realtimeManager.connect();
    realtimeManager.connect();
    expect(mockEventSources).toHaveLength(1);
  });

  it("disconnect closes the underlying EventSource and cancels reconnect", () => {
    realtimeManager.connect();
    const es = lastEs();
    realtimeManager.disconnect();
    expect(es.closed).toBe(true);
    expect(realtimeManager.getStatus()).toBe("closed");
  });
});

describe("RealtimeManager URL building", () => {
  it("builds /api/events with no topics filter when subscribers want all", () => {
    realtimeManager.connect();
    realtimeManager.subscribe([], () => {});
    const url = new URL(lastEs().url);
    expect(url.pathname).toBe("/api/events");
    expect(url.searchParams.get("topics")).toBeNull();
  });

  it("merges per-subscriber topics into a sorted ?topics= query param", () => {
    // Subscribe without a prior all-topics connect(); the very first
    // subscriber drives the URL filter directly.
    realtimeManager.subscribe(["books", "loans"], () => {});
    realtimeManager.subscribe(["jobs"], () => {});
    const es = lastEs();
    const url = new URL(es.url);
    // Sorted alphabetically: books, jobs, loans.
    expect(url.searchParams.get("topics")).toBe("books,jobs,loans");
  });

  it("re-opens the EventSource when the merged topic set widens beyond the server filter", () => {
    realtimeManager.subscribe(["books"], () => {});
    expect(mockEventSources).toHaveLength(1);
    expect(new URL(lastEs().url).searchParams.get("topics")).toBe("books");

    realtimeManager.subscribe(["jobs"], () => {});
    // Merged set widened past the server's filter -> new EventSource.
    expect(mockEventSources).toHaveLength(2);
    expect(new URL(lastEs().url).searchParams.get("topics")).toBe("books,jobs");
  });

  it("does not re-open when a new subscriber's topics are already covered by the server filter", () => {
    // Open with all-topics first (no filter). Subsequent narrow subscribers
    // are subsets of "all"; the server is already streaming everything they
    // need, so we reuse the connection.
    realtimeManager.connect();
    expect(mockEventSources).toHaveLength(1);
    realtimeManager.subscribe(["books"], () => {});
    realtimeManager.subscribe(["loans"], () => {});
    expect(mockEventSources).toHaveLength(1);
  });
});

describe("RealtimeManager event dispatch", () => {
  it("delivers typed events to subscribers whose topic matches", () => {
    const booksHandler = vi.fn();
    const loansHandler = vi.fn();
    realtimeManager.subscribe(["books"], booksHandler);
    realtimeManager.subscribe(["loans"], loansHandler);
    const es = lastEs();
    es.fireOpen();

    es.fireMessage("books", makeEvent({ topic: "books" }));
    expect(booksHandler).toHaveBeenCalledTimes(1);
    expect(loansHandler).not.toHaveBeenCalled();

    es.fireMessage("loans", makeEvent({ topic: "loans", seq: 2 }));
    expect(booksHandler).toHaveBeenCalledTimes(1);
    expect(loansHandler).toHaveBeenCalledTimes(1);
  });

  it("treats an empty topic filter as all-topics", () => {
    const allHandler = vi.fn();
    realtimeManager.subscribe([], allHandler);
    const es = lastEs();
    es.fireOpen();

    for (const topic of KNOWN_TOPICS) {
      es.fireMessage(topic, makeEvent({ topic }));
    }
    expect(allHandler).toHaveBeenCalledTimes(KNOWN_TOPICS.length);
  });

  it("delivers default-event payloads via onmessage", () => {
    const handler = vi.fn();
    realtimeManager.subscribe(["books"], handler);
    const es = lastEs();
    es.fireOpen();

    // Server sometimes emits without a typed `event:` field; the manager
    // must still parse those frames via `onmessage`.
    es.fireMessage("message", makeEvent({ topic: "books" }));
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("ignores keepalive comment lines (no `data` => no dispatch)", () => {
    const handler = vi.fn();
    realtimeManager.subscribe([], handler);
    const es = lastEs();
    es.fireOpen();

    // Simulate the EventSource layer that already strips `: keepalive`
    // lines: it never invokes `onmessage` for comments. Belt-and-suspenders
    // — also confirm that an empty data string is dropped on our side.
    es.onmessage?.call(
      es as unknown as EventSource,
      new MessageEvent("message", { data: "" }),
    );
    expect(handler).not.toHaveBeenCalled();
  });

  it("unsubscribe stops handler invocation", () => {
    const handler = vi.fn();
    const unsubscribe = realtimeManager.subscribe(["books"], handler);
    const es = lastEs();
    es.fireOpen();

    es.fireMessage("books", makeEvent({ topic: "books" }));
    expect(handler).toHaveBeenCalledTimes(1);

    unsubscribe();
    es.fireMessage("books", makeEvent({ topic: "books", seq: 2 }));
    expect(handler).toHaveBeenCalledTimes(1);
  });

  it("a throwing subscriber does not stop fan-out to other subscribers", () => {
    const bad = vi.fn(() => {
      throw new Error("boom");
    });
    const good = vi.fn();
    realtimeManager.subscribe(["books"], bad);
    realtimeManager.subscribe(["books"], good);
    const es = lastEs();
    es.fireOpen();

    es.fireMessage("books", makeEvent({ topic: "books" }));
    expect(bad).toHaveBeenCalledTimes(1);
    expect(good).toHaveBeenCalledTimes(1);
  });

  it("drops malformed JSON frames silently", () => {
    const handler = vi.fn();
    realtimeManager.subscribe([], handler);
    const es = lastEs();
    es.fireOpen();

    es.fireMessage("books", "not-json{");
    expect(handler).not.toHaveBeenCalled();
  });
});

describe("RealtimeManager status transitions + reconnect", () => {
  // Pin Math.random to 0.5 in this block so the ±20% jitter resolves to 0 and
  // we can keep the precise-edge assertions on the documented schedule.
  let randomSpy: MockInstance<typeof Math.random> | undefined;
  beforeEach(() => {
    randomSpy = vi.spyOn(Math, "random").mockReturnValue(0.5);
  });
  afterEach(() => {
    randomSpy?.mockRestore();
  });

  it("transitions connecting -> open on first successful open", () => {
    const seen: string[] = [];
    realtimeManager.onStatusChange((s) => seen.push(s));
    realtimeManager.subscribe([], () => {});
    expect(realtimeManager.getStatus()).toBe("connecting");

    lastEs().fireOpen();
    expect(realtimeManager.getStatus()).toBe("open");
    expect(seen).toEqual(["closed", "connecting", "open"]);
  });

  it("reports recovery when subscriptions or credentials replace an open stream", () => {
    const seen: string[] = [];
    realtimeManager.onStatusChange((status) => seen.push(status));
    realtimeManager.subscribe(["loans"], () => {});
    lastEs().fireOpen();

    const unsubscribe = realtimeManager.subscribe(["books"], () => {});
    lastEs().fireOpen();
    unsubscribe();
    lastEs().fireOpen();
    setAuthToken("renewed-test-session");
    lastEs().fireOpen();

    expect(seen).toEqual([
      "closed",
      "connecting",
      "open",
      "reconnecting",
      "open",
      "reconnecting",
      "open",
      "reconnecting",
      "open",
    ]);
  });

  it("on error, transitions to reconnecting and follows the backoff schedule", () => {
    realtimeManager.subscribe([], () => {});
    lastEs().fireOpen();
    expect(realtimeManager.__getReconnectAttempt()).toBe(0);

    // First failure -> reconnect after 1 s (no jitter due to 0.5 spy).
    lastEs().fireError();
    expect(realtimeManager.getStatus()).toBe("reconnecting");
    expect(mockEventSources).toHaveLength(1);
    vi.advanceTimersByTime(999);
    expect(mockEventSources).toHaveLength(1);
    vi.advanceTimersByTime(1);
    expect(mockEventSources).toHaveLength(2);

    // Second failure (without a successful open in between) -> 2 s.
    lastEs().fireError();
    vi.advanceTimersByTime(1999);
    expect(mockEventSources).toHaveLength(2);
    vi.advanceTimersByTime(1);
    expect(mockEventSources).toHaveLength(3);

    // Third -> 4 s.
    lastEs().fireError();
    vi.advanceTimersByTime(3999);
    expect(mockEventSources).toHaveLength(3);
    vi.advanceTimersByTime(1);
    expect(mockEventSources).toHaveLength(4);
  });

  it("resets backoff to 1s after a successful open", () => {
    realtimeManager.subscribe([], () => {});
    lastEs().fireError();
    vi.advanceTimersByTime(1000); // attempt 1: 1s
    lastEs().fireError();
    vi.advanceTimersByTime(2000); // attempt 2: 2s
    lastEs().fireError();
    vi.advanceTimersByTime(4000); // attempt 3: 4s
    expect(mockEventSources).toHaveLength(4);

    lastEs().fireOpen(); // success -> reset
    expect(realtimeManager.__getReconnectAttempt()).toBe(0);

    // Next failure should wait only 1s, not 8s.
    lastEs().fireError();
    vi.advanceTimersByTime(999);
    expect(mockEventSources).toHaveLength(4);
    vi.advanceTimersByTime(1);
    expect(mockEventSources).toHaveLength(5);
  });

  it("explicit connect() during in-flight backoff resets the attempt counter", () => {
    realtimeManager.subscribe([], () => {});
    lastEs().fireError();
    expect(realtimeManager.__getReconnectAttempt()).toBe(1);
    lastEs().fireError();
    // The post-fireError fireError above won't actually fire on the same es
    // because openOrReuse already nulled it. Rely on a real second cycle.
    vi.advanceTimersByTime(1000);
    lastEs().fireError();
    expect(realtimeManager.__getReconnectAttempt()).toBeGreaterThanOrEqual(1);

    // Explicit connect short-circuits the timer and clears the counter so a
    // future failure starts at the 1 s baseline rather than inheriting the
    // accumulated penalty.
    realtimeManager.connect();
    expect(realtimeManager.__getReconnectAttempt()).toBe(0);
  });

  it("disconnect cancels a pending reconnect", () => {
    realtimeManager.subscribe([], () => {});
    lastEs().fireError();
    expect(realtimeManager.getStatus()).toBe("reconnecting");

    realtimeManager.disconnect();
    vi.advanceTimersByTime(60000);
    // Disconnect was intentional, so no further EventSource was constructed.
    expect(mockEventSources).toHaveLength(1);
    expect(realtimeManager.getStatus()).toBe("closed");
  });

  it("a stale onerror handler does not double-fire scheduleReconnect", () => {
    // Open a connection, then force a topic widening that replaces the
    // EventSource. Firing error on the now-stale instance must be a no-op:
    // it should neither close-loop the new instance nor schedule another
    // reconnect.
    realtimeManager.subscribe(["books"], () => {});
    const first = lastEs();
    first.fireOpen();
    realtimeManager.subscribe(["jobs"], () => {});
    expect(mockEventSources).toHaveLength(2);
    const before = realtimeManager.__getReconnectAttempt();

    first.fireError();
    expect(realtimeManager.__getReconnectAttempt()).toBe(before);
    // The replacement EventSource must still be the live one.
    expect(realtimeManager.__getCurrentUrl()).toBe(lastEs().url);
  });
});

describe("RealtimeManager narrowing on unsubscribe", () => {
  it("re-opens with the narrower filter when a topic loses its last subscriber", () => {
    // books → loans → drop loans must end up with `?topics=books` only.
    const u1 = realtimeManager.subscribe(["books"], () => {});
    expect(new URL(lastEs().url).searchParams.get("topics")).toBe("books");

    const u2 = realtimeManager.subscribe(["loans"], () => {});
    expect(new URL(lastEs().url).searchParams.get("topics")).toBe(
      "books,loans",
    );
    expect(mockEventSources).toHaveLength(2);

    u2();
    // The merged set narrowed; the manager must close & reopen with `books`.
    expect(mockEventSources).toHaveLength(3);
    expect(new URL(lastEs().url).searchParams.get("topics")).toBe("books");

    u1();
    // Last subscriber gone → EventSource closed entirely.
    expect(realtimeManager.__getCurrentTopicsKey()).toBe("");
    expect(realtimeManager.getStatus()).toBe("closed");
  });

  it("does not churn when an unsubscribe leaves the merged set unchanged", () => {
    realtimeManager.subscribe(["books"], () => {});
    const u2 = realtimeManager.subscribe(["books"], () => {});
    expect(mockEventSources).toHaveLength(1);
    u2();
    // `books` still wanted by another subscriber — no re-open.
    expect(mockEventSources).toHaveLength(1);
  });
});

describe("RealtimeManager session lifecycle", () => {
  it("waits for credentials, replaces the stream on rotation, and stops on logout", () => {
    setAuthToken(null);
    const handler = vi.fn();
    realtimeManager.subscribe(["loans"], handler);
    expect(mockEventSources).toHaveLength(0);

    setAuthToken("first-test-session");
    const first = lastEs();
    first.fireOpen();
    setAuthToken("renewed-test-session");
    const second = lastEs();
    expect(second).not.toBe(first);
    expect(first.closed).toBe(true);

    second.fireError();
    setAuthToken(null);
    vi.runOnlyPendingTimers();
    expect(second.closed).toBe(true);
    expect(mockEventSources).toHaveLength(2);
    expect(realtimeManager.getStatus()).toBe("closed");
  });
});

describe("RealtimeManager HMR safety", () => {
  it("disposing import.meta.hot disconnects the live EventSource", () => {
    realtimeManager.subscribe([], () => {});
    const es = lastEs();
    expect(es.closed).toBe(false);

    // Simulate Vite's HMR dispose by directly invoking disconnect; this
    // mirrors the production-side `import.meta.hot.dispose(...)` callback
    // wired at the module bottom.
    realtimeManager.disconnect();
    expect(es.closed).toBe(true);
    expect(realtimeManager.getStatus()).toBe("closed");
  });

  it("attaches the manager to globalThis under the documented key", () => {
    // The module-level singleton MUST be the same instance referenced from
    // `globalThis.__litLedgerRealtimeManager__`. If HMR ever re-evaluates
    // the module, this slot is what allows the new evaluation to recover the
    // existing instance instead of leaking one EventSource per save.
    const slot = (
      globalThis as unknown as {
        __litLedgerRealtimeManager__?: typeof realtimeManager;
      }
    ).__litLedgerRealtimeManager__;
    expect(slot).toBe(realtimeManager);
  });
});

describe("RealtimeManager subscriber lifecycle", () => {
  it("does not leak handlers across 100 subscribe/unsubscribe cycles", () => {
    for (let i = 0; i < 100; i++) {
      const u = realtimeManager.subscribe(["books"], () => {});
      u();
    }
    expect(realtimeManager.__getSubscriberCount()).toBe(0);
    // No live subscribers → no live EventSource.
    expect(realtimeManager.__hasEventSource()).toBe(false);
  });
});

describe("onStatusChange", () => {
  it("invokes the handler synchronously with the current status", () => {
    const handler = vi.fn();
    realtimeManager.onStatusChange(handler);
    expect(handler).toHaveBeenCalledWith("closed");
  });

  it("returns an unsubscribe that stops further updates", () => {
    const handler = vi.fn();
    const unsubscribe = realtimeManager.onStatusChange(handler);
    handler.mockClear();
    unsubscribe();
    realtimeManager.connect();
    expect(handler).not.toHaveBeenCalled();
  });
});
