import { describe, it, expect, vi } from "vitest";
import { BookOpen, X } from "lucide-react";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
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

  it("renders a command CTA as a button", async () => {
    const onClear = vi.fn();
    const { container } = renderWithProviders(
      <EmptyState
        icon={BookOpen}
        title="No matching books"
        action={{
          label: "Clear Filters",
          icon: X,
          onClick: onClear,
          variant: "outline",
        }}
      />,
    );
    const button = screen.getByRole("button", { name: "Clear Filters" });
    expect(button).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Clear Filters" })).toBeNull();

    await userEvent.click(button);
    expect(onClear).toHaveBeenCalledTimes(1);
    expect(container.querySelectorAll("svg").length).toBe(2);
  });

  it("does NOT render a CTA when `action` is omitted", () => {
    renderWithProviders(<EmptyState icon={BookOpen} title="No books yet" />);
    expect(screen.queryByRole("link")).toBeNull();
    expect(screen.queryByRole("button")).toBeNull();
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

describe("EmptyState compact wrapping", () => {
  it("lets compact content wrap so a long title plus an action cannot overflow", () => {
    renderWithProviders(
      <EmptyState
        icon={BookOpen}
        title="No settings match ‘a-very-long-query-string-typed-by-a-user’"
        action={{ label: "Reset filter", onClick: () => {} }}
        compact
      />,
    );
    const region = screen.getByRole("status");
    expect(region).toHaveClass("flex-row");
    expect(region).toHaveClass("flex-wrap");
  });
});
