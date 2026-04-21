import { describe, it, expect, afterEach } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/react";

import BookCover from "@/components/BookCover";
import type { Book } from "@/lib/types";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 7,
    title: "Frankenstein",
    source: "calibre",
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
    ...overrides,
  };
}

afterEach(() => {
  cleanup();
});

describe("BookCover", () => {
  it("requests /api/books/{id}/cover when hasCover=true (size=card)", () => {
    const { container } = render(
      <BookCover book={makeBook({ hasCover: true })} size="card" />,
    );
    const img = container.querySelector("img");
    expect(img).not.toBeNull();
    // Hardened endpoint — never the raw cover URL from the source.
    expect(img?.getAttribute("src")).toBe("/api/books/7/cover");
    expect(img?.getAttribute("loading")).toBe("lazy");
    expect(img?.getAttribute("decoding")).toBe("async");
  });

  it("requests /api/books/{id}/cover even when only coverImageUrl is set", () => {
    const { container } = render(
      <BookCover
        book={makeBook({ coverImageUrl: "https://evil.example/xss" })}
      />,
    );
    const img = container.querySelector("img");
    expect(img?.getAttribute("src")).toBe("/api/books/7/cover");
    // Critical: the raw URL must not reach the DOM.
    expect(img?.getAttribute("src")).not.toContain("evil.example");
  });

  it("renders the placeholder with role=img and aria-label when no cover signal", () => {
    const { container, getByTestId } = render(
      <BookCover book={makeBook()} />,
    );
    expect(container.querySelector("img")).toBeNull();
    const ph = getByTestId("cover-placeholder");
    expect(ph.getAttribute("role")).toBe("img");
    expect(ph.getAttribute("aria-label")).toBe("No cover for Frankenstein");
  });

  it("uses the supplied alt for both <img alt> and placeholder aria-label", () => {
    const { rerender, getByAltText, getByTestId } = render(
      <BookCover
        book={makeBook({ hasCover: true })}
        alt="Frankenstein: The Modern Prometheus"
      />,
    );
    expect(
      getByAltText("Frankenstein: The Modern Prometheus"),
    ).toBeInTheDocument();
    rerender(
      <BookCover
        book={makeBook()}
        alt="Frankenstein: The Modern Prometheus"
      />,
    );
    expect(getByTestId("cover-placeholder").getAttribute("aria-label")).toBe(
      "No cover for Frankenstein: The Modern Prometheus",
    );
  });

  it("stickily falls back to the placeholder on <img> error", () => {
    const { container, getByTestId } = render(
      <BookCover book={makeBook({ hasCover: true })} />,
    );
    const img = container.querySelector("img") as HTMLImageElement;
    expect(img).not.toBeNull();
    fireEvent.error(img);
    // Sticky: re-render within the same instance must keep the placeholder.
    expect(container.querySelector("img")).toBeNull();
    expect(getByTestId("cover-placeholder")).not.toBeNull();
  });

  it("applies the detail size class (h-72) when size=detail", () => {
    const { container } = render(
      <BookCover book={makeBook({ hasCover: true })} size="detail" />,
    );
    // The outer wrapper carries the h-72 size marker. Assert it so
    // layout regressions between card/detail sizing surface as a test
    // failure rather than a visual-only regression.
    const wrapper = container.firstChild as HTMLElement;
    expect(wrapper.className).toContain("h-72");
    expect(wrapper.className).toContain("rounded-lg");
  });
});
