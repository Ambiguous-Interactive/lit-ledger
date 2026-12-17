import { setAuthToken } from "@/lib/auth-token";
/**
 * Tests for `useRealtimeInvalidate` and the standalone `handleEvent`
 * dispatcher. The hook test mounts a real QueryClient and asserts that
 * fan-out events drive `invalidateQueries` with the expected keys.
 */
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";

import {
  handleEvent,
  useRealtimeInvalidate,
} from "@/hooks/useRealtimeInvalidate";
import realtimeManager, { type RealtimeEvent } from "@/lib/realtime";

// ---------------------------------------------------------------------------
// Mock EventSource (mirrors the lib-level test mock)
// ---------------------------------------------------------------------------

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
    void init; // accepted but ignored at this layer.
    const es = makeMockEventSource(url);
    mockEventSources.push(es);
    return es as unknown as MockEventSourceCtor;
  }
}

beforeEach(() => {
  mockEventSources.length = 0;
  vi.stubGlobal("EventSource", MockEventSourceCtor);
  realtimeManager.__resetForTests();
  setAuthToken("realtime-test-session");
});

afterEach(() => {
  realtimeManager.__resetForTests();
  vi.unstubAllGlobals();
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

function makeWrapper(
  client: QueryClient,
): ({ children }: { children: ReactNode }) => React.JSX.Element {
  return function Wrapper({ children }) {
    return (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
  };
}

describe("handleEvent (free function)", () => {
  it("invalidates each entry in event.invalidate", () => {
    const invalidate = vi.fn();
    handleEvent(
      makeEvent({
        topic: "books",
        invalidate: [["books"], ["books", "42"], ["dashboard", "stats"]],
      }),
      invalidate,
    );
    expect(invalidate).toHaveBeenCalledTimes(3);
    expect(invalidate).toHaveBeenNthCalledWith(1, { queryKey: ["books"] });
    expect(invalidate).toHaveBeenNthCalledWith(2, {
      queryKey: ["books", "42"],
    });
    expect(invalidate).toHaveBeenNthCalledWith(3, {
      queryKey: ["dashboard", "stats"],
    });
  });

  it("falls back to invalidating the topic name when invalidate is missing", () => {
    const invalidate = vi.fn();
    handleEvent(makeEvent({ topic: "loans" }), invalidate);
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["loans"] });
  });

  it("falls back to invalidating the topic name when invalidate is empty", () => {
    const invalidate = vi.fn();
    handleEvent(makeEvent({ topic: "jobs", invalidate: [] }), invalidate);
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["jobs"] });
  });
});

