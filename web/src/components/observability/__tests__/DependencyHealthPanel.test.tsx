import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { DependencyHealthPanel } from "@/components/observability/DependencyHealthPanel";

describe("DependencyHealthPanel", () => {
  it("renders the empty state when there are no registered deps", async () => {
    server.use(
      http.get("/api/system/status", () =>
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
        }),
      ),
    );
    renderWithProviders(<DependencyHealthPanel />);
    await waitFor(() => {
      expect(
        screen.getByText(/No dependencies registered/i),
      ).toBeInTheDocument();
    });
    expect(screen.getByText(/^healthy$/i)).toHaveAccessibleName(
      "Overall dependency health healthy",
    );
  });

  it("renders one row per dep with its healthy/unhealthy badge", async () => {
    server.use(
      http.get("/api/system/status", () =>
        HttpResponse.json({
          data: {
            healthy: false,
            reasons: ["calibre offline"],
            loans: { available: true },
            contacts: { available: true },
            calibre: { available: true },
            ebookSync: { available: true },
            deps: [
              {
                id: "calibre",
                healthy: false,
                mode: "auto",
                reason: "socket missing",
              },
              {
                id: "ollama",
                healthy: true,
                mode: "external",
              },
            ],
          },
        }),
      ),
    );
    renderWithProviders(<DependencyHealthPanel />);
    await waitFor(() => {
      expect(screen.getByText("calibre")).toBeInTheDocument();
    });
    expect(screen.getByText("ollama")).toBeInTheDocument();
    // Per-row reason text appears next to an unhealthy entry.
    expect(screen.getByText(/socket missing/i)).toBeInTheDocument();
    // Both badge variants render as text — colour is never the sole signal.
    expect(screen.getByText(/^unhealthy$/i)).toBeInTheDocument();
    // The header surfaces the aggregate "degraded" pill when healthy=false.
    expect(screen.getByText(/^degraded$/i)).toHaveAccessibleName(
      "Overall dependency health degraded",
    );
  });

  it("surfaces the error state when system status fails", async () => {
    server.use(
      http.get("/api/system/status", () =>
        HttpResponse.json(
          { error: { code: 500, message: "boom" } },
          { status: 500 },
        ),
      ),
    );
    renderWithProviders(<DependencyHealthPanel />);
    await waitFor(() => {
      expect(screen.getByText(/Retry/i)).toBeInTheDocument();
    });
  });
});
