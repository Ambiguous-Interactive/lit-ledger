import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { http, HttpResponse } from "msw";

import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import EnrichmentPanel from "@/components/EnrichmentPanel";
import { PREFERRED_SOURCE_STORAGE_KEY } from "@/lib/enrichment";
import type { Book, EnrichmentResult } from "@/lib/types";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 42,
    title: "Original Title",
    source: "calibre",
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
    ...overrides,
  };
}

/**
 * A three-source enrichment fixture. Each source deliberately diverges on
 * at least one field so the tests can prove per-field selection changes
 * the proposed-value column.
 */
const THREE_SOURCE_RESULT: EnrichmentResult = {
  merged: {
    title: "Merged Title",
    description: "<p>Merged <strong>description</strong></p>",
    pageCount: 300,
    language: "en",
    publicationDate: "2020-01-01",
    coverUrl: "https://example.com/merged.jpg",
  },
  sources: [
    {
      source: "google",
      metadata: {
        title: "Google Title",
        description: "<p>Google description</p>",
        pageCount: 310,
        language: "en",
        coverUrl: "https://example.com/google.jpg",
      },
    },
    {
      source: "loc",
      metadata: {
        title: "LoC Title",
        description: "<p>LoC <em>rich</em> description</p>",
        publicationDate: "2020-02-02",
      },
    },
    {
      source: "openlibrary",
      metadata: {
        title: "OpenLib Title",
        coverUrl: "https://example.com/openlib.jpg",
        language: "fr",
      },
    },
  ],
};

function stubEnrich(result: EnrichmentResult) {
  server.use(
    http.post("/api/books/:id/enrich", () =>
      HttpResponse.json({ data: result }),
    ),
  );
}

/**
 * Captures the PUT body for the book-update mutation fired by Apply. Returns
 * a ref object the test can read after awaiting the update.
 */
function captureUpdate() {
  const ref: { body: Record<string, unknown> | null } = { body: null };
  server.use(
    http.put("/api/books/:id", async ({ request }) => {
      ref.body = (await request.json()) as Record<string, unknown>;
      return HttpResponse.json({ data: { id: 42 } });
    }),
  );
  return ref;
}

beforeEach(() => {
  window.localStorage.clear();
});

afterEach(() => {
  window.localStorage.clear();
});

