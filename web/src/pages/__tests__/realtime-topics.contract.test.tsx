/**
 * Page-level realtime-topic contract.
 *
 * MEDIUM-11 of the Phase-2 review. Each migrated page subscribes to a
 * specific topic set via `useRealtimeInvalidate(...)`; if a page accidentally
 * drops a topic, the wire SSE filter narrows and the page misses real
 * invalidations until the next manual refresh.
 *
 * This file mounts each of the nine migrated pages, captures the EventSource
 * URL the singleton manager opens, and asserts that the `?topics=...` query
 * parameter contains exactly the expected topic set.
 *
 * The pattern mirrors `Library.test.tsx`'s "subscribes to the `books` topic"
 * test: a fully controllable mock EventSource is installed via `vi.stubGlobal`
 * before each render, so the singleton picks up the mock instead of the
 * browser-native EventSource. We then wait for the construction and parse
 * the topics out of the URL.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { type ReactElement } from "react";

import { renderWithProviders, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import realtimeManager from "@/lib/realtime";

import Dashboard from "@/pages/Dashboard";
import Loans from "@/pages/Loans";
import Contacts from "@/pages/Contacts";
import Settings from "@/pages/Settings";
import EbookSync from "@/pages/EbookSync";
import CalibreLibraries from "@/pages/CalibreLibraries";
import Recommendations from "@/pages/Recommendations";
import BookDetail from "@/pages/BookDetail";
import ImportExport from "@/pages/ImportExport";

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
}

const mockSources: MockEventSource[] = [];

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
  };
  return es;
}

class MockEventSourceCtor {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  constructor(url: string | URL, init?: EventSourceInit) {
    void init;
    const es = makeMockEventSource(url);
    mockSources.push(es);
    return es as unknown as MockEventSourceCtor;
  }
}

function topicsFromLatestSource(): string[] {
  // The realtime manager opens lazily; tests that arrive before subscribe
  // see no EventSource and should fail fast rather than silently pass.
  const es = mockSources[mockSources.length - 1];
  if (!es) throw new Error("no EventSource was constructed by the page mount");
  const url = new URL(es.url);
  return (url.searchParams.get("topics")?.split(",") ?? []).sort();
}

// installPermissivePageHandlers wires MSW handlers that return empty,
// well-shaped envelopes for every endpoint the migrated pages query at
// mount time. The intent is "every fetch resolves cleanly" — these
// tests target the SSE topic set, NOT the data path. Anything not
// matched here falls through to the default test-utils handlers.
function installPermissivePageHandlers() {
  const empty = () =>
    HttpResponse.json({
      data: [],
      meta: { total: 0, limit: 100, offset: 0 },
    });
  const counts = (counts: Record<string, number>) =>
    HttpResponse.json({ data: counts });
  const status = () =>
    HttpResponse.json({
      data: {
        healthy: true,
        reasons: [],
        loans: { available: true },
        contacts: { available: true },
        calibre: { available: true },
        ebookSync: { available: true },
        deps: [],
      },
    });
  server.use(
    http.get("/api/books", empty),
    http.get("/api/books/:id", () =>
      HttpResponse.json({ data: { id: 1, title: "Test", source: "manual" } }),
    ),
    http.get("/api/books/:id/relationships", () =>
      HttpResponse.json({
        data: { authorIds: [], tagIds: [], categoryIds: [] },
      }),
    ),
    http.get("/api/books/:id/metadata-sources", empty),
    http.get("/api/books/:id/recommendations", empty),
    http.get("/api/books/:id/personal-recommendations", empty),
    http.get("/api/books/:id/reading-status", () =>
      HttpResponse.json({ data: null }),
    ),
    http.get("/api/books/:id/rating", () => HttpResponse.json({ data: null })),
    http.get("/api/books/:id/review", () => HttpResponse.json({ data: null })),
    http.get("/api/books/:id/formats", empty),
    http.get("/api/loans", empty),
    http.get("/api/contacts", empty),
    http.get("/api/categories", empty),
    http.get("/api/tags", empty),
    http.get("/api/authors", empty),
    http.get("/api/sources", empty),
    http.get("/api/source-connectors", empty),
    http.get("/api/source-configs", empty),
    http.get("/api/sync/configs", empty),
    http.get("/api/sync/events", empty),
    http.get("/api/calibre/libraries", empty),
    http.get("/api/calibre/overlap", empty),
    http.get("/api/recommendations", empty),
    http.get("/api/recommendations/providers", empty),
    http.get("/api/import/history", empty),
    http.get("/api/notifications", empty),
    http.get("/api/notifications/unread-count", () =>
      HttpResponse.json({ data: { count: 0 } }),
    ),
    http.get("/api/system/status", status),
    http.get("/api/deps", empty),
    http.get("/api/config", empty),
    http.get("/api/config/:key", () => HttpResponse.json({ data: null })),
    http.get("/api/wizard", () =>
      HttpResponse.json({ data: { completed: true, currentStep: "complete" } }),
    ),
    http.get("/api/llm/status", () =>
      HttpResponse.json({ data: { healthy: false } }),
    ),
    http.get("/api/llm/stats", () => HttpResponse.json({ data: { total: 0 } })),
    http.get("/api/reading-status/counts", () =>
      counts({ reading: 0, completed: 0, want_to_read: 0, abandoned: 0 }),
    ),
    http.get("/api/books/source-counts", () => counts({ manual: 0 })),
    http.get("/api/books/media-type-counts", () => counts({ unknown: 0 })),
    http.get("/api/backup/calibre/status", () =>
      HttpResponse.json({ data: { lastBackup: null } }),
    ),
    http.get("/api/backup/calibre/config", () =>
      HttpResponse.json({ data: { sourcePath: "", destinationPath: "" } }),
    ),
    http.get("/api/backup/calibre/history", empty),
    http.get("/api/push/subscriptions", empty),
    http.get("/api/push/devices", empty),
    http.get("/api/push/vapid-key", () =>
      HttpResponse.json({ data: { publicKey: "" } }),
    ),
    http.get("/api/discover/awards/lists", empty),
    http.get("/api/llm/embed-all", empty),
  );
}

interface PageCase {
  name: string;
  ui: ReactElement;
  initialEntries?: string[];
  routePath?: string;
  expectedTopics: string[];
}

const pageCases: PageCase[] = [
  {
    name: "Dashboard",
    ui: <Dashboard />,
    expectedTopics: ["books", "jobs", "loans"],
  },
  {
    name: "Loans",
    ui: <Loans />,
    expectedTopics: ["books", "loans"],
  },
  {
    name: "Contacts",
    ui: <Contacts />,
    expectedTopics: ["contacts", "loans"],
  },
  {
    name: "Settings",
    ui: <Settings />,
    expectedTopics: ["config", "deps"],
  },
  {
    name: "EbookSync",
    ui: <EbookSync />,
    expectedTopics: ["ebook_sync", "jobs"],
  },
  {
    name: "CalibreLibraries",
    ui: <CalibreLibraries />,
    expectedTopics: ["calibre_libraries", "schedules"],
  },
  {
    name: "Recommendations",
    ui: <Recommendations />,
    expectedTopics: ["books"],
  },
  {
    name: "BookDetail",
    ui: <BookDetail />,
    initialEntries: ["/books/1"],
    routePath: "/books/:id",
    expectedTopics: ["books", "loans"],
  },
  {
    name: "ImportExport",
    ui: <ImportExport />,
    expectedTopics: ["books", "jobs"],
  },
];

describe("page realtime topic contract", () => {
  beforeEach(() => {
    mockSources.length = 0;
    vi.stubGlobal("EventSource", MockEventSourceCtor);
    realtimeManager.__resetForTests();
    installPermissivePageHandlers();
  });

  afterEach(() => {
    realtimeManager.__resetForTests();
    vi.unstubAllGlobals();
    server.resetHandlers();
  });

  for (const tc of pageCases) {
    it(`${tc.name} subscribes to the expected topics`, async () => {
      renderWithProviders(tc.ui, {
        initialEntries: tc.initialEntries,
        routePath: tc.routePath,
      });
      await waitFor(() => {
        expect(mockSources.length).toBeGreaterThan(0);
      });
      const topics = topicsFromLatestSource();
      expect(topics).toEqual([...tc.expectedTopics].sort());
    });
  }
});
