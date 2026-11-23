import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import { renderWithProviders, screen, waitFor } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Dashboard from "@/pages/Dashboard";
// Import the shared caps constant from the ESLint rule — the rule and this
// test consume the same numbers. Raising a cap is a single-edit change.
import { DASHBOARD_DENSITY_CAPS } from "../../eslint-rules/dashboard-density-caps.js";

// -----------------------------------------------------------------------------
// Dashboard density invariant.
//
// The Dashboard must render no more <Card> or <StatCard> elements than
// `DASHBOARD_DENSITY_CAPS`. The caps reflect a deliberate "≤14 first-paint
// cards" budget (see the plan in `.llm/plans/the-main-ui-of-adaptive-chipmunk.md`).
//
// Counting semantic — shared with `lit-ledger/dashboard-density-cap`:
//   - StatCards: `[data-testid^="stat-card"]` (StatCard.tsx sets this on
//     both the link-wrapped and static branches).
//   - Cards: `[data-card-root="true"]` on the shadcn Card primitive root
//     (`web/src/components/ui/card.tsx`). We count top-level Cards only —
//     StatCards compose Card internally, so the Cards nested inside a
//     StatCard wrapper are excluded to mirror the AST rule's "opener-name
//     Card" count (which does not double-count the StatCard's internal
//     Card because the rule recognises StatCard and Card as distinct
//     opener identifiers).
// -----------------------------------------------------------------------------

function listWithTotal(total: number) {
  return { data: [], meta: { total, limit: 20, offset: 0 } };
}

describe("dashboard density caps", () => {
  it("StatCard count stays within cap in the success path", async () => {
    server.use(
      http.get("/api/books", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/authors", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/loans", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/contacts", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/books/media-type-counts", () =>
        HttpResponse.json({
          digital: 3,
          physical: 2,
          both: 1,
          unknown: 1,
          totalBooks: 7,
        }),
      ),
    );
    const { container } = renderWithProviders(<Dashboard />);

    await waitFor(() => {
      expect(screen.getByTestId("stat-card-books")).toBeInTheDocument();
    });

    const statCards = container.querySelectorAll<HTMLElement>(
      '[data-testid^="stat-card"]',
    );
    expect(statCards.length).toBeLessThanOrEqual(
      DASHBOARD_DENSITY_CAPS.statCard,
    );
  });

  it("Card count stays within cap in the success path", async () => {
    server.use(
      http.get("/api/books", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/authors", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/loans", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/contacts", () => HttpResponse.json(listWithTotal(1))),
      http.get("/api/books/media-type-counts", () =>
        HttpResponse.json({
          digital: 1,
          physical: 1,
          both: 0,
          unknown: 0,
          totalBooks: 2,
        }),
      ),
    );
    const { container } = renderWithProviders(<Dashboard />);

    // The reading-shelves and recent-activity Cards render synchronously —
    // wait for the top-level dashboard root as a cheap "page mounted"
    // signal.
    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });

    // Card primitive root is tagged with `data-card-root="true"` on its
    // outer <div>. Count only top-level Cards — StatCards compose Card
    // internally, so exclude nodes nested inside a StatCard wrapper to
    // match the AST rule's "opener-name Card" counting semantic.
    const allCards = Array.from(
      container.querySelectorAll<HTMLElement>('[data-card-root="true"]'),
    );
    const topLevelCards = allCards.filter(
      (el) => el.closest('[data-testid^="stat-card"]') === null,
    );
    expect(topLevelCards.length).toBeLessThanOrEqual(
      DASHBOARD_DENSITY_CAPS.card,
    );
  });
});
