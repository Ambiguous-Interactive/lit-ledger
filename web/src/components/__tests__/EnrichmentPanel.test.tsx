import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { http, HttpResponse } from "msw/http";
import { QueryClient } from "@tanstack/react-query";

import { server } from "@/test/msw-server";
import {
  makeTestQueryClient,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import EnrichmentPanel from "@/components/EnrichmentPanel";
import { PREFERRED_SOURCE_STORAGE_KEY } from "@/lib/enrichment";
import type { Book, EnrichmentResult } from "@/lib/types";
import { requireElement } from "@/test/dom-assertions";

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

function expectSharedBanner(
  banner: HTMLElement,
  expectedText: string | RegExp,
) {
  const title = requireElement(
    banner.querySelector('[data-banner-title="true"]'),
    "shared banner title",
  );
  expect(title).toHaveTextContent(expectedText);
}

beforeEach(() => {
  window.localStorage.clear();
});

afterEach(() => {
  window.localStorage.clear();
});

describe("EnrichmentPanel per-field selector", () => {
  it("renders returned source summaries as a named semantic list", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);

    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const sources = await screen.findByRole("list", { name: "Sources" });
    expect(sources).toHaveAttribute("data-testid", "enrichment-source-summary");
    expect(screen.getByRole("heading", { name: "Sources" })).toHaveAttribute(
      "id",
      "enrichment-sources-heading",
    );
    expect(
      screen.getAllByRole("listitem", { name: /source summary/i }),
    ).toHaveLength(3);
  });

  it("renders previous enrichment sources as a named semantic list", async () => {
    server.use(
      http.get("/api/books/:id/metadata-sources", () =>
        HttpResponse.json({
          data: [
            {
              id: 1,
              bookId: 42,
              source: "google",
              fetchedAt: "2024-02-03T04:05:06Z",
            },
            {
              id: 2,
              bookId: 42,
              source: "openlibrary",
              fetchedAt: "2024-02-04T04:05:06Z",
            },
          ],
          meta: { total: 2, limit: 20, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);

    const previous = await screen.findByRole("list", {
      name: "Previous Enrichments",
    });
    expect(previous).toHaveAttribute(
      "data-testid",
      "enrichment-previous-sources",
    );
    expect(
      screen.getByRole("heading", { name: "Previous Enrichments" }),
    ).toHaveAttribute("id", "enrichment-previous-heading");
    expect(
      screen.getAllByRole("listitem", { name: /previous enrichment/i }),
    ).toHaveLength(2);
  });

  it("renders one row per applicable field populated across sources/merged", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await waitFor(() => {
      expect(screen.getByTestId("enrichment-row-title")).toBeInTheDocument();
    });
    expect(
      screen.getByTestId("enrichment-row-description"),
    ).toBeInTheDocument();
    expect(screen.getByTestId("enrichment-row-coverUrl")).toBeInTheDocument();
    expect(screen.getByTestId("enrichment-row-pageCount")).toBeInTheDocument();
    expect(screen.getByTestId("enrichment-row-language")).toBeInTheDocument();
    expect(
      screen.getByTestId("enrichment-row-publicationDate"),
    ).toBeInTheDocument();
    // subtitle is not populated by any source; no row.
    expect(screen.queryByTestId("enrichment-row-subtitle")).toBeNull();
  });

  it("renders the apply block as a named table with described actions", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);

    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const table = await screen.findByRole("table", { name: "Apply to Book" });
    expect(table).toHaveAttribute("data-testid", "enrichment-apply-table");
    expect(table).toHaveAccessibleDescription(
      /Pick a source per field\. The current value is on the left; the proposed value is on the right\./i,
    );

    const actions = screen.getByRole("group", {
      name: /apply enrichment changes/i,
    });
    expect(
      within(actions).getByRole("button", {
        name: (accessibleName) =>
          accessibleName === "Apply Changes" ||
          (accessibleName.startsWith("Apply ") &&
            accessibleName.endsWith(" Changes")),
      }),
    ).toBeInTheDocument();
    expect(
      within(actions).getByRole("button", { name: /dismiss/i }),
    ).toBeInTheDocument();
  });

  it("changing the select updates the proposed value column", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
    expect(screen.getByTestId("enrichment-row-title").textContent).toContain(
      "LoC Title",
    );
  });

  it("shows Unchanged badge when proposed equals current", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    // Book's current title exactly matches Google's title.
    renderWithProviders(
      <EnrichmentPanel
        bookId={42}
        book={makeBook({ title: "Google Title" })}
      />,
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-title",
      )) as HTMLSelectElement,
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
    // Fix 3: a URL-shaped cover value lands on coverImageUrl, NOT
    // coverImagePath. The Cover-routing helper splits the value and
    // explicitly clears the other field (null) so the backend doesn't
    // keep a stale path beating the new URL.
    expect(body.coverImageUrl).toBe("https://example.com/openlib.jpg");
    expect(body.coverImagePath).toBeNull();
  });

  it("omits an existing cover when applying other fields", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const captured = captureUpdate();
    const user = userEvent.setup();
    renderWithProviders(
      <EnrichmentPanel
        bookId={42}
        book={makeBook({ coverImagePath: "Original/cover.jpg" })}
      />,
    );
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await user.selectOptions(
      await screen.findByTestId("enrichment-select-title"),
      "google",
    );

    await user.click(screen.getByTestId("enrichment-apply-button"));
    await waitFor(() => expect(captured.body).not.toBeNull());
    expect(captured.body).toMatchObject({ title: "Google Title" });
    expect(captured.body).not.toHaveProperty("coverImagePath");
    expect(captured.body).not.toHaveProperty("coverImageUrl");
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
    expect(err).toHaveAttribute("role", "alert");
    expectSharedBanner(err, /title/i);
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
    expect(window.localStorage.getItem(PREFERRED_SOURCE_STORAGE_KEY)).toBe(
      "google",
    );
    unmount();

    // Remount — new enrich cycle. Defaults should pre-select "google" on title.
    stubEnrich(THREE_SOURCE_RESULT);
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const select = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    expect(select).toHaveAccessibleName("Title source");
    // The select is labeled via aria-labelledby pointing at the row header and
    // the hidden control-purpose label.
    const labelledBy = select.getAttribute("aria-labelledby");
    expect(labelledBy).toBeTruthy();
    const labelIds = (labelledBy ?? "").split(/\s+/);
    expect(labelIds).toHaveLength(2);
    const header = requireElement(
      document.getElementById(labelIds[0]),
      "enrichment field header",
    );
    expect(header).toHaveTextContent("Title");
    const purpose = requireElement(
      document.getElementById(labelIds[1]),
      "enrichment source select purpose label",
    );
    expect(purpose).toHaveTextContent("source");
  });

  it("surfaces enrichment fetch failures through the shared error banner", async () => {
    server.use(
      http.post("/api/books/:id/enrich", () =>
        HttpResponse.json(
          { error: { message: "metadata provider failed" } },
          { status: 500 },
        ),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);

    await user.click(screen.getByRole("button", { name: /enrich/i }));

    const alert = await screen.findByRole("alert");
    expectSharedBanner(alert, /Failed to fetch metadata/i);
    expect(alert).toHaveTextContent(/metadata provider failed/i);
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
    expect(Array.from(pubSelect.options).map((o) => o.value)).not.toContain(
      "google",
    );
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await screen.findByTestId("enrichment-row-publicationDate");
    const row = screen.getByTestId("enrichment-row-publicationDate");
    const hint = requireElement(
      row.querySelector('[data-testid="preferred-source-missing"]'),
      "preferred source missing hint",
    );
    expect(hint).toHaveTextContent(/Google Books/);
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
    const putControl: { resolve?: () => void } = {};
    server.use(
      http.put("/api/books/:id", async () => {
        await new Promise<void>((r) => {
          putControl.resolve = r;
        });
        return HttpResponse.json({ data: { id: 42 } });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
    putControl.resolve?.();
    await waitFor(() => {
      const status = screen.getByRole("status");
      expectSharedBanner(status, /Changes applied successfully\./i);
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    const titleSelect = (await screen.findByTestId(
      "enrichment-select-title",
    )) as HTMLSelectElement;
    await user.selectOptions(titleSelect, "google");
    await user.click(screen.getByTestId("enrichment-apply-button"));

    // Error banner (role=alert) appears.
    await waitFor(() => {
      const alert = screen.getByRole("alert");
      expectSharedBanner(alert, /Failed to apply changes/i);
      expect(alert).toHaveTextContent(/boom on server/i);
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
        (screen.getByTestId("enrichment-select-title") as HTMLSelectElement)
          .value,
      ).toBe("google");
    });
    await user.selectOptions(
      screen.getByTestId("enrichment-select-title") as HTMLSelectElement,
      "loc",
    );

    const captured = captureUpdate();
    await user.click(screen.getByTestId("enrichment-apply-button"));
    await waitFor(() => expect(captured.body).not.toBeNull());
    expect((captured.body as Record<string, unknown>).title).toBe("LoC Title");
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
      renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
      const controlledWarning = errors.some(
        (args) =>
          JSON.stringify(args).includes("changing an uncontrolled input") ||
          JSON.stringify(args).includes("value prop on"),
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-title",
      )) as HTMLSelectElement,
      "google",
    );
    expect(screen.queryByTestId("apply-disabled-explanation")).toBeNull();
  });

  // L4: explicit "Keep current" / "Merged" picks clear the preferred-source
  // from localStorage.
  it("L4: Keep picks clear preferredSource storage", async () => {
    window.localStorage.setItem(PREFERRED_SOURCE_STORAGE_KEY, "google");
    stubEnrich(THREE_SOURCE_RESULT);
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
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

describe("EnrichmentPanel cover routing (Fix 3)", () => {
  // The bug: a URL picked from a metadata source landed in `coverImagePath`,
  // which the backend cover handler resolves against the local Calibre
  // library root → 404 forever. The fix: `routeCoverValue` splits a URL-
  // shaped pick onto `coverImageUrl` (and clears the stale path) and a
  // path-shaped pick onto `coverImagePath` (and clears the URL). Apply
  // MUST send BOTH keys so the backend writes both columns deterministically.

  it("URL-shaped cover pick sends coverImageUrl and clears coverImagePath", async () => {
    stubEnrich(THREE_SOURCE_RESULT);
    const captured = captureUpdate();
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-coverUrl",
      )) as HTMLSelectElement,
      "openlibrary",
    );

    await user.click(screen.getByTestId("enrichment-apply-button"));
    await waitFor(() => expect(captured.body).not.toBeNull());
    const body = captured.body as Record<string, unknown>;
    // URL-shaped → coverImageUrl set, coverImagePath cleared (null, not
    // undefined — we explicitly clear so the backend treats it as "drop").
    expect(body.coverImageUrl).toBe("https://example.com/openlib.jpg");
    expect(body.coverImagePath).toBeNull();
  });

  it("path-shaped cover pick sends coverImagePath and clears coverImageUrl", async () => {
    // Build a fixture where one source returns a relative path (Calibre-
    // style filename) for coverUrl. The router must NOT route this onto
    // `coverImageUrl`.
    const result: EnrichmentResult = {
      merged: { coverUrl: "Smith/Book/cover.jpg" },
      sources: [
        {
          source: "calibre",
          metadata: { coverUrl: "Smith/Book/cover.jpg" },
        },
      ],
    };
    stubEnrich(result);
    const captured = captureUpdate();
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />);
    await user.click(screen.getByRole("button", { name: /enrich/i }));

    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-coverUrl",
      )) as HTMLSelectElement,
      "calibre",
    );

    await user.click(screen.getByTestId("enrichment-apply-button"));
    await waitFor(() => expect(captured.body).not.toBeNull());
    const body = captured.body as Record<string, unknown>;
    expect(body.coverImagePath).toBe("Smith/Book/cover.jpg");
    expect(body.coverImageUrl).toBeNull();
  });
});

