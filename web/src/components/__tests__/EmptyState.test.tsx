import { describe, it, expect } from "vitest";
import { BookOpen } from "lucide-react";

import { renderWithProviders, screen } from "@/test/test-utils";
import EmptyState from "@/components/EmptyState";
import { requireElement } from "@/test/dom-assertions";

describe("EmptyState", () => {
  it("renders title and description", () => {
    renderWithProviders(
      <EmptyState
        icon={BookOpen}
        title="No books yet"
        description="Add your first book to get started."
      />,
    );
    expect(screen.getByText("No books yet")).toBeInTheDocument();
    expect(
      screen.getByText("Add your first book to get started."),
    ).toBeInTheDocument();
  });

  it("renders the icon (SVG) once", () => {
    const { container } = renderWithProviders(
      <EmptyState icon={BookOpen} title="No books yet" />,
    );
    const svgs = container.querySelectorAll("svg");
    expect(svgs.length).toBe(1);
  });

  it("renders a CTA link to the right href when `action` provided", () => {
    renderWithProviders(
      <EmptyState
        icon={BookOpen}
        title="No books yet"
        action={{ label: "Add Book", to: "/books/new" }}
      />,
    );
    const link = screen.getByRole("link", { name: "Add Book" });
    expect(link).toBeInTheDocument();
    expect(link.getAttribute("href")).toBe("/books/new");
  });

  it("does NOT render a CTA when `action` is omitted", () => {
    renderWithProviders(<EmptyState icon={BookOpen} title="No books yet" />);
    expect(screen.queryByRole("link")).toBeNull();
  });

  it('outer container has data-empty-state="true" and role="status"', () => {
    const { container } = renderWithProviders(
      <EmptyState icon={BookOpen} title="No books yet" />,
    );
    const root = requireElement(
      container.querySelector("[data-empty-state]"),
      "empty state root",
    );
    expect(root).toHaveAttribute("data-empty-state", "true");
    expect(root).toHaveAttribute("role", "status");
  });

  it("does NOT use `text-destructive` className (success state must not look like an error)", () => {
    const { container } = renderWithProviders(
      <EmptyState
        icon={BookOpen}
        title="No books yet"
        description="Add your first book to get started."
        action={{ label: "Add Book", to: "/books/new" }}
      />,
    );
    expect(container.querySelector(".text-destructive")).toBeNull();
  });

  it('compact mode exposes data-compact="true"', () => {
    const { container } = renderWithProviders(
      <EmptyState icon={BookOpen} title="No books yet" compact />,
    );
    const root = requireElement(
      container.querySelector("[data-empty-state]"),
      "compact empty state root",
    );
    expect(root).toHaveAttribute("data-compact", "true");
    expect(screen.getByText("No books yet")).toBeInTheDocument();
  });
});
