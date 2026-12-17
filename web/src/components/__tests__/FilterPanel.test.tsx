import { describe, it, expect, vi } from "vitest";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import FilterPanel from "@/components/FilterPanel";
import type { BookFilters } from "@/lib/types";

describe("FilterPanel design-system contract", () => {
  it("renders a named responsive filter panel with visible labeled controls", async () => {
    renderWithProviders(
      <FilterPanel filters={{ language: "en" }} onFiltersChange={() => {}} />,
    );

    const panel = screen.getByRole("region", {
      name: /filter and sort library/i,
    });
    expect(panel).toHaveAttribute("data-testid", "library-filter-panel");
    expect(panel).toHaveAttribute("data-active-filters", "true");
    expect(panel).toHaveClass("flex", "flex-col");

    expect(
      within(panel)
        .getByLabelText(/^category$/i)
        .closest('[data-form-field="filter-category"]'),
    ).toBeInTheDocument();
    expect(
      within(panel)
        .getByLabelText(/^tag$/i)
        .closest('[data-form-field="filter-tag"]'),
    ).toBeInTheDocument();
    expect(
      within(panel)
        .getByLabelText(/^language$/i)
        .closest('[data-form-field="filter-language"]'),
    ).toBeInTheDocument();
    expect(
      within(panel)
        .getByLabelText(/^reading status$/i)
        .closest('[data-form-field="filter-reading-status"]'),
    ).toBeInTheDocument();
    expect(
      within(panel)
        .getByLabelText(/^sort by$/i)
        .closest('[data-form-field="filter-sort"]'),
    ).toBeInTheDocument();
  });

  it("groups source and media-type checkboxes with visible legends", async () => {
    renderWithProviders(
      <FilterPanel filters={{}} onFiltersChange={() => {}} />,
    );

    const panel = screen.getByRole("region", {
      name: /filter and sort library/i,
    });
    const sources = await within(panel).findByRole("group", {
      name: /^source$/i,
    });
    const mediaTypes = within(panel).getByRole("group", {
      name: /^media type$/i,
    });

    expect(sources).toHaveAttribute("data-testid", "filter-panel-sources");
    expect(mediaTypes).toHaveAttribute(
      "data-testid",
      "filter-panel-media-types",
    );
    expect(within(sources).getByLabelText(/^calibre$/i)).toBeInTheDocument();
    expect(
      within(mediaTypes).getByLabelText(/^physical$/i),
    ).toBeInTheDocument();
  });

  it("marks inactive filters and exposes a clear-filters command only when needed", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn<(f: BookFilters) => void>();
    const { rerender } = renderWithProviders(
      <FilterPanel filters={{}} onFiltersChange={onChange} />,
    );

    const inactivePanel = screen.getByRole("region", {
      name: /filter and sort library/i,
    });
    expect(inactivePanel).toHaveAttribute("data-active-filters", "false");
    expect(
      within(inactivePanel).queryByRole("button", { name: /clear filters/i }),
    ).toBeNull();

    rerender(
      <FilterPanel
        filters={{ mediaTypes: ["physical"] }}
        onFiltersChange={onChange}
      />,
    );

    const activePanel = screen.getByRole("region", {
      name: /filter and sort library/i,
    });
    expect(activePanel).toHaveAttribute("data-active-filters", "true");

    await user.click(
      within(activePanel).getByRole("button", { name: /clear filters/i }),
    );
    expect(onChange).toHaveBeenCalledWith({});
  });
});

describe("FilterPanel source filter", () => {
  it("renders one checkbox per surfaced registry source", async () => {
    renderWithProviders(
      <FilterPanel filters={{}} onFiltersChange={() => {}} />,
    );
    // Default MSW registry surfaces: calibre, librarything, manual, ebook_sync.
    await waitFor(() => {
      expect(screen.getByTestId("filter-source-calibre")).toBeInTheDocument();
    });
    expect(
      screen.getByTestId("filter-source-librarything"),
    ).toBeInTheDocument();
    expect(screen.getByTestId("filter-source-manual")).toBeInTheDocument();
    expect(screen.getByTestId("filter-source-ebook_sync")).toBeInTheDocument();
    // csv/json are NOT surfaced.
    expect(screen.queryByTestId("filter-source-csv")).toBeNull();
    expect(screen.queryByTestId("filter-source-json")).toBeNull();
  });

  it("toggling a source checkbox emits a change with the new selection", async () => {
    const onChange = vi.fn<(f: BookFilters) => void>();
    const user = userEvent.setup();
    renderWithProviders(
      <FilterPanel filters={{}} onFiltersChange={onChange} />,
    );
    const calibre = await screen.findByTestId("filter-source-calibre");
    await user.click(calibre);
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ sources: ["calibre"] }),
    );
  });

  it("unchecking the last source clears the sources field (undefined, not empty array)", async () => {
    const onChange = vi.fn<(f: BookFilters) => void>();
    const user = userEvent.setup();
    renderWithProviders(
      <FilterPanel
        filters={{ sources: ["calibre"] }}
        onFiltersChange={onChange}
      />,
    );
    const calibre = await screen.findByTestId("filter-source-calibre");
    await user.click(calibre);
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ sources: undefined }),
    );
  });

  it("reflects pre-selected sources from the filters prop", async () => {
    renderWithProviders(
      <FilterPanel
        filters={{ sources: ["calibre", "manual"] }}
        onFiltersChange={() => {}}
      />,
    );
    const calibre = (await screen.findByTestId(
      "filter-source-calibre",
    )) as HTMLButtonElement;
    const manual = (await screen.findByTestId(
      "filter-source-manual",
    )) as HTMLButtonElement;
    const lt = (await screen.findByTestId(
      "filter-source-librarything",
    )) as HTMLButtonElement;
    // Radix Checkbox sets data-state=checked on the root when checked.
    expect(calibre.getAttribute("data-state")).toBe("checked");
    expect(manual.getAttribute("data-state")).toBe("checked");
    expect(lt.getAttribute("data-state")).toBe("unchecked");
  });
});
