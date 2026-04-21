import { describe, it, expect } from "vitest";
import { renderWithProviders, screen } from "@/test/test-utils";
import SearchPage from "@/pages/SearchPage";

describe("SearchPage", () => {
  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<SearchPage />, {
      initialEntries: ["/search"],
    });
    expect(container.firstChild).toBeTruthy();
    // The page always renders a search input, even when empty.
    await screen.findByRole("textbox");
  });

  it("renders with an initial query parameter", () => {
    const { container } = renderWithProviders(<SearchPage />, {
      initialEntries: ["/search?q=foo"],
    });
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });
});