describe("EnrichmentPanel per-field selector", () => {
  it("renders one row per applicable field populated across sources/merged", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await waitFor(() => {
      expect(screen.getByTestId("enrichment-row-title")).toBeInTheDocument();
    });
    expect(screen.getByTestId("enrichment-row-description")).toBeInTheDocument();
    expect(screen.getByTestId("enrichment-row-coverUrl")).toBeInTheDocument();
    expect(screen.getByTestId("enrichment-row-pageCount")).toBeInTheDocument();
    expect(screen.getByTestId("enrichment-row-language")).toBeInTheDocument();
    expect(screen.getByTestId("enrichment-row-publicationDate")).toBeInTheDocument();
    // subtitle is not populated by any source; no row.
    expect(screen.queryByTestId("enrichment-row-subtitle")).toBeNull();
  });

  it("changing the select updates the proposed value column", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const select = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;

    // Default: book has "Original Title" already, merged has "Merged Title";
    // because current != null, default is "keep".
    expect(select.value).toBe("keep");

    await user.selectOptions(select, "google");
    // Proposed column now shows Google Title.
    const row = screen.getByTestId("enrichment-row-title");
    expect(row.textContent).toContain("Google Title");

    await user.selectOptions(select, "loc");
    expect(
      screen.getByTestId("enrichment-row-title").textContent,
    ).toContain("LoC Title");
  });

  it("shows Unchanged badge when proposed equals current", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    // Book's current title exactly matches Google's title.
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook({ title: "Google Title" })} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const select = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    await user.selectOptions(select, "google");

    const row = screen.getByTestId("enrichment-row-title");
    expect(row.textContent).toContain("Unchanged");
    expect(row.textContent).not.toContain("Will change");
  });

  it("shows 'Will change' badge when proposed differs from current", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const select = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    await user.selectOptions(select, "google");

    const row = screen.getByTestId("enrichment-row-title");
    expect(row.textContent).toContain("Will change");
  });

  it("Apply button is disabled when no field would change", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    // Book already has all the values merged proposes — ensure coverImagePath
    // matches merged coverUrl so initial defaults don't accidentally set merged
    // on the coverUrl row.
    renderWithProviders(
      <EnrichmentPanel
        bookId={42}
        book={makeBook({
          title: "Original Title",
          description: "<p>keep</p>",
          pageCount: 100,
          language: "en",
          publicationDate: "2010-01-01",
          coverImagePath: "https://example.com/current.jpg",
        })}
      />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const applyBtn = (await screen.findByTestId(
      "enrichment-apply-button",
    )) as HTMLButtonElement;
    // All defaults should be "keep current" because the book has every field.
    expect(applyBtn.disabled).toBe(true);
  });

  it("Apply fires updateBook with per-field-selected values", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const captured = captureUpdate();
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await user.selectOptions(
      (await screen.findByTestId("enrichment-select-title")) as HTMLSelectElement,
      "google",
    );
    await user.selectOptions(
      screen.getByTestId("enrichment-select-description") as HTMLSelectElement,
      "loc",
    );
    await user.selectOptions(
      screen.getByTestId("enrichment-select-coverUrl") as HTMLSelectElement,
      "openlibrary",
    );

    await user.click(screen.getByTestId("enrichment-apply-button"));
    await waitFor(() => expect(captured.body).not.toBeNull());
    const body = captured.body as Record<string, unknown>;
    expect(body.title).toBe("Google Title");
    expect(body.description).toBe("<p>LoC <em>rich</em> description</p>");
    expect(body.coverImagePath).toBe("https://example.com/openlib.jpg");
  });

  it("apply error appears when book title is blank and no source populates title", async () => {
    const result: EnrichmentResult = {
      merged: { description: "<p>merged desc</p>" },
      sources: [
        { source: "google", metadata: { description: "<p>g desc</p>" } },
      ],
    };
    stubEnrich(result);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook({ title: "" })} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    // description row will default to "merged" because book has no desc.
    const applyBtn = (await screen.findByTestId(
      "enrichment-apply-button",
    )) as HTMLButtonElement;
    expect(applyBtn.disabled).toBe(false);
    await user.click(applyBtn);
    const err = await screen.findByTestId("enrichment-apply-error");
    expect(err.textContent).toMatch(/title/i);
  });

  it("persists preferred source across enrich cycles via localStorage", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    const { unmount } = renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-title",
      )) as HTMLSelectElement,
      "google",
    );
    expect(
      window.localStorage.getItem(PREFERRED_SOURCE_STORAGE_KEY),
    ).toBe("google");
    unmount();

    // Remount — new enrich cycle. Defaults should pre-select "google" on title.
    stubEnrich(THREE_SOURCE_RESULT);
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const select = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    expect(select.value).toBe("google");
  });

  it("renders description through SafeHtml (real <strong> in DOM, not text)", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    const { container } = renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    // Pick merged on description (default behavior because book has no desc)
    await screen.findByTestId("enrichment-row-description");
    // The merged description contains <strong>description</strong> — assert
    // the tag ended up in the DOM and not as escaped text.
    const descRow = screen.getByTestId("enrichment-row-description");
    expect(descRow.querySelector("strong")).not.toBeNull();
    expect(descRow.textContent).not.toContain("<strong>");
    // And no raw <script> tag leaked (SafeHtml sanitizes).
    expect(container.querySelector("script")).toBeNull();
  });

  it("renders a CoverPreview image for the cover field with the selected URL", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const select = (await screen.findByTestId(
      "enrichment-select-coverUrl",
    )) as HTMLSelectElement;
    await user.selectOptions(select, "openlibrary");

    const row = screen.getByTestId("enrichment-row-coverUrl");
    const imgs = row.querySelectorAll("img");
    const srcs = Array.from(imgs).map((i) => i.getAttribute("src"));
    expect(srcs).toContain("https://example.com/openlib.jpg");
  });

  it("each select has an accessible label tied to the field name", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const select = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    // The select is labeled via aria-labelledby pointing at the row header.
    const labelledBy = select.getAttribute("aria-labelledby");
    expect(labelledBy).toBeTruthy();
    const header = document.getElementById(labelledBy as string);
    expect(header?.textContent).toBe("Title");
  });
});

