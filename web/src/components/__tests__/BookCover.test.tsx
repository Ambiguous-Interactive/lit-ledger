import { describe, it, expect, afterEach } from "vitest";
import { cleanup, fireEvent, render } from "@testing-library/react";

import BookCover from "@/components/BookCover";
import { coverBustValue, coverUrlFor } from "@/lib/cover-url";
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

afterEach(() => {
  cleanup();
});

// The cache-bust query value is allowed to be any non-empty token (an
// ISO timestamp, the book id when updatedAt is missing, etc.). The path
// segment is always `/api/books/{id}/cover` followed by `?v=<bust>` —
// asserting on the full string would couple the test to the bust scheme
// unnecessarily; a regex pins the contract instead.
function assertCoverSrc(src: string | null, bookID: number): string {
  expect(src).not.toBeNull();
  const re = new RegExp(`^/api/books/${bookID}/cover\\?v=([^&]+)$`);
  const m = src!.match(re);
  expect(m, `cover src ${src} does not match ${re}`).not.toBeNull();
  return decodeURIComponent(m![1]);
}

describe("BookCover", () => {
  it("requests /api/books/{id}/cover (with cache-bust) when hasCover=true (size=card)", () => {
    const { container } = render(
      <BookCover book={makeBook({ hasCover: true })} size="card" />,
    );
    const img = requireElement(container.querySelector("img"), "cover image");
    // Hardened endpoint — never the raw cover URL from the source.
    assertCoverSrc(img.getAttribute("src"), 7);
    expect(img).toHaveAttribute("loading", "lazy");
    expect(img).toHaveAttribute("decoding", "async");
  });

  it("requests /api/books/{id}/cover even when only coverImageUrl is set", () => {
    const { container } = render(
      <BookCover
        book={makeBook({ coverImageUrl: "https://evil.example/xss" })}
      />,
    );
    const img = requireElement(container.querySelector("img"), "cover image");
    assertCoverSrc(img.getAttribute("src"), 7);
    // Critical: the raw URL must not reach the DOM.
    expect(img.getAttribute("src")).not.toContain("evil.example");
  });

  it("renders the placeholder with role=img and aria-label when no cover signal", () => {
    const { container, getByTestId } = render(<BookCover book={makeBook()} />);
    expect(container.querySelector("img")).toBeNull();
    const ph = getByTestId("cover-placeholder");
    expect(ph.getAttribute("role")).toBe("img");
    expect(ph.getAttribute("aria-label")).toBe("No cover for Frankenstein");
    const icon = requireElement(
      container.querySelector("svg"),
      "placeholder icon",
    );
    expect(icon.className.baseVal).toContain("text-current");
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
      <BookCover book={makeBook()} alt="Frankenstein: The Modern Prometheus" />,
    );
    expect(getByTestId("cover-placeholder").getAttribute("aria-label")).toBe(
      "No cover for Frankenstein: The Modern Prometheus",
    );
  });

  it("stickily falls back to the placeholder on <img> error", () => {
    const { container, getByTestId } = render(
      <BookCover book={makeBook({ hasCover: true })} />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "cover image before error",
    ) as HTMLImageElement;
    fireEvent.error(img);
    // Sticky: re-render within the same instance must keep the placeholder.
    expect(container.querySelector("img")).toBeNull();
    expect(getByTestId("cover-placeholder")).not.toBeNull();
  });

  it("retries the image after an error when the cache-busted cover URL changes", () => {
    const updatedAt = "2024-06-01T12:34:56Z";
    const { container, rerender } = render(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt, coverGeneration: 1 })}
      />,
    );
    const before = requireElement(
      container.querySelector("img"),
      "cover image before error",
    ) as HTMLImageElement;
    fireEvent.error(before);
    expect(container.querySelector("img")).toBeNull();

    rerender(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt, coverGeneration: 2 })}
      />,
    );

    const after = requireElement(
      container.querySelector("img"),
      "cover image after generation bump",
    );
    assertCoverSrc(after.getAttribute("src"), 7);
    expect(after.getAttribute("src")).toMatch(/\.2$/);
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

