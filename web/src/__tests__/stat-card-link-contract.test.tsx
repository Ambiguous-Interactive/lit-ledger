import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import { delay } from "msw/utils/delay";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Dashboard from "@/pages/Dashboard";
import { requireElement } from "@/test/dom-assertions";

// -----------------------------------------------------------------------------
// Stat-card link-contract invariant.
//
// Every DOM node matching `[data-testid^="stat-card"]` on the Dashboard must
// satisfy ONE of:
//   (a) `.closest("a")` is non-null AND that anchor has a non-empty `href`.
//   (b) the node carries `data-stat-card-static="true"` (explicit `as="static"`
//       opt-out). The marker is added by StatCard.tsx and covered by its
//       own unit test.
//
// Asserted across three query-state permutations — success, loading, error —
// so a failure mode cannot silently strip links from the error or skeleton
// branch without triggering the contract.
// -----------------------------------------------------------------------------

function listWithTotal(total: number) {
  return { data: [], meta: { total, limit: 20, offset: 0 } };
}

function assertEveryStatCardNavigable(cards: HTMLElement[]) {
  expect(cards.length).toBeGreaterThan(0);
  for (const card of cards) {
    const isStatic = card.getAttribute("data-stat-card-static") === "true";
    if (isStatic) continue;
    const anchor = requireElement(
      card.closest("a"),
      `expected ${card.getAttribute("data-testid") ?? "stat-card"} to be inside an <a> or carry data-stat-card-static="true"`,
    );
    const href = anchor.getAttribute("href") ?? "";
    expect(
      href.length,
      `expected non-empty href for ${card.getAttribute("data-testid") ?? "stat-card"}`,
    ).toBeGreaterThan(0);
  }
}

describe("stat-card link contract", () => {
  it("success state: every stat-card has a non-empty anchor href", async () => {
    server.use(
      http.get("/api/books", () => HttpResponse.json(listWithTotal(10))),
      http.get("/api/authors", () => HttpResponse.json(listWithTotal(3))),
      http.get("/api/loans", () => HttpResponse.json(listWithTotal(2))),
      http.get("/api/contacts", () => HttpResponse.json(listWithTotal(5))),
      http.get("/api/books/source-counts", () =>
        HttpResponse.json({
          data: [{ source: "calibre", count: 10 }],
          meta: { total: 1, limit: 20, offset: 0 },
          totalBooks: 10,
          sum: 10,
        }),
      ),
      http.get("/api/books/media-type-counts", () =>
        HttpResponse.json({
          digital: 4,
          physical: 2,
          both: 1,
          unknown: 0,
          totalBooks: 7,
        }),
      ),
    );

    renderWithProviders(<Dashboard />);

    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toBeInTheDocument();
    });
    // Wait for the populated source strip rather than its loading skeleton.
    await screen.findByTestId("stat-card-source-calibre");

    const cards = Array.from(
      document.querySelectorAll<HTMLElement>('[data-testid^="stat-card"]'),
    );
    assertEveryStatCardNavigable(cards);
  });

  it("loading state: every stat-card still has a non-empty anchor href", async () => {
    // Never-resolving handlers keep every query in `isLoading=true`.
    server.use(
      http.get("/api/books", async () => {
        await delay("infinite");
        return HttpResponse.json(listWithTotal(0));
      }),
      http.get("/api/authors", async () => {
        await delay("infinite");
        return HttpResponse.json(listWithTotal(0));
      }),
      http.get("/api/loans", async () => {
        await delay("infinite");
        return HttpResponse.json(listWithTotal(0));
      }),
      http.get("/api/contacts", async () => {
        await delay("infinite");
        return HttpResponse.json(listWithTotal(0));
      }),
    );

    renderWithProviders(<Dashboard />);

    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toBeInTheDocument();
    });

    const cards = Array.from(
      document.querySelectorAll<HTMLElement>('[data-testid^="stat-card"]'),
    );
    assertEveryStatCardNavigable(cards);
  });

  it("error state: every stat-card still has a non-empty anchor href", async () => {
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
      http.get("/api/authors", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
      http.get("/api/loans", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
      http.get("/api/contacts", () =>
        HttpResponse.json({ error: "boom" }, { status: 500 }),
      ),
    );

    renderWithProviders(<Dashboard />);

    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toBeInTheDocument();
    });

    const cards = Array.from(
      document.querySelectorAll<HTMLElement>('[data-testid^="stat-card"]'),
    );
    assertEveryStatCardNavigable(cards);
  });
});
