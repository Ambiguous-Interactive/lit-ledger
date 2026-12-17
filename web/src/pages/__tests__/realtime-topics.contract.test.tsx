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
import { type ReactElement } from "react";

import { renderWithProviders, waitFor } from "@/test/test-utils";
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
    expectedTopics: ["config", "deps", "jobs"],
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
  });

  afterEach(() => {
    realtimeManager.__resetForTests();
    vi.unstubAllGlobals();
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