// Fix 2: cache-bust contract. The cover endpoint sends
// `Cache-Control: private, max-age=3600`, so the only way to force the
// browser to re-fetch after a metadata apply changes the cover is to
// vary the URL. The query param `?v={updatedAt}` is the agreed bust
// value; these cases lock in the bust derivation so a refactor (e.g. to
// a different timestamp source) is a deliberate decision visible in the
// diff to this file.
describe("BookCover cache-bust (Fix 2)", () => {
  it("appends ?v=<encoded updatedAt>.<gen> to the cover src", () => {
    const updatedAt = "2024-06-01T12:34:56Z";
    const { container } = render(
      <BookCover book={makeBook({ hasCover: true, updatedAt })} />,
    );
    const img = requireElement(container.querySelector("img"), "cover image");
    const bust = assertCoverSrc(img.getAttribute("src"), 7);
    // Generation defaults to 0 when omitted; the bust value composes
    // both signals so a future no-op apply still varies the URL.
    expect(bust).toBe(`${updatedAt}.0`);
  });

  it("falls back to book.id when updatedAt is missing/empty and gen is 0", () => {
    // Force updatedAt to "" to exercise the fallback. The book.id is
    // a stable bust value — it changes only when the row identity
    // changes, which is functionally equivalent to "no cache hit".
    // Using `id` (not a hardcoded "0" or empty string) means the URL
    // is still well-formed and can never produce a literal `?v=`
    // segment with no value (which a proxy might collapse to no
    // query param at all, defeating the bust).
    const { container } = render(
      <BookCover book={makeBook({ hasCover: true, updatedAt: "" })} />,
    );
    const img = requireElement(container.querySelector("img"), "cover image");
    const bust = assertCoverSrc(img.getAttribute("src"), 7);
    expect(bust).toBe("7");
  });

  it("changes the src between two renders with different updatedAt values", () => {
    // The whole point of the bust: when the book's updatedAt advances
    // (post-apply), the next render produces a NEW URL the browser
    // treats as a fresh resource — sidestepping the 1-hour
    // Cache-Control on the cover endpoint.
    const { container, rerender } = render(
      <BookCover
        book={makeBook({
          hasCover: true,
          updatedAt: "2024-01-01T00:00:00Z",
        })}
      />,
    );
    const before = requireElement(
      container.querySelector("img"),
      "cover image before rerender",
    ).getAttribute("src");
    rerender(
      <BookCover
        book={makeBook({
          hasCover: true,
          updatedAt: "2024-06-15T08:00:00Z",
        })}
      />,
    );
    const after = requireElement(
      container.querySelector("img"),
      "cover image after rerender",
    ).getAttribute("src");
    expect(after).not.toBe(before);
    // Both still point at the same hardened endpoint — the change is
    // strictly in the bust query param.
    expect(before).toMatch(/^\/api\/books\/7\/cover\?v=/);
    expect(after).toMatch(/^\/api\/books\/7\/cover\?v=/);
  });

  it("URL-encodes ISO timestamps so `:` and `+` are safe in proxies", () => {
    // ISO 8601 includes `:` (e.g. `12:34:56`) and may include `+` in
    // timezone offsets — both are reserved sub-delim characters in
    // RFC 3986 query strings. encodeURIComponent transforms them so
    // a downstream proxy can't misparse the URL. The generation
    // suffix `.0` rides along inside the encoded value.
    const updatedAt = "2024-06-01T12:34:56+00:00";
    expect(coverBustValue(makeBook({ updatedAt }))).toBe(
      "2024-06-01T12%3A34%3A56%2B00%3A00.0",
    );
    const url = coverUrlFor(makeBook({ updatedAt, hasCover: true }));
    expect(url).toBe(
      "/api/books/7/cover?v=2024-06-01T12%3A34%3A56%2B00%3A00.0",
    );
  });

  // Migration 026 contract: the additive `coverGeneration` counter is
  // the no-op-apply cache-bust signal. Two renders with the SAME
  // updatedAt but different generations MUST produce different URLs.
  it("no-op apply still rotates URL via coverGeneration bump", () => {
    const updatedAt = "2024-06-01T12:34:56Z";
    const { container, rerender } = render(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt, coverGeneration: 1 })}
      />,
    );
    const before = requireElement(
      container.querySelector("img"),
      "cover image before generation bump",
    ).getAttribute("src");
    rerender(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt, coverGeneration: 2 })}
      />,
    );
    const after = requireElement(
      container.querySelector("img"),
      "cover image after generation bump",
    ).getAttribute("src");
    expect(after).not.toBe(before);
    // Same id, same updatedAt — only the bust suffix moved.
    expect(before).toMatch(/\.1$/);
    expect(after).toMatch(/\.2$/);
  });

  // Backward-compat with pre-migration-026 wire responses: when the
  // server omits coverGeneration, the helper MUST fall back to `.0`.
  it("missing coverGeneration falls back to .0 in the bust value", () => {
    const updatedAt = "2024-06-01T12:34:56Z";
    const bust = coverBustValue(
      makeBook({ updatedAt, coverGeneration: undefined }),
    );
    // The encoded form ends with `.0` (the literal dot is unreserved
    // and survives encodeURIComponent without transformation).
    expect(bust.endsWith(".0")).toBe(true);
  });
});
