import { describe, it, expect } from "vitest";

import { requireElement } from "@/test/dom-assertions";
import { renderWithProviders, screen } from "@/test/test-utils";
import { LinkedListRow } from "@/components/LinkedListRow";

describe("LinkedListRow", () => {
  it("renders as a <Link> with the correct href", () => {
    renderWithProviders(<LinkedListRow to="/books/42" primary="Moby Dick" />);
    const link = screen.getByRole("link");
    expect(link.getAttribute("href")).toBe("/books/42");
  });

  it("renders primary and optional secondary labels", () => {
    renderWithProviders(
      <LinkedListRow
        to="/books/42"
        primary="Moby Dick"
        secondary="Herman Melville"
      />,
    );
    expect(screen.getByText("Moby Dick")).toBeInTheDocument();
    expect(screen.getByText("Herman Melville")).toBeInTheDocument();
  });

  it("renders only primary when secondary is omitted", () => {
    renderWithProviders(<LinkedListRow to="/books/1" primary="Title Only" />);
    expect(screen.getByText("Title Only")).toBeInTheDocument();
  });

  it("renders zero-valued optional ReactNode slots", () => {
    renderWithProviders(
      <LinkedListRow
        to="/books/42"
        primary="Moby Dick"
        secondary={0}
        badges={0}
        trailing={0}
      />,
    );

    expect(screen.getAllByText("0")).toHaveLength(3);
  });

  it("does not render wrappers for non-rendering optional slots", () => {
    const { container } = renderWithProviders(
      <LinkedListRow
        to="/books/42"
        primary="Moby Dick"
        secondary={false}
        badges={<>{[]}</>}
        trailing=""
      />,
    );

    expect(screen.getByText("Moby Dick")).toBeInTheDocument();
    expect(
      container.querySelector('[data-linked-list-row-secondary="true"]'),
    ).toBeNull();
    expect(
      container.querySelector('[data-linked-list-row-badges="true"]'),
    ).toBeNull();
    expect(
      container.querySelector('[data-linked-list-row-trailing="true"]'),
    ).toBeNull();
  });

  it("renders trailing content on the right", () => {
    renderWithProviders(
      <LinkedListRow
        to="/books/42"
        primary="Moby Dick"
        trailing={<time>2024-01-01</time>}
      />,
    );
    expect(screen.getByText("2024-01-01")).toBeInTheDocument();
  });

  it("does not constrain rich trailing content to an inline wrapper", () => {
    renderWithProviders(
      <LinkedListRow
        to="/books/42"
        primary="Moby Dick"
        trailing={
          <div data-testid="trailing-block">
            <p>Returned yesterday</p>
          </div>
        }
      />,
    );

    expect(
      requireElement(
        screen.getByTestId("trailing-block").parentElement,
        "trailing wrapper",
      ).tagName,
    ).toBe("DIV");
  });

  it("renders badges when provided", () => {
    renderWithProviders(
      <LinkedListRow
        to="/books/42"
        primary="Moby Dick"
        badges={
          <>
            <span data-testid="badge-a">A</span>
            <span data-testid="badge-b">B</span>
          </>
        }
      />,
    );
    expect(screen.getByTestId("badge-a")).toBeInTheDocument();
    expect(screen.getByTestId("badge-b")).toBeInTheDocument();
  });

  it("is keyboard-focusable via native anchor semantics", () => {
    renderWithProviders(<LinkedListRow to="/books/42" primary="Moby Dick" />);
    const link = screen.getByRole("link") as HTMLAnchorElement;
    link.focus();
    expect(document.activeElement).toBe(link);
  });

  it("applies the truncate class to long primary text (CSS-based truncation)", () => {
    renderWithProviders(
      <LinkedListRow
        to="/books/42"
        primary="A very long primary label that would otherwise overflow"
      />,
    );
    const primaryNode = screen.getByText(
      "A very long primary label that would otherwise overflow",
    );
    expect(primaryNode.className).toMatch(/truncate/);
  });

  it("merges optional className onto the outer anchor", () => {
    renderWithProviders(
      <LinkedListRow
        to="/books/42"
        primary="Moby Dick"
        className="border-red-500"
      />,
    );
    const link = screen.getByRole("link");
    expect(link.className).toMatch(/border-red-500/);
    // Existing classes must still be present.
    expect(link.className).toMatch(/rounded-md/);
  });
});
