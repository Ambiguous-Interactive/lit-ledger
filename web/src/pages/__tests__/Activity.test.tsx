import { afterEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Activity from "@/pages/Activity";

interface MockEventSource {
  url: string;
  onmessage: ((this: EventSource, ev: MessageEvent) => unknown) | null;
  close: () => void;
  addEventListener: (type: string, listener: EventListener) => void;
  emit: (type: string, payload: unknown) => void;
}

function installMockEventSource(): MockEventSource[] {
  const sources: MockEventSource[] = [];
  class MockEventSourceCtor {
    constructor(url: string | URL) {
      const listeners = new Map<string, EventListener[]>();
      const source: MockEventSource = {
        url: String(url),
        onmessage: null,
        close: vi.fn(),
        addEventListener: (type, listener) => {
          listeners.set(type, [...(listeners.get(type) ?? []), listener]);
        },
        emit: (type, payload) => {
          const ev = new MessageEvent(type, { data: JSON.stringify(payload) });
          for (const listener of listeners.get(type) ?? []) {
            listener.call(source as unknown as EventSource, ev);
          }
          if (type === "message") {
            source.onmessage?.call(source as unknown as EventSource, ev);
          }
        },
      };
      sources.push(source);
      return source as unknown as MockEventSourceCtor;
    }
  }
  vi.stubGlobal("EventSource", MockEventSourceCtor);
  return sources;
}

describe("Activity page", () => {
  const defaultEventSource = globalThis.EventSource;
  afterEach(() => {
    globalThis.EventSource = defaultEventSource;
  });

  it("renders inside the production page shell", () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );
    const { container } = renderWithProviders(<Activity />);

    const shell = screen.getByTestId("activity-root");
    expect(shell).toHaveAttribute("data-page-shell", "activity");
    expect(
      container.querySelector('[data-page-header="activity"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("System activity")).toHaveClass("ll-eyebrow");
    expect(screen.getByRole("heading", { name: "Activity" })).toHaveClass(
      "ll-serif",
    );
  });

  it("renders the loading state while the snapshot is in flight", async () => {
    let resolve: ((value: Response) => void) | undefined;
    const pending = new Promise<Response>((r) => {
      resolve = r;
    });
    server.use(
      http.get("/api/activity", async () => {
        await pending;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );
    renderWithProviders(<Activity />);
    expect(await screen.findByTestId("activity-loading")).toBeInTheDocument();
    resolve?.(
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 20, offset: 0 },
      }),
    );
    await waitFor(() => {
      expect(screen.queryByTestId("activity-loading")).toBeNull();
    });
  });

  it("renders the empty state when no jobs are active", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<Activity />);
    expect(
      await screen.findByText(/No active jobs right now/i),
    ).toBeInTheDocument();
  });

  it("renders one row per active entry", async () => {
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [
            {
              type: "enrichment_job",
              id: "42",
              title: "Enrichment job #42",
              status: "running",
              progress: 0.25,
              startedAt: "2026-04-29T00:00:00Z",
              detail: { jobId: 42 },
            },
            {
              type: "calibre_sync",
              id: "7",
              title: "Calibre sync: Books",
              status: "running",
              progress: 0.5,
              startedAt: "2026-04-29T00:00:00Z",
              detail: { libraryId: 1 },
            },
          ],
          meta: { total: 2, limit: 20, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<Activity />);
    await waitFor(() => {
      expect(screen.getAllByTestId("jobs-panel-row")).toHaveLength(2);
    });
    expect(screen.getByText("Enrichment job #42")).toBeInTheDocument();
    expect(screen.getByText("Calibre sync: Books")).toBeInTheDocument();
  });

  it.each(["jobs", "deps", "schedules"] as const)(
    "refreshes its scoped snapshot after a %s event",
    async (topic) => {
      const sources = installMockEventSource();
      const runningJob = {
        type: "enrichment_job",
        id: "42",
        title: "Enrichment job #42",
        status: "running",
        progress: 0.25,
        startedAt: "2026-04-29T00:00:00Z",
        detail: { jobId: 42 },
      };
      let jobs = [runningJob];
      server.use(
        http.get("/api/activity", () => HttpResponse.json({ data: jobs })),
      );

      renderWithProviders(<Activity />);
      expect(await screen.findByText(runningJob.title)).toBeInTheDocument();

      const stream = await waitFor(() => {
        const found = sources.find(
          (source) => new URL(source.url).pathname === "/api/events",
        );
        if (!found) throw new Error("shared events stream was not opened");
        return found;
      });
      jobs = [];
      stream.emit(topic, {
        v: 1,
        topic,
        action: "updated",
        invalidate: [["unrelated-query"]],
        ts: "2026-04-29T00:00:01Z",
        seq: 1,
      });

      expect(
        await screen.findByText(/No active jobs right now/i),
      ).toBeInTheDocument();
      expect(sources.map((source) => new URL(source.url).pathname)).toEqual([
        "/api/events",
      ]);
    },
  );

  it("shows DataErrorState with a retry when the snapshot fetch fails", async () => {
    let attempts = 0;
    server.use(
      http.get("/api/activity", () => {
        attempts += 1;
        return HttpResponse.json(
          { error: { code: 500, message: "boom" } },
          { status: 500 },
        );
      }),
    );
    renderWithProviders(<Activity />);
    await waitFor(() => {
      expect(
        screen.getByRole("button", { name: /retry/i }),
      ).toBeInTheDocument();
    });
    await userEvent.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => {
      expect(attempts).toBeGreaterThan(1);
    });
  });
});
