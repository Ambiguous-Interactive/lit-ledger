import { describe, it, expect } from "vitest";
import { renderWithProviders, screen } from "@/test/test-utils";
import NotFound from "@/pages/NotFound";

describe("NotFound", () => {
  it("renders without crashing", () => {
    renderWithProviders(<NotFound />);
    // 404 heading
    expect(screen.getByRole("heading")).toBeInTheDocument();
  });

  it("provides a link back to the dashboard", () => {
    renderWithProviders(<NotFound />);
    // Link role should point somewhere — use a forgiving matcher.
    const link = screen.getByRole("link");
    expect(link).toHaveAttribute("href", "/");
  });
});
