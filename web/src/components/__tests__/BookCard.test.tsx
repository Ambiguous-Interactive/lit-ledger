import { describe, it, expect, afterEach, beforeEach } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";

import { renderWithProviders } from "@/test/test-utils";
import BookCard from "@/components/BookCard";
import {
  captureCoverRequests,
  type CapturedCoverRequests,
} from "@/test/cover-requests";
import type { Book } from "@/lib/types";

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

let covers: CapturedCoverRequests;

beforeEach(() => {
  covers = captureCoverRequests();
});

afterEach(() => {
  cleanup();
});

// The cover URL carries a `?v=<bust>` cache-bust segment (Fix 2). The
// path before `?` is the SSRF-hardened endpoint we still want to pin;
// asserting on the full string with the bust would couple this test to
// the bust derivation, which has its own dedicated coverage in
// `BookCover.test.tsx`. A regex pins the contract here.
//
// The cover needs a bearer session, so the assertion is on the REQUEST url:
// the component fetches the bytes and renders a blob (an `<img src>` cannot
// carry Authorization).
const COVER_RE = /^\/api\/books\/42\/cover\?v=[^&]+$/;

describe("BookCard", () => {
  it("renders the /api/books/{id}/cover image when hasCover=true", async () => {
    renderWithProviders(<BookCard book={makeBook({ hasCover: true })} />);
    // Pin the request to the hardened backend endpoint, NOT whatever URL
    // the source handed us. This is the H4/H5 SSRF-hardening assertion.
    expect(await covers.nth(0)).toMatch(COVER_RE);
    const img = await screen.findByRole("img");
    expect(img.getAttribute("src")).toMatch(/^blob:/);
    expect(img).toHaveAttribute("decoding", "async");
  });

  it("loads a fully-qualified remote cover directly", async () => {
    // The API only 302s to this same host, and the authenticated fetch would
    // have to read the redirected cross-origin body (CORS that cover CDNs do
    // not send). The URL is validated to the server's own rule first.
    renderWithProviders(
      <BookCard
        book={makeBook({ coverImageUrl: "https://example.com/x.jpg" })}
      />,
    );
    const img = await screen.findByRole("img");
    expect(img.getAttribute("src")).toBe("https://example.com/x.jpg");
    expect(img).toHaveAttribute("referrerPolicy", "no-referrer");
    expect(covers.urls).toHaveLength(0);
  });

  it("refuses a non-absolute cover url and falls back to the endpoint", async () => {
    const { container } = renderWithProviders(
      <BookCard book={makeBook({ coverImageUrl: "//evil.example/x.jpg" })} />,
    );
    expect(await covers.nth(0)).toMatch(COVER_RE);
    await screen.findByRole("img");
    // Anything that is not an absolute http(s) URL must never reach the DOM.
    expect(container.innerHTML).not.toContain("evil.example");
  });

  it("renders /api/books/{id}/cover when only coverImagePath is set", async () => {
    renderWithProviders(
      <BookCard book={makeBook({ coverImagePath: "books/42/cover.jpg" })} />,
    );
    expect(await covers.nth(0)).toMatch(COVER_RE);
    await screen.findByRole("img");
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

  it("falls back to the placeholder when the cover image errors", async () => {
    const { container, getByTestId } = renderWithProviders(
      <BookCard book={makeBook({ hasCover: true })} />,
    );
    fireEvent.error(await screen.findByRole("img"));
    // After the error the <img> is gone and the placeholder shows.
    await waitFor(() => expect(container.querySelector("img")).toBeNull());
    expect(getByTestId("cover-placeholder")).not.toBeNull();
  });
});