describe("EnrichmentPanel cache invalidation (Fix 2)", () => {
  // Apply success must invalidate three React Query keys so every cache
  // surface a successful apply touches refreshes:
  //
  //   - ["books"] — the Library list (covers, titles, etc. shown in the grid).
  //     React Query treats a shorter key as a prefix match, so this also
  //     covers the single-book detail key, but the panel keeps the explicit
  //     ["books", bookId] invalidation for clarity.
  //   - ["books", bookId] — the BookDetail page (also covered by the
  //     ["books"] prefix invalidation; the explicit call is documentation).
  //   - ["books", bookId, "metadata-sources"] — the metadata-sources side
  //     panel, so a re-enrich after apply re-derives against the post-apply
  //     book state. Previously only `enrich.onSuccess` invalidated this; the
  //     bug was that an apply-then-re-enrich showed stale source rows.
  //
  // Spying on queryClient.invalidateQueries lets us assert the contract
  // without coupling to the React Query internals.

  function setupApply() {
    stubEnrich(THREE_SOURCE_RESULT);
    server.use(
      http.put("/api/books/:id", () =>
        HttpResponse.json({
          data: { id: 42, updatedAt: "2024-06-15T12:00:00Z" },
        }),
      ),
    );
    const queryClient = makeTestQueryClient();
    const spy = vi.spyOn(queryClient, "invalidateQueries");
    return { queryClient, spy };
  }

  async function triggerApply(
    queryClient: QueryClient,
    spy: ReturnType<typeof vi.spyOn>,
  ) {
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentPanel bookId={42} book={makeBook()} />, {
      queryClient,
    });
    await user.click(screen.getByRole("button", { name: /enrich/i }));
    await user.selectOptions(
      (await screen.findByTestId(
        "enrichment-select-title",
      )) as HTMLSelectElement,
      "google",
    );
    // Reset the spy so subsequent assertions only count the apply path's
    // invalidations (the enrich path also invalidates `metadata-sources`,
    // which would otherwise pollute the count).
    spy.mockClear();
    await user.click(screen.getByTestId("enrichment-apply-button"));
  }

  function invalidatedKeys(spy: ReturnType<typeof vi.spyOn>): unknown[][] {
    // Each invalidateQueries call is `(filter)` where filter is
    // `{ queryKey: [...] }`. Return only the queryKeys for easy
    // arrayContains-style assertions.
    const calls = spy.mock.calls as Array<[{ queryKey?: unknown[] }?]>;
    return calls
      .map(
        (args) => (args[0] as { queryKey?: unknown[] } | undefined)?.queryKey,
      )
      .filter((k): k is unknown[] => Array.isArray(k));
  }

  it("invalidates ['books'] on apply success (refreshes Library list)", async () => {
    const { queryClient, spy } = setupApply();
    await triggerApply(queryClient, spy);
    await waitFor(() => {
      const keys = invalidatedKeys(spy);
      expect(keys).toContainEqual(["books"]);
    });
  });

  it("invalidates ['books', bookId] on apply success (refreshes BookDetail)", async () => {
    const { queryClient, spy } = setupApply();
    await triggerApply(queryClient, spy);
    await waitFor(() => {
      const keys = invalidatedKeys(spy);
      expect(keys).toContainEqual(["books", 42]);
    });
  });

  it("invalidates ['books', bookId, 'metadata-sources'] on apply success", async () => {
    const { queryClient, spy } = setupApply();
    await triggerApply(queryClient, spy);
    await waitFor(() => {
      const keys = invalidatedKeys(spy);
      expect(keys).toContainEqual(["books", 42, "metadata-sources"]);
    });
  });

  it("invalidates all three keys exactly (no stray invalidations)", async () => {
    // Lock the surface so a future change that adds an invalidation has
    // to update this test — keeps the contract from accidentally widening
    // (which would slow down apply by triggering needless refetches).
    const { queryClient, spy } = setupApply();
    await triggerApply(queryClient, spy);
    await waitFor(() => {
      const keys = invalidatedKeys(spy);
      // Use a sorted JSON string for a stable equality check.
      const sorted = keys.map((k) => JSON.stringify(k)).sort();
      expect(sorted).toEqual(
        [
          JSON.stringify(["books"]),
          JSON.stringify(["books", 42]),
          JSON.stringify(["books", 42, "metadata-sources"]),
        ].sort(),
      );
    });
  });
});

// Silence the stray console.error noise from react-query in test teardown.
vi.spyOn(console, "error").mockImplementation(() => {});
