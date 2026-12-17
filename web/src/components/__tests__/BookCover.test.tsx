import { describe, it, expect, afterEach, beforeEach } from "vitest";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { http, HttpResponse } from "msw/http";

import BookCover from "@/components/BookCover";
import { coverBustValue, coverUrlFor } from "@/lib/cover-url";
import { setAuthToken } from "@/lib/auth-token";
import { server } from "@/test/msw-server";
import {
  captureCoverRequests,
  type CapturedCoverRequests,
} from "@/test/cover-requests";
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

// The cover endpoint requires a bearer session, so the bytes are fetched
// rather than handed to the browser as an `<img src>` (a browser-issued image
// request cannot carry the Authorization header — that is the whole reason
// covers 401'd). The component renders a blob URL, so the cache-bust contract
// now lives on the REQUEST url.
let covers: CapturedCoverRequests;

beforeEach(() => {
  covers = captureCoverRequests();
});

afterEach(() => {
  cleanup();
  setAuthToken(null);
});

async function findCoverImage(): Promise<HTMLImageElement> {
  return (await screen.findByRole("img")) as HTMLImageElement;
}

function nextCoverRequest(index: number): Promise<string> {
  return covers.nth(index);
}

// The cache-bust query value is allowed to be any non-empty token (an
// ISO timestamp, the book id when updatedAt is missing, etc.). The path
// segment is always `/api/books/{id}/cover` followed by `?v=<bust>` —
// asserting on the full string would couple the test to the bust scheme
// unnecessarily; a regex pins the contract instead.
function assertCoverRequest(url: string, bookID: number): string {
  const re = new RegExp(`^/api/books/${bookID}/cover\\?v=([^&]+)$`);
  const m = url.match(re);
  expect(m, `cover request ${url} does not match ${re}`).not.toBeNull();
  return decodeURIComponent(m![1]);
}

describe("BookCover", () => {
  it("requests /api/books/{id}/cover (with cache-bust) when hasCover=true (size=card)", async () => {
    render(<BookCover book={makeBook({ hasCover: true })} size="card" />);
    // Hardened endpoint — never the raw cover URL from the source.
    assertCoverRequest(await nextCoverRequest(0), 7);
    const img = await findCoverImage();
    expect(img.getAttribute("src")).toMatch(/^blob:/);
    expect(img).toHaveAttribute("decoding", "async");
  });

  it("sends the bearer token with the cover request", async () => {
    // The regression this component exists to prevent: an `<img src>` cannot
    // carry Authorization, so the cover endpoint answered 401 and every book
    // fell back to generated art.
    setAuthToken("cover-token");
    render(<BookCover book={makeBook({ hasCover: true })} />);
    await nextCoverRequest(0);
    expect(covers.authHeaders[0]).toBe("Bearer cover-token");
  });

  it("loads a fully-qualified remote cover directly, not through the API", async () => {
    // The API would only 302 to this same host, and the authenticated path
    // has to READ the redirected cross-origin body, which needs CORS headers
    // cover CDNs do not send. Loading it directly reaches the same host the
    // redirect would have.
    render(
      <BookCover
        book={makeBook({ coverImageUrl: "https://cdn.example/cover.jpg" })}
      />,
    );
    const img = await findCoverImage();
    expect(img.getAttribute("src")).toBe("https://cdn.example/cover.jpg");
    expect(img).toHaveAttribute("referrerPolicy", "no-referrer");
    expect(covers.urls).toHaveLength(0);
  });

  it.each([
    { name: "scheme-relative", url: "//evil.example/xss" },
    { name: "path-only", url: "/evil.example/xss" },
    { name: "javascript scheme", url: "javascript:alert(1)" },
    { name: "data scheme", url: "data:image/svg+xml,<svg/>" },
    { name: "not a url", url: "definitely not a url" },
  ])(
    "refuses a $name cover url and falls back to the API endpoint",
    async ({ url }) => {
      // Anything that is not an absolute http(s) URL must never reach the
      // DOM; the server applies the same rule and answers 404.
      const { container } = render(
        <BookCover book={makeBook({ coverImageUrl: url })} />,
      );
      assertCoverRequest(await nextCoverRequest(0), 7);
      await findCoverImage();
      expect(container.innerHTML).not.toContain("evil.example");
      expect(container.innerHTML).not.toContain("javascript:");
      expect(container.innerHTML).not.toContain("data:image");
    },
  );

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

  it("never requests the cover endpoint when the book has no cover signal", async () => {
    render(<BookCover book={makeBook()} />);
    // No cover signal means no bytes to fetch — a library grid of coverless
    // books must not issue one request per card.
    await waitFor(() => expect(screen.getByTestId("cover-placeholder")));
    expect(covers.urls).toHaveLength(0);
  });

  it("uses the supplied alt for both <img alt> and placeholder aria-label", async () => {
    const { rerender, getByTestId } = render(
      <BookCover
        book={makeBook({ hasCover: true })}
        alt="Frankenstein: The Modern Prometheus"
      />,
    );
    expect(
      await screen.findByAltText("Frankenstein: The Modern Prometheus"),
    ).toBeInTheDocument();
    rerender(
      <BookCover book={makeBook()} alt="Frankenstein: The Modern Prometheus" />,
    );
    expect(getByTestId("cover-placeholder").getAttribute("aria-label")).toBe(
      "No cover for Frankenstein: The Modern Prometheus",
    );
  });

  it("falls back to the placeholder when the cover request fails", async () => {
    // A 404 (no cover on disk) or a 401 must degrade to generated art rather
    // than a broken image.
    server.use(
      http.get("/api/books/:id/cover", () =>
        HttpResponse.json(
          { error: { code: 404, message: "no cover" } },
          { status: 404 },
        ),
      ),
    );
    render(<BookCover book={makeBook({ hasCover: true })} />);
    expect(await screen.findByTestId("cover-placeholder")).not.toBeNull();
  });

  it("stickily falls back to the placeholder on <img> error", async () => {
    const { container, getByTestId } = render(
      <BookCover book={makeBook({ hasCover: true })} />,
    );
    fireEvent.error(await findCoverImage());
    // Sticky: re-render within the same instance must keep the placeholder.
    await waitFor(() => expect(container.querySelector("img")).toBeNull());
    expect(getByTestId("cover-placeholder")).not.toBeNull();
  });

  it("retries the image after an error when the cache-busted cover URL changes", async () => {
    const updatedAt = "2024-06-01T12:34:56Z";
    const { container, rerender } = render(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt, coverGeneration: 1 })}
      />,
    );
    fireEvent.error(await findCoverImage());
    await waitFor(() => expect(container.querySelector("img")).toBeNull());

    rerender(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt, coverGeneration: 2 })}
      />,
    );

    expect(await nextCoverRequest(1)).toMatch(/\.2$/);
    expect(await findCoverImage()).not.toBeNull();
  });

  it("applies the detail size class (h-72) when size=detail", async () => {
    const { container } = render(
      <BookCover book={makeBook({ hasCover: true })} size="detail" />,
    );
    await findCoverImage();
    // The outer wrapper carries the h-72 size marker. Assert it so
    // layout regressions between card/detail sizing surface as a test
    // failure rather than a visual-only regression.
    const wrapper = container.firstChild as HTMLElement;
    expect(wrapper.className).toContain("h-72");
    expect(wrapper.className).toContain("rounded-lg");
  });
});

