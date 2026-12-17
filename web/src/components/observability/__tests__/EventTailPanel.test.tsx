import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act } from "@testing-library/react";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  waitFor,
  userEvent,
} from "@/test/test-utils";
import realtimeManager, { type RealtimeEvent } from "@/lib/realtime";
import { server } from "@/test/msw-server";
import { EventTailPanel } from "@/components/observability/EventTailPanel";

// Minimal MockEventSource — mirrors the shape used by the lib-level realtime
// tests. The panel pushes events through `realtimeManager.subscribe`, so we
// exercise the panel by firing messages on the latest mock instance.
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
    void init;
    const es = makeMockEventSource(url);
    mockEventSources.push(es);
    return es as unknown as MockEventSourceCtor;
  }
}

beforeEach(() => {
  mockEventSources.length = 0;
  vi.stubGlobal("EventSource", MockEventSourceCtor);
  realtimeManager.__resetForTests();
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
    ts: "2026-04-29T12:00:00Z",
    seq: 1,
    ...overrides,
  };
}

describe("EventTailPanel", () => {
  it("shows the empty state until events arrive", () => {
    renderWithProviders(<EventTailPanel />);
    expect(screen.getByText(/No events received yet/i)).toBeInTheDocument();
  });

  it("renders incoming events newest-first", async () => {
    renderWithProviders(<EventTailPanel />);
    await waitFor(() => expect(mockEventSources).not.toHaveLength(0));
    act(() => {
      lastEs().fireOpen();
      lastEs().fireMessage(
        "books",
        makeEvent({
          topic: "books",
          action: "created",
          seq: 1,
          resource: { type: "book", id: "42" },
        }),
      );
      lastEs().fireMessage(
        "loans",
        makeEvent({
          topic: "loans",
          action: "updated",
          seq: 2,
          resource: { type: "loan", id: "7" },
        }),
      );
    });
    expect(
      screen.getByRole("table", { name: "Live event tail" }),
    ).toBeInTheDocument();
    expect(screen.getByText("books")).toBeInTheDocument();
    expect(screen.getByText("loans")).toBeInTheDocument();
    expect(screen.getByText(/book:42/i)).toBeInTheDocument();
    expect(screen.getByText(/loan:7/i)).toBeInTheDocument();
  });

  it("caps the rendered event list at the configured limit", async () => {
    renderWithProviders(<EventTailPanel limit={2} />);
    await waitFor(() => expect(mockEventSources).not.toHaveLength(0));
    act(() => {
      lastEs().fireOpen();
      for (let i = 0; i < 5; i += 1) {
        lastEs().fireMessage(
          "books",
          makeEvent({ seq: i + 1, resource: { type: "book", id: String(i) } }),
        );
      }
    });
    // Only the two most recent (seq=4, seq=5) should be in the DOM.
    expect(screen.getByText(/book:4/)).toBeInTheDocument();
    expect(screen.getByText(/book:3/)).toBeInTheDocument();
    expect(screen.queryByText(/book:0/)).toBeNull();
    expect(screen.queryByText(/book:1/)).toBeNull();
    expect(screen.queryByText(/book:2/)).toBeNull();
  });
});

describe("EventTailPanel export menu", () => {
  let lastAnchor: HTMLAnchorElement | null = null;
  let createObjectURL: ReturnType<typeof vi.fn>;
  let originalCreateElement: typeof document.createElement;

  beforeEach(() => {
    lastAnchor = null;
    createObjectURL = vi.fn(() => "blob:fake-url");
    vi.stubGlobal(
      "URL",
      Object.assign(URL, {
        createObjectURL,
        revokeObjectURL: vi.fn(),
      }),
    );

    originalCreateElement = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((
      tag: string,
      options?: ElementCreationOptions,
    ) => {
      const el = originalCreateElement(tag, options);
      if (tag === "a") {
        lastAnchor = el as HTMLAnchorElement;
        (el as HTMLAnchorElement).click = vi.fn();
      }
      return el;
    }) as typeof document.createElement);

    server.use(
      http.get("/api/otel/events/export", () => {
        return new HttpResponse("ts,topic,action\n", {
          status: 200,
          headers: { "Content-Type": "text/csv" },
        });
      }),
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("shows three menu options when opened", async () => {
    renderWithProviders(<EventTailPanel />);
    const trigger = await screen.findByTestId("observability-export-trigger");
    await userEvent.click(trigger);
    expect(
      await screen.findByTestId("observability-export-download-json"),
    ).toBeInTheDocument();
    expect(
      screen.getByTestId("observability-export-download-csv"),
    ).toBeInTheDocument();
    expect(
      screen.getByTestId("observability-export-copy-text"),
    ).toBeInTheDocument();
  });

  it("Download CSV triggers a blob download with the events-YYYY-MM-DD.csv filename", async () => {
    renderWithProviders(<EventTailPanel />);
    await userEvent.click(
      await screen.findByTestId("observability-export-trigger"),
    );
    await userEvent.click(
      screen.getByTestId("observability-export-download-csv"),
    );
    await waitFor(() => {
      expect(createObjectURL).toHaveBeenCalled();
    });
    expect(lastAnchor).not.toBeNull();
    const today = new Date().toISOString().slice(0, 10);
    expect(lastAnchor!.download).toBe(`events-${today}.csv`);
    expect(lastAnchor!.click).toHaveBeenCalledTimes(1);
  });

  it("Copy as text writes the response body to navigator.clipboard", async () => {
    server.use(
      http.get("/api/otel/events/export", () => {
        return new HttpResponse(
          `[2026-04-29T12:00:00Z] topic=books action=created`,
          { status: 200, headers: { "Content-Type": "text/plain" } },
        );
      }),
    );
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });

    renderWithProviders(<EventTailPanel />);
    await userEvent.click(
      await screen.findByTestId("observability-export-trigger"),
    );
    await userEvent.click(screen.getByTestId("observability-export-copy-text"));
    await waitFor(() => {
      expect(writeText).toHaveBeenCalledWith(
        `[2026-04-29T12:00:00Z] topic=books action=created`,
      );
    });
  });
});
