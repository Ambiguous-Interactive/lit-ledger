/**
 * Vitest contract for the EnrichmentPanel Candidate Picker (Phase 1
 * source-query-resilience). Mirrors the four enforcement cases listed
 * in the metadata-enrichment-ux skill:
 *
 *   (i)   all sources agree above threshold → picker collapsed
 *   (ii)  sources disagree → picker expanded
 *   (iii) switching candidate re-derives the per-field grid
 *   (iv)  confidence badges have aria-label
 */
import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { http, HttpResponse } from "msw/http";

import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import EnrichmentPanel from "@/components/EnrichmentPanel";
import { deriveEffectiveResult } from "@/lib/enrichment";
import type { Book, EnrichmentResult } from "@/lib/types";
import matchingFixture from "../../../../testdata/metadata-matching-evaluation.json";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 42,
    libraryId: 1,
    title: "Original Title",
    source: "calibre",
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
    ...overrides,
  };
}

function stubEnrich(result: EnrichmentResult) {
  server.use(
    http.post("/api/books/:id/enrich", () =>
      HttpResponse.json({ data: result }),
    ),
  );
}

beforeEach(() => {
  window.localStorage.clear();
});
afterEach(() => {
  window.localStorage.clear();
});

/**
 * Canonical "all sources agree" fixture: each source's top candidate
 * shares ISBN-13 9780553293357 and confidence >= 0.9. The picker
 * should render collapsed with "Other matches (N)" available iff
 * there are non-primary candidates (N > 0). Each source returns one
 * candidate so the dedup yields a single group → no "Other matches"
 * affordance and no expanded set.
 */
const AGREE_RESULT: EnrichmentResult = {
  merged: {
    title: "Foundation",
    authors: ["Isaac Asimov"],
    isbn13: "9780553293357",
  },
  sources: [
    {
      source: "google",
      metadata: { title: "Foundation", authors: ["Isaac Asimov"], isbn13: "9780553293357" },
      candidates: [
        {
          metadata: {
            title: "Foundation",
            authors: ["Isaac Asimov"],
            isbn13: "9780553293357",
            publicationDate: "1951",
            coverUrl: "https://example.com/foundation-google.jpg",
          },
          confidence: 0.95,
          reason: "original",
        },
      ],
    },
    {
      source: "loc",
      metadata: { title: "Foundation", authors: ["Isaac Asimov"], isbn13: "9780553293357" },
      candidates: [
        {
          metadata: {
            title: "Foundation",
            authors: ["Isaac Asimov"],
            isbn13: "9780553293357",
            publicationDate: "1951",
          },
          confidence: 0.92,
          reason: "original",
        },
      ],
    },
  ],
};

/**
 * "Sources disagree" fixture: google returns the Asimov Foundation
 * (ISBN A), loc returns a different Foundation (ISBN B). Picker must
 * auto-expand and show both candidate cards.
 */
const DISAGREE_RESULT: EnrichmentResult = {
  merged: {
    title: "Foundation",
    isbn13: "9780553293357",
  },
  sources: [
    {
      source: "google",
      metadata: { title: "Foundation", isbn13: "9780553293357" },
      candidates: [
        {
          metadata: {
            title: "Foundation",
            authors: ["Isaac Asimov"],
            isbn13: "9780553293357",
            publicationDate: "1951",
          },
          confidence: 0.92,
          reason: "original",
        },
      ],
    },
    {
      source: "loc",
      metadata: { title: "Foundation: A Wholly Different Book", isbn13: "9780593099322" },
      candidates: [
        {
          metadata: {
            title: "Foundation: A Wholly Different Book",
            authors: ["Other Author"],
            isbn13: "9780593099322",
            publicationDate: "2010",
          },
          confidence: 0.88,
          reason: "original",
        },
      ],
    },
  ],
};

/**
 * "Multiple candidates per source" fixture: google returns two
 * candidates (the high-confidence Asimov and a lower-confidence
 * variant). Used by case (iii) to switch from the default to the
 * non-default candidate and assert per-field grid re-derivation.
 */
const MULTI_CANDIDATE_RESULT: EnrichmentResult = {
  merged: {
    title: "Foundation",
    isbn13: "9780553293357",
  },
  sources: [
    {
      source: "google",
      metadata: {
        title: "Foundation (Asimov)",
        isbn13: "9780553293357",
        pageCount: 200,
      },
      candidates: [
        {
          metadata: {
            title: "Foundation (Asimov)",
            authors: ["Isaac Asimov"],
            isbn13: "9780553293357",
            pageCount: 200,
            publicationDate: "1951",
          },
          confidence: 0.95,
          reason: "original",
        },
        {
          metadata: {
            title: "Foundation (Lower-Confidence Variant)",
            authors: ["Other"],
            isbn13: "9780306406157",
            pageCount: 800,
            publicationDate: "2020",
          },
          confidence: 0.5,
          reason: "stripped-decoration",
        },
      ],
    },
  ],
};

