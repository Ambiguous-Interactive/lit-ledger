import { describe, it, expect, vi, beforeEach } from "vitest";
import { http, HttpResponse } from "msw/http";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";

import { server } from "@/test/msw-server";
import {
  useSources,
  sourceBadgeLabel,
  __resetSourceWarnCache,
} from "@/lib/sources";

function withClient() {
  const qc = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        gcTime: 0,
        staleTime: 0,
      },
    },
  });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
}

describe("useSources", () => {
  beforeEach(() => {
    __resetSourceWarnCache();
  });

  it("splits out surfaced entries and builds a byId lookup", async () => {
    const { result } = renderHook(() => useSources(), {
      wrapper: withClient(),
    });
    await waitFor(() => expect(result.current.all.length).toBeGreaterThan(0));
    // Default MSW registry: calibre/librarything/manual/ebook_sync are
    // surfaced; csv/json are not.
    const surfacedIds = result.current.surfaced.map((s) => s.id).sort();
    expect(surfacedIds).toEqual(
      ["calibre", "ebook_sync", "librarything", "manual"].sort(),
    );
    expect(result.current.byId.get("calibre")?.displayName).toBe("Calibre");
    expect(result.current.byId.get("csv")?.surfaced).toBe(false);
  });

  it("surfaces isError when the API fails", async () => {
    server.use(
      http.get("/api/sources", () =>
        HttpResponse.json(
          { error: { code: 500, message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    const { result } = renderHook(() => useSources(), {
      wrapper: withClient(),
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.all).toEqual([]);
  });
});

describe("sourceBadgeLabel", () => {
  beforeEach(() => {
    __resetSourceWarnCache();
  });

  it("returns the registry display name when the id resolves", () => {
    const map = new Map([
      [
        "calibre",
        {
          id: "calibre",
          displayName: "Calibre",
          icon: "book-open",
          routeSlug: "calibre",
          surfaced: true,
        },
      ],
    ]);
    expect(sourceBadgeLabel("calibre", map)).toBe("Calibre");
  });

  it("falls back and warns once for unknown ids", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    expect(sourceBadgeLabel("nope")).toBe("Unknown source");
    expect(sourceBadgeLabel("nope")).toBe("Unknown source");
    const ours = warn.mock.calls.filter((a) => String(a[0]).includes("nope"));
    expect(ours.length).toBe(1);
    warn.mockRestore();
  });
});
