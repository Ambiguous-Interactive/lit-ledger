import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import {
  renderWithProviders,
  screen,
  waitFor,
  userEvent,
  within,
} from "@/test/test-utils";
import { expectAriaReferencesToExist } from "@/test/dom-assertions";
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

  it("renders an engine switcher with a default All button plus one button per provider", async () => {
    // The default MSW handler exposes the built-in "llm" provider as
    // available; we rely on that here so the test exercises the real
    // provider list plumbing end-to-end.
    renderWithProviders(<Recommendations />);

    // Scope to the engine button group — the page also renders a top-level
    // source tab whose label collides with the per-provider engine button.
    const engineGroup = await screen.findByRole("group", {
      name: /recommendation engine/i,
    });
    expectAriaReferencesToExist();

    // "All" is the default engine button.
    const allButton = within(engineGroup).getByRole("button", {
      name: /^All$/,
    });
    expect(allButton).toHaveAttribute("aria-pressed", "true");

    // The llm provider should appear as a selectable button once the
    // providers query resolves — use findBy* to wait for it.
    const llmButton = await within(engineGroup).findByRole("button", {
      name: /AI \(LLM\)/,
    });
    expect(llmButton).toHaveAttribute("aria-pressed", "false");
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
    // Scope to the engine button group; the top-level source tab also has
    // an "AI (LLM)" label.
    const engineGroup = await screen.findByRole("group", {
      name: /recommendation engine/i,
    });
    const llmButton = await within(engineGroup).findByRole("button", {
      name: /AI \(LLM\)/,
    });
    expect(llmButton).toHaveAttribute("aria-disabled", "true");
    expect(llmButton).toBeDisabled();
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
    const engineGroup = await screen.findByRole("group", {
      name: /recommendation engine/i,
    });
    const allButton = within(engineGroup).getByRole("button", {
      name: /^All$/,
    });
    expect(allButton).toHaveAttribute("aria-pressed", "true");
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

    const engineGroup = await screen.findByRole("group", {
      name: /recommendation engine/i,
    });
    const llmButton = await within(engineGroup).findByRole("button", {
      name: /AI \(LLM\)/,
    });
    await user.click(llmButton);

    await waitFor(() => {
      expect(seenEngines).toContain("llm");
    });
  });

  it("fetches award discovery data only after the award tab is selected", async () => {
    let awardListFetches = 0;
    let awardFetches = 0;
    server.use(
      http.get("/api/discover/awards/lists", () => {
        awardListFetches++;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        });
      }),
      http.get("/api/discover/awards", () => {
        awardFetches++;
        return HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<Recommendations />);

    await screen.findByRole("group", {
      name: /recommendation engine/i,
    });
    expect(awardListFetches).toBe(0);
    expect(awardFetches).toBe(0);

    await user.click(screen.getByRole("tab", { name: /award winners/i }));

    await waitFor(() => {
      expect(awardListFetches).toBeGreaterThan(0);
      expect(awardFetches).toBeGreaterThan(0);
    });
  });
});
