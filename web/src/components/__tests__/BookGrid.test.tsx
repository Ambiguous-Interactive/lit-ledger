import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import BookGrid from "@/components/BookGrid";

describe("BookGrid", () => {
  it("exposes the shared responsive grid contract and forwards div props", () => {
    render(
      <BookGrid
        aria-label="Catalog grid"
        className="custom-grid"
        id="catalog-grid"
      >
        <span>Grid item</span>
      </BookGrid>,
    );

    const grid = screen.getByTestId("library-grid");
    expect(grid).toHaveAttribute("id", "catalog-grid");
    expect(grid).toHaveAccessibleName("Catalog grid");
    expect(grid).toHaveAttribute("data-density", "comfortable");
    expect(grid).toHaveClass(
      "grid",
      "grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))]",
      "gap-4",
      "sm:gap-6",
      "custom-grid",
    );
    expect(screen.getByText("Grid item")).toBeInTheDocument();
  });
});
