import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { act } from "@testing-library/react";

import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import EnrichmentJobs from "@/pages/EnrichmentJobs";
import realtimeManager from "@/lib/realtime";

// ---------------------------------------------------------------------------
// Phase 2 wave 2: realtime invalidation contract for the EnrichmentJobs
// page. The page subscribes to the `jobs` topic via
// `useRealtimeInvalidate(["jobs"])` and no longer polls. These tests assert:
//
//   1. Without a published `jobs` event, the active-job and detail queries
//      do NOT keep firing (i.e. the previous `refetchInterval` ladder is
//      gone — what used to be the "stops polling once null/terminal" guard
//      is now the trivial absence of a poll altogether).
//   2. When a `jobs` event is published, the matching queries refetch.
//
// The mock EventSource matches the lib-level test pattern in
// `useRealtimeInvalidate.test.tsx` and `Library.test.tsx`.
// ---------------------------------------------------------------------------

interface MockEventSource {
  url: string;
  onopen: ((this: EventSource, ev: Event) => unknown) | null;
  onmessage: ((this: EventSource, ev: MessageEvent) => unknown) | null;
  onerror: ((this: EventSource, ev: Event) => unknown) | null;
  listeners: Map<string, Set<(ev: Event) => void>>;
  closed: boolean;
  readyState: number;
  close: () => void;
  addEventListener: (type: string, handler: (ev: Event) => void) => void;
  removeEventListener: (type: string, handler: (ev: Event) => void) => void;
  dispatchEvent: () => boolean;
  fireOpen: () => void;
  fireMessage: (type: string, data: unknown) => void;
}

const realtimeMockEventSources: MockEventSource[] = [];

