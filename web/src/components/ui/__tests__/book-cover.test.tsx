import { describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import { BookCover } from "@/components/ui/book-cover";
import type { Book } from "@/lib/types";
import { requireElement } from "@/test/dom-assertions";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 7,
    libraryId: 1,
    title: "Frankenstein",
    source: "calibre",
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
    ...overrides,
  };
}

function assertCoverSrc(src: string | null, bookID: number): void {
  expect(src).toMatch(new RegExp(`^/api/books/${bookID}/cover\\?v=[^&]+$`));
}

describe("ui BookCover", () => {
  it("routes real covers through the hardened backend endpoint", () => {
    const { container } = render(
      <BookCover
        book={makeBook({
          coverImageUrl: "https://example.com/raw-cover.jpg",
        })}
        coverStyle="starfield"
      />,
    );

    const img = requireElement(container.querySelector("img"), "cover image");
    assertCoverSrc(img.getAttribute("src"), 7);
    expect(img.getAttribute("src")).not.toContain("example.com");
    expect(img).toHaveAttribute("loading", "lazy");
    expect(img).toHaveAttribute("decoding", "async");
    expect(screen.queryByTestId("cover-generated-art")).toBeNull();
  });

  it("renders generated fallback art with selectable styles when no cover exists", () => {
    render(
      <BookCover
        book={makeBook({ subtitle: "The Modern Prometheus" })}
        alt="Frankenstein cover"
        coverStyle="starfield"
      />,
    );

    const placeholder = screen.getByTestId("cover-placeholder");
    expect(placeholder).toHaveAttribute("role", "img");
    expect(placeholder).toHaveAttribute(
      "aria-label",
      "No cover for Frankenstein cover",
    );
    expect(placeholder).toHaveAttribute("data-cover-style", "starfield");
    expect(screen.getByTestId("cover-generated-art")).toHaveAttribute(
      "data-cover-style",
      "starfield",
    );
    expect(screen.getByText("Frankenstein")).toBeInTheDocument();
    expect(screen.getByText("The Modern Prometheus")).toBeInTheDocument();
    expect(screen.getAllByTestId("cover-star")).toHaveLength(28);
  });

  it("supports alternate generated fallback styles without changing semantics", () => {
    render(<BookCover book={makeBook()} coverStyle="classic-tech" />);

    const placeholder = screen.getByTestId("cover-placeholder");
    expect(placeholder).toHaveAttribute("data-cover-style", "classic-tech");
    expect(screen.getByTestId("cover-style-band")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "No cover for Frankenstein" })).toBe(
      placeholder,
    );
  });

  it("falls back from an errored image to generated art using the requested style", () => {
    const { container } = render(
      <BookCover book={makeBook({ hasCover: true })} coverStyle="watercolor" />,
    );

    const img = requireElement(container.querySelector("img"), "cover image");
    fireEvent.error(img);

    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByTestId("cover-placeholder")).toHaveAttribute(
      "data-cover-style",
      "watercolor",
    );
    expect(screen.getByTestId("cover-generated-art")).toHaveAttribute(
      "data-cover-style",
      "watercolor",
    );
  });
});
