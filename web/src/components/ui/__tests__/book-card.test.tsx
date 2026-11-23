import { beforeEach, describe, expect, it } from "vitest";
import { createElement } from "react";
import { Link } from "react-router-dom";

import { BookCard } from "@/components/ui/book-card";
import { Button } from "@/components/ui/button";
import type { Book } from "@/lib/types";
import { renderWithProviders, screen } from "@/test/test-utils";
import {
  captureCoverRequests,
  type CapturedCoverRequests,
} from "@/test/cover-requests";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 42,
    libraryId: 1,
    title: "Foundation",
    source: "",
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
    ...overrides,
  };
}

const COVER_RE = /^\/api\/books\/42\/cover\?v=[^&]+$/;

let covers: CapturedCoverRequests;

beforeEach(() => {
  covers = captureCoverRequests();
});

describe("ui BookCard", () => {
  it("renders a uniform clickable catalog card", () => {
    renderWithProviders(
      <BookCard
        book={makeBook({
          subtitle: "The first Foundation novel",
          language: "en",
          mediaType: "digital",
        })}
      />,
    );

    const link = screen.getByRole("link", {
      name: "Foundation The first Foundation novel",
    });
    expect(link).toHaveAttribute("href", "/books/42");
    expect(link).toHaveClass("after:absolute", "after:inset-0");
    expect(link).not.toContainElement(screen.getByTestId("book-card-footer"));
    expect(link).toHaveAccessibleName("Foundation The first Foundation novel");
    expect(link).not.toHaveAccessibleName(/No cover/);
    expect(link).not.toHaveAccessibleName(/Digital/);

    expect(screen.getByTestId("book-card-surface")).toHaveClass(
      "flex",
      "h-full",
      "overflow-hidden",
    );
    expect(screen.getByTestId("book-card-cover")).toHaveClass("aspect-[2/3]");
    expect(screen.getByRole("heading", { level: 3 })).toHaveClass(
      "line-clamp-2",
      "min-h-[2.75rem]",
    );
    expect(screen.getByTestId("book-card-subtitle")).toHaveClass("min-h-5");
    expect(screen.getByTestId("book-card-footer")).toHaveClass("min-h-7");
    expect(screen.getByText("en")).toBeInTheDocument();
    expect(screen.getByText("Digital")).toBeInTheDocument();
  });

  it("preserves cover endpoint hardening inside the promoted primitive", async () => {
    const { container } = renderWithProviders(
      <BookCard
        book={makeBook({
          coverImagePath: "Author/Book/raw-cover.jpg",
        })}
      />,
    );

    // The cover is fetched with the bearer token and rendered as a blob, so
    // the hardened-endpoint contract is pinned on the request url.
    expect(await covers.nth(0)).toMatch(COVER_RE);
    const img = await screen.findByRole("img");
    expect(container.innerHTML).not.toContain("Author/Book/raw-cover.jpg");
    expect(img.getAttribute("src")).toMatch(/^blob:/);
    expect(img).toHaveAttribute("decoding", "async");
  });

  it("keeps text lanes stable when optional subtitle and footer content are absent", () => {
    renderWithProviders(<BookCard book={makeBook()} />);

    const subtitle = screen.getByTestId("book-card-subtitle");
    expect(subtitle).toHaveAttribute("aria-hidden", "true");
    expect(subtitle).toBeEmptyDOMElement();
    expect(screen.getByTestId("book-card-footer")).toHaveTextContent("Added");
  });

  it("allows callers to replace the footer lane", () => {
    renderWithProviders(
      <BookCard book={makeBook()} footer={<span>Available now</span>} />,
    );

    expect(screen.getByTestId("book-card-footer")).toHaveTextContent(
      "Available now",
    );
    expect(screen.queryByText(/Added/)).not.toBeInTheDocument();
  });

  it("rejects interactive footer content that would nest controls inside the card link", () => {
    expect(() =>
      renderWithProviders(
        <BookCard
          book={makeBook()}
          footer={<button type="button">Borrow</button>}
        />,
      ),
    ).toThrow(/footer must be non-interactive/);
    expect(() =>
      renderWithProviders(
        <BookCard book={makeBook()} footer={<Button>Borrow</Button>} />,
      ),
    ).toThrow(/footer must be non-interactive/);
    expect(() =>
      renderWithProviders(
        <BookCard
          book={makeBook()}
          footer={<Link to="/loans">Loan history</Link>}
        />,
      ),
    ).toThrow(/footer must be non-interactive/);
    expect(() =>
      renderWithProviders(
        <BookCard
          book={makeBook()}
          footer={createElement("span", { tabIndex: 0 }, "Focusable")}
        />,
      ),
    ).toThrow(/footer must be non-interactive/);
    expect(() =>
      renderWithProviders(
        <BookCard
          book={makeBook()}
          footer={createElement(
            "span",
            { role: "button presentation" },
            "Borrow",
          )}
        />,
      ),
    ).toThrow(/received role="button"/);
    expect(() =>
      renderWithProviders(
        <BookCard
          book={makeBook()}
          footer={createElement("span", { onClick: () => undefined }, "Click")}
        />,
      ),
    ).toThrow(/footer must be non-interactive/);
    expect(() =>
      renderWithProviders(
        <BookCard
          book={makeBook()}
          footer={createElement("audio", { controls: true })}
        />,
      ),
    ).toThrow(/footer must be non-interactive native markup/);
  });
});
