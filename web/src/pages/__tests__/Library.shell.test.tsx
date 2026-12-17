import { describe, expect, it } from "vitest";

import Library from "@/pages/Library";
import { renderWithProviders, screen } from "@/test/test-utils";

describe("Library page shell", () => {
  it("renders the default catalog state inside the production page shell", async () => {
    const { container } = renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    const shell = await screen.findByTestId("library-root");
    expect(shell).toHaveAttribute("data-page-shell", "library");
    expect(
      container.querySelector('[data-page-header="library"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Library catalog")).toHaveClass("ll-eyebrow");
    const heading = screen.getByRole("heading", { name: "Library" });
    expect(heading).toHaveClass("ll-serif");
    expect(heading.className).not.toContain("text-[");
  });

  it("renders the search state through the same shell contract", async () => {
    const { container } = renderWithProviders(<Library />, {
      initialEntries: ["/library?q=foundation"],
      routePath: "/library",
    });

    const shell = await screen.findByTestId("library-root");
    expect(shell).toHaveAttribute("data-page-shell", "library");
    expect(
      container.querySelector('[data-page-header="library"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Catalog search")).toHaveClass("ll-eyebrow");
    const heading = screen.getByRole("heading", {
      name: "Search: 'foundation'",
    });
    expect(heading).toHaveClass("ll-serif");
    expect(heading.className).not.toContain("text-[");
    expect(
      screen.getByRole("link", { name: /back to library/i }),
    ).toHaveAttribute("href", "/library");
  });
});