function makeRealtimeMockEventSource(url: string | URL): MockEventSource {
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

class RealtimeMockEventSourceCtor {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  constructor(url: string | URL, init?: EventSourceInit) {
    void init;
    const es = makeRealtimeMockEventSource(url);
    realtimeMockEventSources.push(es);
    return es as unknown as RealtimeMockEventSourceCtor;
  }
}

function lastRealtimeEs(): MockEventSource {
  const es = realtimeMockEventSources[realtimeMockEventSources.length - 1];
  if (!es) throw new Error("no realtime mock EventSource was constructed");
  return es;
}

describe("EnrichmentJobs realtime invalidation", () => {
  beforeEach(() => {
    realtimeMockEventSources.length = 0;
    vi.stubGlobal("EventSource", RealtimeMockEventSourceCtor);
    realtimeManager.__resetForTests();
  });

  afterEach(() => {
    realtimeManager.__resetForTests();
    vi.unstubAllGlobals();
    server.resetHandlers();
  });

  it("does not poll the active-job endpoint without a realtime event", async () => {
    let activeCalls = 0;
    server.use(
      http.get("/api/enrichment/jobs/active", () => {
        activeCalls += 1;
        return HttpResponse.json({ data: null });
      }),
      http.get("/api/enrichment/jobs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<EnrichmentJobs />);
    await waitFor(() => {
      expect(activeCalls).toBeGreaterThanOrEqual(1);
    });
    const baseline = activeCalls;
    // Wait significantly longer than the legacy 2 s poll window. Without an
    // emitted `jobs` event, the active-job query must stay put.
    await new Promise((r) => setTimeout(r, 2500));
    expect(activeCalls).toBe(baseline);
  });

  it("does not poll the detail endpoint without a realtime event", async () => {
    let detailCalls = 0;
    server.use(
      http.get("/api/enrichment/jobs/active", () =>
        HttpResponse.json({
          data: {
            id: 7,
            status: "running",
            filter: {},
            totalBooks: 3,
            processedBooks: 1,
            succeededBooks: 1,
            failedBooks: 0,
            progress: 0.33,
            createdAt: "2026-04-26T00:00:00Z",
          },
        }),
      ),
      http.get("/api/enrichment/jobs/7", () => {
        detailCalls += 1;
        return HttpResponse.json({
          data: {
            job: {
              id: 7,
              status: "running",
              filter: {},
              totalBooks: 3,
              processedBooks: 1,
              succeededBooks: 1,
              failedBooks: 0,
              progress: 0.33,
              createdAt: "2026-04-26T00:00:00Z",
            },
            books: { data: [], meta: { total: 0, limit: 50, offset: 0 } },
          },
        });
      }),
      http.get("/api/enrichment/jobs", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<EnrichmentJobs />);
    await waitFor(() => {
      expect(detailCalls).toBeGreaterThanOrEqual(1);
    });
    const baseline = detailCalls;
    await new Promise((r) => setTimeout(r, 2500));
    expect(detailCalls).toBe(baseline);
  });

  it("subscribes to `jobs` and refetches when a `jobs` event is published", async () => {
    let activeCalls = 0;
    let listCalls = 0;
    server.use(
      http.get("/api/enrichment/jobs/active", () => {
        activeCalls += 1;
        return HttpResponse.json({ data: null });
      }),
      http.get("/api/enrichment/jobs", () => {
        listCalls += 1;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    renderWithProviders(<EnrichmentJobs />);

    await waitFor(() => {
      expect(realtimeMockEventSources.length).toBeGreaterThan(0);
    });
    const es = lastRealtimeEs();
    expect(new URL(es.url).pathname).toBe("/api/events");
    expect(new URL(es.url).searchParams.get("topics")).toBe("jobs");

    await waitFor(() => {
      expect(activeCalls).toBeGreaterThanOrEqual(1);
      expect(listCalls).toBeGreaterThanOrEqual(1);
    });
    const beforeActive = activeCalls;
    const beforeList = listCalls;

    // Publish a `jobs` event. The hook turns each invalidate target into
    // `queryClient.invalidateQueries`, which matches the page's
    // `["enrichment-jobs", ...]` keys via prefix.
    act(() => {
      es.fireOpen();
      es.fireMessage("jobs", {
        v: 1,
        topic: "jobs",
        action: "progress",
        invalidate: [["enrichment-jobs"]],
        ts: "2026-04-29T00:00:00Z",
        seq: 1,
      });
    });

    await waitFor(() => {
      expect(activeCalls).toBeGreaterThan(beforeActive);
      expect(listCalls).toBeGreaterThan(beforeList);
    });
  });

  it("refreshes the visible book page on a job-specific progress event", async () => {
    const job = {
      id: 7,
      libraryId: 1,
      status: "running",
      filter: {},
      totalBooks: 51,
      processedBooks: 50,
      succeededBooks: 50,
      failedBooks: 0,
      progress: 50 / 51,
      createdAt: "2026-04-26T00:00:00Z",
    };
    let bookStatus = "pending";
    let finished = false;
    server.use(
      http.get("/api/enrichment/jobs/active", () =>
        HttpResponse.json({ data: finished ? null : job }),
      ),
      http.get("/api/enrichment/jobs", () =>
        HttpResponse.json({
          data: [job],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
      http.get("/api/enrichment/jobs/7", ({ request }) => {
        const offset = Number(new URL(request.url).searchParams.get("offset"));
        const books =
          offset === 0
            ? Array.from({ length: 50 }, (_, index) => ({
                jobId: job.id,
                bookId: index + 1,
                status: "succeeded",
              }))
            : [{ jobId: job.id, bookId: 51, status: bookStatus }];
        return HttpResponse.json({
          data: {
            job: finished ? { ...job, status: "failed" } : job,
            books: { data: books, meta: { total: 51, limit: 50, offset } },
          },
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentJobs />);
    await user.click(await screen.findByRole("button", { name: "Next" }));
    expect(await screen.findByText("pending")).toBeInTheDocument();

    const es = lastRealtimeEs();
    bookStatus = "failed";
    const publish = (action: string, seq: number) => {
      act(() => {
        es.fireMessage("jobs", {
          v: 1,
          topic: "jobs",
          action,
          invalidate: [
            ["enrichment-jobs", "active"],
            ["enrichment-jobs", "list"],
            ["enrichment-jobs", "detail", "7"],
          ],
          ts: "2026-04-29T00:00:00Z",
          seq,
        });
      });
    };
    act(() => es.fireOpen());
    publish("progress", 2);

    expect(
      await screen.findByText("failed", { exact: true }),
    ).toBeInTheDocument();
    expect(screen.getByText("Book #51")).toBeInTheDocument();

    finished = true;
    publish("status", 3);
    expect(
      await screen.findByText("No active jobs right now."),
    ).toBeInTheDocument();
    expect(await screen.findByText("status: failed")).toBeInTheDocument();
    expect(screen.getByText("Book #51")).toBeInTheDocument();
  });
});