describe("useRealtimeInvalidate", () => {
  it("invalidates queries with the keys from event.invalidate", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
    const spy = vi.spyOn(client, "invalidateQueries");
    renderHook(() => useRealtimeInvalidate(["books"]), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      lastEs().fireOpen();
      lastEs().fireMessage(
        "books",
        makeEvent({
          topic: "books",
          invalidate: [["books"], ["books", "42"]],
        }),
      );
    });

    expect(spy).toHaveBeenCalledWith({ queryKey: ["books"] });
    expect(spy).toHaveBeenCalledWith({ queryKey: ["books", "42"] });
  });

  it.each([
    {
      name: "a matching event hint",
      queryKey: ["loans", "book", 1],
      explicitKey: false,
    },
    {
      name: "a subscribed event for its explicit key",
      queryKey: ["contacts", 1, "loans"],
      explicitKey: true,
    },
  ])("restarts a pending query on $name", async ({ queryKey, explicitKey }) => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
    let finishInitialRead = () => {};
    const initialRead = new Promise<string>((resolve) => {
      finishInitialRead = () => resolve("Active");
    });
    const getLoan = vi
      .fn<() => Promise<string>>()
      .mockResolvedValue("Returned")
      .mockReturnValueOnce(initialRead);
    const getUnrelated = vi.fn(() => initialRead);
    const { result } = renderHook(
      () => {
        useRealtimeInvalidate(
          ["loans"],
          explicitKey ? { queryKey } : undefined,
        );
        const loan = useQuery({ queryKey, queryFn: getLoan });
        useQuery({ queryKey: ["unrelated"], queryFn: getUnrelated });
        return loan;
      },
      { wrapper: makeWrapper(client) },
    );

    try {
      await waitFor(() => {
        expect(getLoan).toHaveBeenCalledOnce();
        expect(getUnrelated).toHaveBeenCalledOnce();
      });
      act(() => {
        lastEs().fireOpen();
        lastEs().fireMessage(
          "loans",
          makeEvent({
            topic: "loans",
            invalidate: [["loans"], ["loans", "42"]],
          }),
        );
      });

      await waitFor(() => expect(result.current.data).toBe("Returned"));
      expect(getLoan).toHaveBeenCalledTimes(2);
      expect(getUnrelated).toHaveBeenCalledOnce();
    } finally {
      await act(async () => finishInitialRead());
    }
  });

  it("ignores events for unrelated topics", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
    const spy = vi.spyOn(client, "invalidateQueries");
    renderHook(() => useRealtimeInvalidate(["books"]), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      lastEs().fireOpen();
      lastEs().fireMessage("loans", makeEvent({ topic: "loans" }));
    });

    expect(spy).not.toHaveBeenCalled();
  });

  it("returns the current connection status and updates on transition", () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
    const { result } = renderHook(() => useRealtimeInvalidate(["books"]), {
      wrapper: makeWrapper(client),
    });

    // The first render reports the manager's pre-subscribe status, but the
    // mount-time effects synchronously flip it to `connecting`. After a
    // microtask we expect `connecting`; after firing open we expect `open`.
    expect(["closed", "connecting"]).toContain(result.current.status);

    act(() => {
      lastEs().fireOpen();
    });
    expect(result.current.status).toBe("open");
  });

  it("unsubscribes on unmount so the handler is no longer called", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
    const spy = vi.spyOn(client, "invalidateQueries");
    const { unmount } = renderHook(() => useRealtimeInvalidate(["books"]), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      lastEs().fireOpen();
    });
    unmount();

    await act(async () => {
      lastEs().fireMessage("books", makeEvent({ topic: "books" }));
    });
    expect(spy).not.toHaveBeenCalled();
  });

  it("does not subscribe when enabled=false", () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
    const spy = vi.spyOn(client, "invalidateQueries");
    renderHook(() => useRealtimeInvalidate(["books"], { enabled: false }), {
      wrapper: makeWrapper(client),
    });

    // The hook is inert: no EventSource was opened by it.
    expect(mockEventSources).toHaveLength(0);
    expect(spy).not.toHaveBeenCalled();
  });

  // Migration-026 + CLAUDE.md rule 26 contract: when the per-book
  // TopicBooks frames are shed under bulk-apply backpressure (the
  // bus subscriber channel is bounded) but the terminal job-status
  // frame survives, the terminal frame's `invalidate: [["books"], …]`
  // payload MUST still trigger a global books refetch. This is the
  // safety net that catches stale-grid bugs after a "rapid 200-book
  // bulk apply" burst.
  it("invalidates ['books'] from a terminal jobs frame even when per-book frames are dropped", async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
    const spy = vi.spyOn(client, "invalidateQueries");
    renderHook(() => useRealtimeInvalidate(["books", "jobs"]), {
      wrapper: makeWrapper(client),
    });

    await act(async () => {
      lastEs().fireOpen();
      // Note: we deliberately do NOT fire any per-book TopicBooks frame
      // — that's the "dropped under backpressure" simulation. The only
      // signal that lands is the terminal status frame on TopicJobs.
      lastEs().fireMessage(
        "jobs",
        makeEvent({
          topic: "jobs",
          action: "status",
          invalidate: [
            ["jobs", "active"],
            ["jobs", "42"],
            ["enrichment-jobs", "active"],
            ["enrichment-jobs", "list"],
            ["enrichment-jobs", "detail", "42"],
            ["books"],
          ],
        }),
      );
    });

    // The terminal frame's invalidate list MUST drive a `["books"]`
    // refetch alongside the per-job keys.
    expect(spy).toHaveBeenCalledWith({ queryKey: ["books"] });
  });
});
