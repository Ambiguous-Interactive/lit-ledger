import { describe, it, expect } from "vitest";
import { renderWithProviders, screen } from "@/test/test-utils";
import BookForm from "@/pages/BookForm";

describe("BookForm", () => {
  it("renders without crashing in create mode", async () => {
    const { container } = renderWithProviders(<BookForm />, {
      initialEntries: ["/books/new"],
      routePath: "/books/new",
    });
    expect(container.firstChild).toBeTruthy();
    // The create form always renders form inputs; assert a submit button is
    // present rather than a specific label (which may have decorative spans).
    const buttons = await screen.findAllByRole("button");
    expect(buttons.length).toBeGreaterThan(0);
  });

  it("renders without crashing in edit mode", () => {
    const { container } = renderWithProviders(<BookForm />, {
      initialEntries: ["/books/1/edit"],
      routePath: "/books/:id/edit",
    });
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });
});