// Fix 2: cache-bust contract. The cover endpoint sends
// `Cache-Control: private, max-age=3600`, so the only way to force a
// re-fetch after a metadata apply changes the cover is to vary the URL. The
// query param `?v={updatedAt}.{gen}` is the agreed bust value; these cases
// lock in the bust derivation so a refactor (e.g. to a different timestamp
// source) is a deliberate decision visible in the diff to this file.
describe("BookCover cache-bust (Fix 2)", () => {
  it("appends ?v=<encoded updatedAt>.<gen> to the cover request", async () => {
    const updatedAt = "2024-06-01T12:34:56Z";
    render(<BookCover book={makeBook({ hasCover: true, updatedAt })} />);
    const bust = assertCoverRequest(await nextCoverRequest(0), 7);
    // Generation defaults to 0 when omitted; the bust value composes
    // both signals so a future no-op apply still varies the URL.
    expect(bust).toBe(`${updatedAt}.0`);
  });

  it("falls back to book.id when updatedAt is missing/empty and gen is 0", async () => {
    // Force updatedAt to "" to exercise the fallback. The book.id is
    // a stable bust value — it changes only when the row identity
    // changes, which is functionally equivalent to "no cache hit".
    // Using `id` (not a hardcoded "0" or empty string) means the URL
    // is still well-formed and can never produce a literal `?v=`
    // segment with no value (which a proxy might collapse to no
    // query param at all, defeating the bust).
    render(<BookCover book={makeBook({ hasCover: true, updatedAt: "" })} />);
    expect(assertCoverRequest(await nextCoverRequest(0), 7)).toBe("7");
  });

  it("changes the request url between two renders with different updatedAt values", async () => {
    // The whole point of the bust: when the book's updatedAt advances
    // (post-apply), the next render produces a NEW URL that misses the
    // 1-hour Cache-Control on the cover endpoint.
    const { rerender } = render(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt: "2024-01-01T00:00:00Z" })}
      />,
    );
    const before = await nextCoverRequest(0);
    rerender(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt: "2024-06-15T08:00:00Z" })}
      />,
    );
    const after = await nextCoverRequest(1);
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
    expect(url).toBe("/api/books/7/cover?v=2024-06-01T12%3A34%3A56%2B00%3A00.0");
  });

  // Migration 026 contract: the additive `coverGeneration` counter is
  // the no-op-apply cache-bust signal. Two renders with the SAME
  // updatedAt but different generations MUST produce different URLs.
  it("no-op apply still rotates the request url via coverGeneration bump", async () => {
    const updatedAt = "2024-06-01T12:34:56Z";
    const { rerender } = render(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt, coverGeneration: 1 })}
      />,
    );
    const before = await nextCoverRequest(0);
    rerender(
      <BookCover
        book={makeBook({ hasCover: true, updatedAt, coverGeneration: 2 })}
      />,
    );
    const after = await nextCoverRequest(1);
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
