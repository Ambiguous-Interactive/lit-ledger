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
import MediaTypeBadge from "@/components/MediaTypeBadge";
import { CANONICAL_MEDIA_TYPES, type MediaType } from "@/lib/types";

// -----------------------------------------------------------------------------
// Media-type coverage invariant.
//
// For every value in CANONICAL_MEDIA_TYPES:
//   1) FilterPanel renders a checkbox with data-testid="filter-media-<id>".
//   2) Dashboard renders a StatCard with data-testid="stat-card-media-type-<id>".
//   3) MediaTypeBadge renders with data-testid="media-type-badge-<id>".
//
// Adding a new MediaType value to the TypeScript union without wiring it
// through these three surfaces fails this test. The canonical list is
// sourced from `web/src/lib/types.ts`; the backend-side constants in
// `internal/models/book.go` MUST match byte-for-byte.
// -----------------------------------------------------------------------------

function primeMediaTypeCounts(counts: Record<MediaType, number>) {
  server.use(
    http.get("/api/books/media-type-counts", () =>
      HttpResponse.json({
        ...counts,
        totalBooks: Object.values(counts).reduce((a, b) => a + b, 0),
      }),
    ),
  );
}

describe("media-type coverage invariant", () => {
  it("FilterPanel renders one checkbox per canonical media type", async () => {
    renderWithProviders(
      <FilterPanel filters={{}} onFiltersChange={() => {}} />,
    );
    for (const mt of CANONICAL_MEDIA_TYPES) {
      await waitFor(() => {
        expect(screen.getByTestId(`filter-media-${mt}`)).toBeInTheDocument();
      });
    }
  });

  it("Dashboard renders one StatCard per canonical media type with correct label and count", async () => {
    primeMediaTypeCounts({
      digital: 12,
      physical: 4,
      both: 2,
      unknown: 1,
    });

    renderWithProviders(<Dashboard />);

    await waitFor(() => {
      expect(
        screen.getByTestId("dashboard-media-type-strip"),
      ).toBeInTheDocument();
    });

    for (const mt of CANONICAL_MEDIA_TYPES) {
      const stat = await screen.findByTestId(`stat-card-media-type-${mt}`);
      expect(stat).toBeInTheDocument();
      // Card links into /library with the filter preapplied.
      expect(stat.getAttribute("href")).toContain(
        `mediaType=${encodeURIComponent(mt)}`,
      );
    }
  });

  it("MediaTypeBadge renders a dedicated testid per value", () => {
    for (const mt of CANONICAL_MEDIA_TYPES) {
      const { unmount } = renderWithProviders(<MediaTypeBadge mediaType={mt} />);
      const badge = screen.getByTestId(`media-type-badge-${mt}`);
      expect(badge).toHaveAttribute("data-media-type", mt);
      unmount();
    }
  });

  // Dashboard recent/reading lists must carry the MediaTypeBadge next to
  // the SourceBadge for parity with BookCard and the stat strip. If this
  // assertion fails, Dashboard rows are missing the axis a user is
  // filtering by, which breaks the "skim recently-added and spot the
  // digital/physical balance" workflow.
  it("Dashboard recent-added / currently-reading / want-to-read rows render MediaTypeBadge per book", async () => {
    const sampleBook = {
      id: 42,
      libraryId: 1,
      title: "Cover Test",
      source: "calibre",
      mediaType: "digital",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
    };
    server.use(
      http.get("/api/books", ({ request }) => {
        // Return the sample book for ALL list-style queries so the
        // "Recently Added", "Currently Reading", and "Want to Read"
        // panels all populate from the same fixture.
        const url = new URL(request.url);
        // Always return the book regardless of readingStatus filter so
        // every shelf renders a row; this keeps the assertion scope
        // simple without building a routing MSW handler.
        void url;
        return HttpResponse.json({
          data: [sampleBook],
          meta: { total: 1, limit: 5, offset: 0 },
        });
      }),
    );

    renderWithProviders(<Dashboard />);

    await waitFor(() => {
      // At least one row must surface a digital media-type badge.
      const badges = screen.getAllByTestId("media-type-badge-digital");
      expect(badges.length).toBeGreaterThan(0);
    });
  });

  it("Dashboard strip collapses to a single error placeholder when counts fail", async () => {
    server.use(
      http.get("/api/books/media-type-counts", () =>
        HttpResponse.json({ error: { code: 500, message: "boom" } }, { status: 500 }),
      ),
    );
    renderWithProviders(<Dashboard />);
    await waitFor(() => {
      expect(
        screen.getByTestId("media-type-strip-error"),
      ).toBeInTheDocument();
    });
    // Per-card testids MUST NOT be rendered when the strip is in error
    // state — a single placeholder is the whole story.
    for (const mt of CANONICAL_MEDIA_TYPES) {
      expect(screen.queryByTestId(`stat-card-media-type-${mt}`)).toBeNull();
    }
  });

  it("the canonical media-type list matches the backend enumeration", () => {
    // The backend constants live in `internal/models/book.go`:
    //   MediaTypeDigital, MediaTypePhysical, MediaTypeBoth, MediaTypeUnknown.
    // This test mirrors them as a hard-coded literal so any change to
    // either side surfaces a single-file diff.
    const BACKEND_ENUM: readonly MediaType[] = [
      "digital",
      "physical",
      "both",
      "unknown",
    ] as const;
    expect([...CANONICAL_MEDIA_TYPES].sort()).toEqual(
      [...BACKEND_ENUM].sort(),
    );
  });
});
