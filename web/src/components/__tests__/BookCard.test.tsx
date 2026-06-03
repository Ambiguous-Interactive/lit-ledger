import { describe, it, expect, afterEach } from "vitest";
import { cleanup, fireEvent } from "@testing-library/react";

import { renderWithProviders } from "@/test/test-utils";
import BookCard from "@/components/BookCard";
import type { Book } from "@/lib/types";
import { requireElement } from "@/test/dom-assertions";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 42,
    libraryId: 1,
    title: "Foundation",
    source: "calibre",
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
    ...overrides,
  };
}

afterEach(() => {
  cleanup();
});

// The cover URL carries a `?v=<bust>` cache-bust segment (Fix 2). The
// path before `?` is the SSRF-hardened endpoint we still want to pin;
// asserting on the full string with the bust would couple this test to
// the bust derivation, which has its own dedicated coverage in
// `BookCover.test.tsx`. A regex pins the contract here.
const COVER_RE = /^\/api\/books\/42\/cover\?v=[^&]+$/;

describe("BookCard", () => {
  it("renders the /api/books/{id}/cover image when hasCover=true", () => {
    const { container } = renderWithProviders(
      <BookCard book={makeBook({ hasCover: true })} />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "book card cover",
    );
    // Pin the src to the hardened backend endpoint, NOT whatever URL
    // the source handed us. This is the H4/H5 SSRF-hardening assertion.
    expect(img.getAttribute("src")).toMatch(COVER_RE);
    expect(img).toHaveAttribute("loading", "lazy");
    expect(img).toHaveAttribute("decoding", "async");
  });

  it("renders /api/books/{id}/cover (never coverImageUrl) when only coverImageUrl is set", () => {
    const { container } = renderWithProviders(
      <BookCard
        book={makeBook({ coverImageUrl: "https://example.com/x.jpg" })}
      />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "book card cover",
    );
    expect(img.getAttribute("src")).toMatch(COVER_RE);
    // The raw source URL must not leak into the DOM — the backend
    // endpoint is responsible for redirecting to it after validation.
    expect(img.getAttribute("src")).not.toContain("example.com");
  });

  it("renders /api/books/{id}/cover when only coverImagePath is set", () => {
    const { container } = renderWithProviders(
      <BookCard book={makeBook({ coverImagePath: "books/42/cover.jpg" })} />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "book card cover",
    );
    expect(img.getAttribute("src")).toMatch(COVER_RE);
  });

  it("renders the placeholder (with data-testid) when the book has no cover signals", () => {
    const { container, getByTestId } = renderWithProviders(
      <BookCard book={makeBook()} />,
    );
    expect(container.querySelector("img")).toBeNull();
    const placeholder = getByTestId("cover-placeholder");
    expect(placeholder).not.toBeNull();
    // Assistive tech must announce something; the BookOpen icon is
    // decorative so aria-label carries the meaning.
    expect(placeholder.getAttribute("role")).toBe("img");
    expect(placeholder.getAttribute("aria-label")).toBe(
      "No cover for Foundation",
    );
  });

  it("falls back to the placeholder when the cover image errors", () => {
    const { container, getByTestId } = renderWithProviders(
      <BookCard book={makeBook({ hasCover: true })} />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "book card cover before error",
    ) as HTMLImageElement;
    fireEvent.error(img);
    // After the error the <img> is gone and the placeholder shows.
    expect(container.querySelector("img")).toBeNull();
    expect(getByTestId("cover-placeholder")).not.toBeNull();
  });
});