describe("EnrichmentPanel CandidatePicker", () => {
  it("(i) collapses when all sources agree above threshold", async () => {
    stubEnrich(AGREE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const picker = await screen.findByTestId("candidate-picker");
    // Both sources returned the same single candidate → only ONE
    // group → no "Other matches" affordance → picker is effectively
    // collapsed by virtue of having nothing extra to expand.
    expect(picker).toHaveAttribute("data-expanded", "false");
    expect(screen.queryByTestId("candidate-picker-others")).toBeNull();
    // The single primary card is rendered.
    expect(picker.textContent).toContain("Foundation");
  });

  it("(ii) auto-expands when sources disagree by ISBN-13", async () => {
    stubEnrich(DISAGREE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const picker = await screen.findByTestId("candidate-picker");
    expect(picker).toHaveAttribute("data-expanded", "true");
    // Both candidates rendered (primary + one in the "others" set).
    expect(screen.getByTestId("candidate-picker-others")).toBeInTheDocument();
    expect(picker.textContent).toContain("Foundation");
    expect(picker.textContent).toContain("Foundation: A Wholly Different Book");
  });

  it("shows both providers on one card for an equivalent ISBN-10 and ISBN-13", async () => {
    const pair = matchingFixture.holdout.find(
      ({ id }) => id === "isbn-equivalent-formats",
    )!;
    const result: EnrichmentResult = {
      merged: pair.records[0].metadata,
      sources: pair.records.map(({ source, metadata }) => ({
        source,
        metadata,
        candidates: [{ metadata, confidence: 1, reason: "isbn" }],
      })),
    };
    stubEnrich(result);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const picker = within(
      await screen.findByRole("region", { name: "Candidate picker" }),
    );
    const card = picker.getByRole("button", { name: /winter observatory/i });
    expect(within(card).getByText("Google Books")).toBeVisible();
    expect(within(card).getByText("Open Library")).toBeVisible();
    expect(picker.queryByRole("button", { name: /other matches/i })).toBeNull();

    await user.click(card);
    const dateRow = within(screen.getByTestId("enrichment-row-publicationDate"));
    const dateSource = dateRow.getByRole("combobox");
    await user.selectOptions(dateSource, "google");
    expect(dateRow.getByText("2015")).toBeVisible();
    await user.selectOptions(dateSource, "openlibrary");
    expect(dateRow.getByText("2015-10-04")).toBeVisible();

    const coverRow = within(screen.getByTestId("enrichment-row-coverUrl"));
    await user.selectOptions(coverRow.getByRole("combobox"), "openlibrary");
    expect(coverRow.getByRole("img")).toHaveAttribute(
      "src",
      result.sources[1].metadata?.coverUrl,
    );
  });

  it("(iii) selecting a non-default candidate re-derives the per-field grid", async () => {
    stubEnrich(MULTI_CANDIDATE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    // Wait for the per-field grid to render.
    await waitFor(() =>
      expect(screen.getByTestId("enrichment-row-title")).toBeInTheDocument(),
    );

    // Switch the source select for `title` to the google row so the
    // proposed-value cell shows the per-source value (driven by
    // effectiveResult.sources["google"].metadata.title).
    const select = screen.getByTestId("enrichment-select-title") as HTMLSelectElement;
    await user.selectOptions(select, "google");

    const titleRowBefore = screen.getByTestId("enrichment-row-title");
    expect(titleRowBefore.textContent).toContain("Foundation (Asimov)");

    // Pick the lower-confidence (non-default) candidate by clicking
    // its row in the picker. Even though the picker's own auto-expand
    // is false (single source, agreed), the second candidate is in
    // the "others" set when the picker is expanded — but we have one
    // source returning two candidates with very different
    // confidences (0.95 vs 0.5), which triggers auto-expand because
    // the FIRST card is 0.95 and the test threshold for "any source's
    // top candidate < 0.85" doesn't fire. So the picker is collapsed
    // by default. Open it manually so the lower-confidence card is
    // visible / clickable.
    const toggle = screen.queryByTestId("candidate-picker-toggle");
    if (toggle) {
      await user.click(toggle);
    }

    const otherCandidates = await screen.findByTestId("candidate-picker-others");
    const otherCard = within(otherCandidates).getByRole("button");
    await user.click(otherCard);

    // The per-field title row should re-derive: google's metadata
    // (the source that returned this candidate) is now the lower-
    // confidence candidate's metadata, so the proposed value flips.
    await waitFor(() => {
      const titleRowAfter = screen.getByTestId("enrichment-row-title");
      expect(titleRowAfter.textContent).toContain(
        "Foundation (Lower-Confidence Variant)",
      );
    });
  });

  it.each([
    {
      first: { title: "雪国", authors: ["川端康成"] },
      second: { title: "三体", authors: ["刘慈欣"] },
    },
    {
      first: { title: "Home", description: "First provider result" },
      second: { title: "Home", description: "Second provider result" },
    },
  ])(
    "applies the selected ISBN-less candidate ($second.title)",
    async ({ first, second }) => {
      const candidates = [
        { metadata: { ...first, pageCount: 120 }, confidence: 0.95 },
        { metadata: { ...second, pageCount: 360 }, confidence: 0.9 },
      ];
      stubEnrich({
        merged: candidates[0].metadata,
        sources: [
          { source: "google", candidates, metadata: candidates[0].metadata },
        ],
      });
      const user = userEvent.setup();
      renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
      await user.click(screen.getByRole("button", { name: /enrich/i }));
      const pageCount = await screen.findByTestId("enrichment-row-pageCount");
      expect(pageCount).toHaveTextContent("120");

      await user.click(
        await screen.findByRole("button", { name: /other matches/i }),
      );
      const other = within(
        screen.getByTestId("candidate-picker-others"),
      ).getByRole("button");
      expect(other).toHaveTextContent(second.title);
      await user.click(other);

      expect(other).toHaveAttribute("aria-pressed", "true");
      expect(screen.getByTestId("enrichment-row-pageCount")).toHaveTextContent(
        "360",
      );
    },
  );

  it("keeps an unverified ISBN candidate available for manual review", async () => {
    const metadata = { title: "Another Edition", pageCount: 512 };
    stubEnrich({
      merged: {},
      sources: [
        {
          source: "loc",
          metadata,
          candidates: [{ metadata, confidence: 1 }],
        },
      ],
    });
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const picker = await screen.findByTestId("candidate-picker");
    expect(
      within(picker).getByRole("button", { name: /another edition/i }),
    ).toBeInTheDocument();
    const source = screen.getByTestId("enrichment-select-pageCount");
    expect(source).toHaveValue("keep");
    await user.selectOptions(source, "loc");
    expect(screen.getByTestId("enrichment-row-pageCount")).toHaveTextContent(
      "512",
    );
  });

  // (v) deriveEffectiveResult is referentially stable for the
  // memoization the panel wraps it in. The panel uses
  // useMemo([enrichmentResult, selectedCandidateKey]) — verifying
  // the helper itself is a pure function of those two inputs is
  // what makes the manual memoization sound. The React Compiler is
  // NOT enabled in this project, so the wrapping useMemo is the
  // only thing keeping `rows` / `changeCount` from being recomputed
  // on every render.
  it("(v) deriveEffectiveResult is referentially stable for the same inputs", () => {
    // No override → returns the input unchanged (same reference).
    const passThrough = deriveEffectiveResult(MULTI_CANDIDATE_RESULT, null);
    expect(passThrough).toBe(MULTI_CANDIDATE_RESULT);

    // Two calls with the same override key produce structurally
    // equal results (the helper itself is pure). The wrapping
    // useMemo dedups by reference; we verify the structural
    // contract here so the dedup is safe.
    const a = deriveEffectiveResult(
      MULTI_CANDIDATE_RESULT,
      "isbn13:9780553293357",
    );
    const b = deriveEffectiveResult(
      MULTI_CANDIDATE_RESULT,
      "isbn13:9780553293357",
    );
    expect(a).not.toBe(MULTI_CANDIDATE_RESULT);
    expect(a).toEqual(b);

    // A null result short-circuits cleanly.
    expect(deriveEffectiveResult(null, null)).toBeNull();
    expect(deriveEffectiveResult(null, "any-key")).toBeNull();

    // An override that matches no candidate falls through to the
    // input unchanged (same reference).
    const noMatch = deriveEffectiveResult(MULTI_CANDIDATE_RESULT, "no-such-key");
    expect(noMatch).toBe(MULTI_CANDIDATE_RESULT);
  });

  it("(iv) confidence badges expose aria-label", async () => {
    stubEnrich(DISAGREE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await screen.findByTestId("candidate-picker");
    // Each candidate group has a confidence badge keyed by its
    // dedupKey. Walk the rendered badges and assert each carries an
    // aria-label of the canonical "Match confidence: NN%" shape.
    const badges = screen.getAllByLabelText(/^Match confidence: \d+%$/);
    expect(badges.length).toBeGreaterThanOrEqual(2);
    for (const b of badges) {
      expect(b).toHaveAttribute("aria-label");
      expect(b.getAttribute("aria-label")).toMatch(/^Match confidence: \d+%$/);
    }
  });
});
