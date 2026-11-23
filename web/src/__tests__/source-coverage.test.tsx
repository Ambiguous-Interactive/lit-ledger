import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import FilterPanel from "@/components/FilterPanel";
import Dashboard from "@/pages/Dashboard";
import BookCard from "@/components/BookCard";
import type { Book, Source } from "@/lib/types";

// -----------------------------------------------------------------------------
// Media-source coverage invariant driven from the frontend.
//
// For every Surfaced=true entry in the (mocked) `GET /api/sources` registry:
//   1) FilterPanel renders a checkbox with data-testid="filter-source-<id>".
//   2) Dashboard renders a StatCard with data-testid="stat-card-source-<id>"
//      carrying the correct DisplayName.
//   3) BookCard renders a SourceBadge for a book whose `source` matches.
//
// Non-surfaced entries (csv/json) must NOT appear in FilterPanel or the
// Dashboard strip, but MAY be rendered by BookCard if a book row carries
// that id (preserves provenance visibility even for non-navigable sources).
//
// The fixture is the canonical full registry. If you add a new source to
// `internal/sources/registry.go`, mirror it in
// `web/src/test/msw-handlers.ts` and this test picks up the change for
// free — no per-id branches below.
// -----------------------------------------------------------------------------

const CANONICAL_REGISTRY: Source[] = [
  {
    id: "calibre",
    displayName: "Calibre",
    icon: "book-open",
    routeSlug: "calibre",
    surfaced: true,
  },
  {
    id: "librarything",
    displayName: "LibraryThing",
    icon: "library",
    routeSlug: "librarything",
    surfaced: true,
  },
  {
    id: "csv",
    displayName: "CSV Import",
    icon: "file-text",
    routeSlug: "csv",
    surfaced: false,
  },
  {
    id: "json",
    displayName: "JSON Import",
    icon: "file-json",
    routeSlug: "json",
    surfaced: false,
  },
  {
    id: "manual",
    displayName: "Manual",
    icon: "pencil",
    routeSlug: "manual",
    surfaced: true,
  },
  {
    id: "ebook_sync",
    displayName: "Ebook Sync",
    icon: "refresh-cw",
    routeSlug: "ebook-sync",
    surfaced: true,
  },
];

function primeRegistry(overrides?: Source[]) {
  const payload = overrides ?? CANONICAL_REGISTRY;
  server.use(
    http.get("/api/sources", () =>
      HttpResponse.json({
        data: payload,
        meta: { total: payload.length, limit: payload.length, offset: 0 },
      }),
    ),
  );
}

function primeSourceCounts(counts: Record<string, number>) {
  const rows = Object.entries(counts).map(([source, count]) => ({
    source,
    count,
  }));
  server.use(
    http.get("/api/books/source-counts", () =>
      HttpResponse.json({
        data: rows,
        meta: { total: rows.length, limit: rows.length, offset: 0 },
        totalBooks: rows.reduce((a, r) => a + r.count, 0),
        sum: rows.reduce((a, r) => a + r.count, 0),
      }),
    ),
  );
}

function surfacedIds(): string[] {
  return CANONICAL_REGISTRY.filter((s) => s.surfaced).map((s) => s.id);
}

function makeBook(source: string): Book {
  return {
    id: 1,
    libraryId: 1,
    title: `Book from ${source}`,
    source,
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
  };
}

describe("media-source coverage invariant", () => {
  it("FilterPanel renders one checkbox per surfaced registry entry", async () => {
    primeRegistry();
    renderWithProviders(
      <FilterPanel filters={{}} onFiltersChange={() => {}} />,
    );

    for (const id of surfacedIds()) {
      await waitFor(() => {
        expect(
          screen.getByTestId(`filter-source-${id}`),
        ).toBeInTheDocument();
      });
    }

    // Unsurfaced ids MUST NOT appear in the filter panel.
    const unsurfaced = CANONICAL_REGISTRY.filter((s) => !s.surfaced).map(
      (s) => s.id,
    );
    for (const id of unsurfaced) {
      expect(screen.queryByTestId(`filter-source-${id}`)).toBeNull();
    }
  });

  it("Dashboard renders one source StatCard per surfaced registry entry with the correct label", async () => {
    primeRegistry();
    primeSourceCounts({
      calibre: 3,
      librarything: 2,
      csv: 1,
      json: 0,
      manual: 4,
      ebook_sync: 5,
    });

    renderWithProviders(<Dashboard />);

    // Wait for the by-source strip to materialize (async registry fetch).
    await waitFor(() => {
      expect(screen.getByTestId("dashboard-source-strip")).toBeInTheDocument();
    });

    for (const source of CANONICAL_REGISTRY.filter((s) => s.surfaced)) {
      const stat = await screen.findByTestId(`stat-card-source-${source.id}`);
      expect(stat).toBeInTheDocument();
      // Label must match the registry DisplayName.
      expect(stat).toHaveTextContent(source.displayName);
    }

    // Unsurfaced entries must not have a stat card.
    for (const source of CANONICAL_REGISTRY.filter((s) => !s.surfaced)) {
      expect(screen.queryByTestId(`stat-card-source-${source.id}`)).toBeNull();
    }
  });

  it("BookCard renders a SourceBadge for a book with each registry source id", async () => {
    primeRegistry();
    for (const source of CANONICAL_REGISTRY) {
      const { unmount } = renderWithProviders(
        <BookCard book={makeBook(source.id)} />,
      );
      await waitFor(() => {
        const badge = screen.getByTestId("source-badge");
        expect(badge).toHaveAttribute("data-source", source.id);
        expect(badge).toHaveTextContent(source.displayName);
      });
      unmount();
    }
  });

  it("fails loudly when a newly-added registry entry is missing from the Dashboard strip fixture", async () => {
    // Add a synthetic "audible" surfaced source that the frontend code
    // should pick up automatically. The Dashboard MUST render a stat card
    // with that id — if the page ever stops iterating `surfaced`, this
    // test breaks and the invariant check fires.
    const withAudible: Source[] = [
      ...CANONICAL_REGISTRY,
      {
        id: "audible",
        displayName: "Audible",
        icon: "headphones",
        routeSlug: "audible",
        surfaced: true,
      },
    ];
    primeRegistry(withAudible);
    primeSourceCounts({
      calibre: 0,
      librarything: 0,
      csv: 0,
      json: 0,
      manual: 0,
      ebook_sync: 0,
      audible: 7,
    });

    renderWithProviders(<Dashboard />);
    await waitFor(() => {
      expect(
        screen.getByTestId("dashboard-source-strip"),
      ).toBeInTheDocument();
    });
    expect(
      await screen.findByTestId("stat-card-source-audible"),
    ).toHaveTextContent("Audible");
  });
});
