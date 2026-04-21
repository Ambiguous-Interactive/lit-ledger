import { describe, it, expect, vi } from "vitest";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import FilterPanel from "@/components/FilterPanel";
import type { BookFilters } from "@/lib/types";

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