describe("EnrichmentPanel regression suite (adversarial round-1 fixes)", () => {
  // H1: when the state holds a source selection for a field the source no
  // longer populates (possible if a source disappears between enrich
  // cycles), buildApplyPayload must skip the counter/write instead of
  // counting a phantom "removed" change.
  it("H1: stale source selection after re-enrich does not count as a change", async () => {
    // Book has a real publicationDate. First enrich: loc populates it.
    // User picks loc on publicationDate.
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel
        bookId={42}
        book={makeBook({
          title: "Original Title",
          description: "<p>keep</p>",
          pageCount: 100,
          language: "en",
          publicationDate: "2005-05-05",
          coverImagePath: "https://example.com/current.jpg",
        })}
      />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-publicationDate",
      )) as HTMLSelectElement,
      "loc",
    );

    // Second enrich: a new fixture where loc does NOT populate
    // publicationDate. With only H1's fix, state still holds
    // {source:'loc', publicationDate}; without the skip, changeCount would
    // tick up to at least 1 (compareValues("2005-05-05", null) === "removed").
    const locMissingPubDate: EnrichmentResult = {
      merged: THREE_SOURCE_RESULT.merged,
      sources: THREE_SOURCE_RESULT.sources.map((s) =>
        s.source === "loc"
          ? { source: "loc", metadata: { title: "LoC Title" } }
          : s,
      ),
    };
    stubEnrich(locMissingPubDate);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    // Wait for re-seed to complete. The M1/M4 fixes coerce the state
    // selection to keep; the H1 fix makes buildApplyPayload skip even if
    // it slips through.
    await waitFor(() => {
      const applyBtn = screen.getByTestId(
        "enrichment-apply-button",
      ) as HTMLButtonElement;
      // Apply must never advertise a phantom "Apply 1 Change" for a row
      // where the write is a no-op.
      expect(applyBtn.textContent).not.toMatch(/Apply 1 Change/);
    });
  });

  // H1 (direct): when the user picks a source that doesn't populate the
  // field (forced via preferredSource-driven default), Apply must remain
  // disabled instead of showing "Apply 1 Change".
  it("H1: preferred-source pick that yields null resolved stays as no-change", async () => {
    // User's preferred source is google. google populates title but NOT
    // publicationDate. loc populates publicationDate. Book has neither.
    window.localStorage.setItem(PREFERRED_SOURCE_STORAGE_KEY, "google");
    const result: EnrichmentResult = {
      merged: {},
      sources: [
        { source: "google", metadata: { title: "Google T" } },
        { source: "loc", metadata: { publicationDate: "2022-01-01" } },
      ],
    };
    stubEnrich(result);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook({ title: "Keep T" })} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await screen.findByTestId("enrichment-row-publicationDate");

    // Reset title to keep and publicationDate to keep so we start from
    // zero-change state.
    await user.selectOptions(
      screen.getByTestId("enrichment-select-title") as HTMLSelectElement,
      "keep",
    );
    const pubSelect = screen.getByTestId(
      "enrichment-select-publicationDate",
    ) as HTMLSelectElement;
    await user.selectOptions(pubSelect, "keep");

    // Now try to pick "google" on publicationDate — but google isn't a
    // listed option for publicationDate, so the H2 hint appears and the
    // select stays at "keep". Apply remains disabled.
    expect(
      Array.from(pubSelect.options).map((o) => o.value),
    ).not.toContain("google");
    const applyBtn = screen.getByTestId(
      "enrichment-apply-button",
    ) as HTMLButtonElement;
    expect(applyBtn.disabled).toBe(true);
  });

  // H2: preferred-source missing hint appears under the row's select when
  // the user's remembered preferred source doesn't populate that field.
  it("H2: shows preferred-source-missing hint when preferred source doesn't supply field", async () => {
    window.localStorage.setItem(PREFERRED_SOURCE_STORAGE_KEY, "google");
    // Google does NOT populate publicationDate in THREE_SOURCE_RESULT.
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await screen.findByTestId("enrichment-row-publicationDate");
    const row = screen.getByTestId("enrichment-row-publicationDate");
    const hint = row.querySelector(
      '[data-testid="preferred-source-missing"]',
    );
    expect(hint).not.toBeNull();
    expect(hint?.textContent).toMatch(/Google Books/);
    // The title row, where google IS present, does not show the hint.
    const titleRow = screen.getByTestId("enrichment-row-title");
    expect(
      titleRow.querySelector('[data-testid="preferred-source-missing"]'),
    ).toBeNull();
  });

  // M1: re-enrich preserves manual picks when the selected source is still
  // valid against the new result.
  it("M1: re-enrich preserves prior manual source pick when still valid", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const titleSelect = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    await user.selectOptions(titleSelect, "google");
    expect(titleSelect.value).toBe("google");

    // Second enrich: same sources available.
    stubEnrich(THREE_SOURCE_RESULT);
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await waitFor(() => {
      const sel = screen.getByTestId(
        "enrichment-select-title",
      ) as HTMLSelectElement;
      expect(sel.value).toBe("google");
    });
  });

  // M2: slow PUT shows Loader2 and disables Apply during pending; then
  // resolves and shows success banner.
  it("M2: shows pending state and success banner on slow apply", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    let resolvePut: (() => void) | null = null;
    server.use(
      http.put("/api/books/:id", async () => {
        await new Promise<void>((r) => {
          resolvePut = r;
        });
        return HttpResponse.json({ data: { id: 42 } });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-title",
      )) as HTMLSelectElement,
      "google",
    );
    const applyBtn = screen.getByTestId(
      "enrichment-apply-button",
    ) as HTMLButtonElement;
    await user.click(applyBtn);

    // Pending: button disabled and contains an animate-spin loader.
    await waitFor(() => expect(applyBtn.disabled).toBe(true));
    expect(applyBtn.querySelector(".animate-spin")).not.toBeNull();

    // Resolve: success banner appears.
    resolvePut?.();
    await waitFor(() => {
      const matches = screen.getAllByText(/Changes applied successfully\./i);
      expect(matches.length).toBeGreaterThan(0);
    });
  });

  // M2: PUT 500 shows error banner and preserves fieldSources state.
  it("M2: PUT 500 shows error banner and preserves selections", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    server.use(
      http.put("/api/books/:id", () =>
        HttpResponse.json(
          { error: { message: "boom on server" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const titleSelect = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    await user.selectOptions(titleSelect, "google");
    await user.click(screen.getByTestId("enrichment-apply-button"));

    // Error banner (role=alert) appears.
    await waitFor(() => {
      expect(screen.getByRole("alert").textContent).toMatch(
        /Failed to apply changes/i,
      );
    });
    // Selection preserved.
    expect(
      (screen.getByTestId("enrichment-select-title") as HTMLSelectElement)
        .value,
    ).toBe("google");
  });

  // M3: Apply after a second enrich uses the currently-selected per-field
  // values, not stale ones from before the second enrich.
  it("M3: Apply after second enrich writes currently-selected values", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-title",
      )) as HTMLSelectElement,
      "google",
    );

    // Second enrich.
    stubEnrich(THREE_SOURCE_RESULT);
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    // Title pick preserved (M1). Flip it to loc.
    await waitFor(() => {
      expect(
        (screen.getByTestId(
          "enrichment-select-title",
        ) as HTMLSelectElement).value,
      ).toBe("google");
    });
    await user.selectOptions(
      screen.getByTestId(
        "enrichment-select-title",
      ) as HTMLSelectElement,
      "loc",
    );

    const captured = captureUpdate();
    await user.click(screen.getByTestId("enrichment-apply-button"));
    await waitFor(() => expect(captured.body).not.toBeNull());
    expect((captured.body as Record<string, unknown>).title).toBe(
      "LoC Title",
    );
  });

  // M4: a state holding a source no longer present in the new result must
  // not trigger a React controlled-select warning; the select should show
  // "Keep current" locally.
  it("M4: removed source between enrich cycles: no warning, select shows keep", async () => {
    const errors: unknown[] = [];
    const spy = vi
      .spyOn(console, "error")
      .mockImplementation((...args: unknown[]) => {
        errors.push(args);
      });
    try {
      stubEnrich(THREE_SOURCE_RESULT);
      const user = userEvent.setup();
      renderWithProviders(
        <EnrichmentPanel bookId={42} book={makeBook()} />,
      );
      await user.click(screen.getByRole("button", { name: /enrich/i }));
      const titleSelect = (await screen.findByTestId(
        "enrichment-select-title",
      )) as HTMLSelectElement;
      await user.selectOptions(titleSelect, "google");

      // Second enrich: google is gone.
      const withoutGoogle: EnrichmentResult = {
        merged: THREE_SOURCE_RESULT.merged,
        sources: THREE_SOURCE_RESULT.sources.filter(
          (s) => s.source !== "google",
        ),
      };
      stubEnrich(withoutGoogle);
      await user.click(screen.getByRole("button", { name: /enrich/i }));

      await waitFor(() => {
        const sel = screen.getByTestId(
          "enrichment-select-title",
        ) as HTMLSelectElement;
        // Coerced locally to keep since google is no longer present.
        expect(sel.value).toBe("keep");
      });

      // No React controlled-input warning was logged.
      const controlledWarning = errors.some((args) =>
        JSON.stringify(args).includes(
          "changing an uncontrolled input",
        ) ||
        JSON.stringify(args).includes(
          "value prop on",
        ),
      );
      expect(controlledWarning).toBe(false);
    } finally {
      spy.mockRestore();
    }
  });

  // M5: sr-only explanation text when Apply is disabled due to no changes.
  it("M5: sr-only explanation present when Apply disabled due to no changes", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel
        bookId={42}
        book={makeBook({
          title: "Original Title",
          description: "<p>keep</p>",
          pageCount: 100,
          language: "en",
          publicationDate: "2010-01-01",
          coverImagePath: "https://example.com/current.jpg",
        })}
      />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await screen.findByTestId("enrichment-apply-button");
    const explanation = screen.getByTestId("apply-disabled-explanation");
    expect(explanation.textContent).toMatch(/No changes selected/i);
  });

  it("M5: sr-only explanation absent when Apply is enabled", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-title",
      )) as HTMLSelectElement,
      "google",
    );
    expect(
      screen.queryByTestId("apply-disabled-explanation"),
    ).toBeNull();
  });

  // L4: explicit "Keep current" / "Merged" picks clear the preferred-source
  // from localStorage.
  it("L4: Keep picks clear preferredSource storage", async () => {
    window.localStorage.setItem(PREFERRED_SOURCE_STORAGE_KEY, "google");
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const titleSelect = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    await user.selectOptions(titleSelect, "keep");
    expect(
      window.localStorage.getItem(PREFERRED_SOURCE_STORAGE_KEY),
    ).toBeNull();
  });

  it("L4: Merged picks clear preferredSource storage", async () => {
    window.localStorage.setItem(PREFERRED_SOURCE_STORAGE_KEY, "google");
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel bookId={42} book={makeBook()} />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const titleSelect = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    await user.selectOptions(titleSelect, "merged");
    expect(
      window.localStorage.getItem(PREFERRED_SOURCE_STORAGE_KEY),
    ).toBeNull();
  });
});

// Silence the stray console.error noise from react-query in test teardown.
vi.spyOn(console, "error").mockImplementation(() => {});
