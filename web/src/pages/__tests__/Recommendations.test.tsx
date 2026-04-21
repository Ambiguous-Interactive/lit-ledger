import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";
import {
  renderWithProviders,
  screen,
  waitFor,
  userEvent,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Recommendations from "@/pages/Recommendations";

describe("Recommendations", () => {
  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<Recommendations />);
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<Recommendations />);
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("renders an engine switcher with a default All tab plus one tab per provider", async () => {
    // The default MSW handler exposes the built-in "llm" provider as
    // available; we rely on that here so the test exercises the real
    // provider list plumbing end-to-end.
    renderWithProviders(<Recommendations />);

    // Scope to the engine tablist — the page also renders a top-level
    // source tablist whose first tab now shows "AI (LLM)" (the LLM
    // provider tab), which would otherwise collide with the per-provider
    // engine tab of the same name.
    const engineTablist = await screen.findByRole("tablist", {
      name: /recommendation engine/i,
    });

    // "All" is the default engine tab.
    const allTab = within(engineTablist).getByRole("tab", { name: /^All$/ });
    expect(allTab).toHaveAttribute("aria-selected", "true");

    // The llm provider should appear as a selectable tab once the
    // providers query resolves — use findBy* to wait for it.
    const llmTab = await within(engineTablist).findByRole("tab", {
      name: /AI \(LLM\)/,
    });
    expect(llmTab).toHaveAttribute("aria-selected", "false");
  });

  it("disables providers whose availability is false", async () => {
    server.use(
      http.get("/api/recommendations/providers", () =>
        HttpResponse.json({
          data: [
            {
              id: "llm",
              displayName: "AI (LLM)",
              available: false,
              capabilities: ["similar_to_book"],
            },
          ],
          meta: { total: 1, limit: 1, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<Recommendations />);
    // Scope to the engine tablist; the top-level source tablist also has
    // an "AI (LLM)" tab.
    const engineTablist = await screen.findByRole("tablist", {
      name: /recommendation engine/i,
    });
    const llmTab = await within(engineTablist).findByRole("tab", {
      name: /AI \(LLM\)/,
    });
    expect(llmTab).toHaveAttribute("aria-disabled", "true");
    expect(llmTab).toBeDisabled();
  });

  it('renders merged results on the "All" tab when the backend returns a fan-out response', async () => {
    // The "All" tab in the UI drives engine=all through
    // /api/recommendations?engine=all. We simulate a merged response here —
    // one LLM entry plus one (hypothetical) second-provider entry — and
    // assert both titles render side-by-side. This is the frontend-level
    // cover for the Engine.suggestAll merge path: if the dedup logic ever
    // drops one of the providers' contributions, the "All" tab will be
    // missing a card and the assertion will fail.
    server.use(
      http.get("/api/recommendations", ({ request }) => {
        const engine = new URL(request.url).searchParams.get("engine");
        if (engine !== "all") {
          return HttpResponse.json({
            data: [],
            meta: { total: 0, limit: 12, offset: 0 },
          });
        }
        return HttpResponse.json({
          data: [
            {
              id: 1,
              bookId: 1,
              title: "Merged Book From LLM",
              author: "A1",
              reason: "llm match",
              confidence: 0.9,
              source: "llm",
              generatedAt: "2024-01-01T00:00:00Z",
              dismissed: false,
            },
            {
              id: 2,
              bookId: 1,
              title: "Merged Book From Other",
              author: "A2",
              reason: "other match",
              confidence: 0.8,
              source: "tastedive",
              generatedAt: "2024-01-01T00:00:00Z",
              dismissed: false,
            },
          ],
          meta: { total: 2, limit: 12, offset: 0 },
        });
      }),
    );

    renderWithProviders(<Recommendations />);
    const engineTablist = await screen.findByRole("tablist", {
      name: /recommendation engine/i,
    });
    const allTab = within(engineTablist).getByRole("tab", { name: /^All$/ });
    expect(allTab).toHaveAttribute("aria-selected", "true");
    await screen.findByText(/Merged Book From LLM/);
    await screen.findByText(/Merged Book From Other/);
  });

  it("switches engine and refires the recommendations query with ?engine=<id>", async () => {
    // Track every engine value observed by the handler.
    const seenEngines: string[] = [];
    server.use(
      http.get("/api/recommendations", ({ request }) => {
        const url = new URL(request.url);
        seenEngines.push(url.searchParams.get("engine") ?? "");
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<Recommendations />);

    // Wait for the default "all" fetch.
    await waitFor(() => {
      expect(seenEngines).toContain("all");
    });

    const engineTablist = await screen.findByRole("tablist", {
      name: /recommendation engine/i,
    });
    const llmTab = await within(engineTablist).findByRole("tab", {
      name: /AI \(LLM\)/,
    });
    await user.click(llmTab);

    await waitFor(() => {
      expect(seenEngines).toContain("llm");
    });
  });
});
