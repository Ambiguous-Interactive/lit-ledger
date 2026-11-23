import { describe, it, expect, beforeEach, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import SourceBadge from "@/components/SourceBadge";
import { __resetSourceWarnCache } from "@/lib/sources";

describe("SourceBadge", () => {
  beforeEach(() => {
    __resetSourceWarnCache();
  });

  it("renders the registry display name for a known source", async () => {
    renderWithProviders(<SourceBadge source="calibre" />);
    await waitFor(() => {
      expect(screen.getByTestId("source-badge")).toHaveTextContent("Calibre");
    });
    const badge = screen.getByTestId("source-badge");
    expect(badge).toHaveAttribute("data-source", "calibre");
    expect(badge).toHaveAttribute("data-source-known", "true");
  });

  it("renders the 'Unknown source' fallback for an unregistered id", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    renderWithProviders(<SourceBadge source="not_a_real_source" />);
    await waitFor(() => {
      expect(screen.getByTestId("source-badge")).toHaveTextContent(
        /unknown source/i,
      );
    });
    expect(screen.getByTestId("source-badge")).toHaveAttribute(
      "data-source-known",
      "false",
    );
    // One warning should have been emitted exactly once.
    expect(warn).toHaveBeenCalledWith(
      expect.stringContaining("not_a_real_source"),
    );
    warn.mockRestore();
  });

  it("warns only once per unknown id across multiple renders", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    renderWithProviders(<SourceBadge source="ghost" />);
    await waitFor(() =>
      expect(screen.getByTestId("source-badge")).toBeInTheDocument(),
    );
    renderWithProviders(<SourceBadge source="ghost" />);
    await waitFor(() =>
      expect(screen.getAllByTestId("source-badge").length).toBeGreaterThan(0),
    );
    const callsForGhost = warn.mock.calls.filter((args) =>
      String(args[0]).includes("ghost"),
    );
    expect(callsForGhost.length).toBe(1);
    warn.mockRestore();
  });

  it("handles an empty registry response gracefully", async () => {
    server.use(
      http.get("/api/sources", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    renderWithProviders(<SourceBadge source="calibre" />);
    // With an empty registry, even "calibre" is unknown to this page.
    await waitFor(() => {
      expect(screen.getByTestId("source-badge")).toHaveAttribute(
        "data-source-known",
        "false",
      );
    });
    warn.mockRestore();
  });
});
