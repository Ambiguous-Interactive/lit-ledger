import { describe, it, expect } from "vitest";

import { routeCoverValue } from "@/lib/cover-routing";
import { externalCoverUrlFor } from "@/lib/cover-url";

/**
 * Cover-routing contract: URL-shaped strings land on `coverImageUrl`,
 * everything else on `coverImagePath`. Empty / null / undefined / whitespace
 * values explicitly clear BOTH columns (null, not undefined, so the backend
 * interprets the PUT as "drop this value" rather than "leave alone").
 *
 * The validity criteria mirror the Cover handler's URL gate in
 * `internal/api/books.go` exactly: parse via URL, scheme is `http` or
 * `https`, host non-empty. Anything else (relative paths, opaque,
 * scheme-relative, malformed) falls through to `coverImagePath` so the
 * Calibre resolver gets a fair shot at it.
 */
describe("routeCoverValue", () => {
  describe("URL-shaped values land on coverImageUrl", () => {
    const urls = [
      "https://covers.openlibrary.org/b/isbn/9780140328721-M.jpg",
      "http://example.com/cover.png",
      "https://books.google.com/books/content?id=abc&img=1",
      "https://cdn.example.com:8443/covers/x.webp",
    ];
    for (const u of urls) {
      it(`routes ${u}`, () => {
        const result = routeCoverValue(u);
        expect(result.coverImageUrl).toBe(u);
        expect(result.coverImagePath).toBeNull();
      });
    }
  });

  describe("path-shaped values land on coverImagePath", () => {
    const paths = [
      "Smith/Book/cover.jpg",
      "Author Name/Book Title (1)/cover.png",
      "single.jpg",
      "deep/nested/path/cover.webp",
    ];
    for (const p of paths) {
      it(`routes ${p}`, () => {
        const result = routeCoverValue(p);
        expect(result.coverImagePath).toBe(p);
        expect(result.coverImageUrl).toBeNull();
      });
    }
  });

  describe("empty / null / undefined / whitespace clears both", () => {
    const cases: Array<string | null | undefined> = [
      "",
      "   ",
      "\t\n",
      null,
      undefined,
    ];
    for (const v of cases) {
      it(`clears for ${JSON.stringify(v)}`, () => {
        const result = routeCoverValue(v);
        expect(result.coverImagePath).toBeNull();
        expect(result.coverImageUrl).toBeNull();
      });
    }
  });

  describe("malformed / non-URL values fall through to path", () => {
    // Each one of these must NOT land on coverImageUrl. The reason
    // for the fall-through is the same as the cover handler's URL
    // validity gate: if the value would not pass the cover endpoint's
    // redirect criteria, it is not a URL for our purposes.
    const cases: Array<{ name: string; value: string }> = [
      // `https://` alone is malformed (URL throws or parses with no host).
      { name: "https-only", value: "https://" },
      // Scheme-relative: even if the URL constructor were lenient this
      // is not a usable absolute redirect target.
      { name: "scheme-relative", value: "//evil.example.com/x.jpg" },
      // Opaque URL has no host even though it parses.
      { name: "https-opaque", value: "https:opaque" },
      // file:// is technically a URL but the cover handler rejects
      // anything other than http/https.
      { name: "file-scheme", value: "file:///etc/passwd" },
      // ftp:// same — not http/https.
      { name: "ftp-scheme", value: "ftp://example.com/x.jpg" },
      // path-with-colon that almost looks like a scheme.
      { name: "no-scheme-prefix", value: "data:image/png;base64,abcd" },
    ];
    for (const tc of cases) {
      it(`falls through for ${tc.name}`, () => {
        const result = routeCoverValue(tc.value);
        // Either way, the URL field MUST be null (we never accept any of
        // these as a redirect target).
        expect(result.coverImageUrl).toBeNull();
        // The path field gets the raw input as-is so the backend resolver
        // (or its later validation) can have its say.
        expect(result.coverImagePath).toBe(tc.value);
      });
    }
  });

  it("preserves the trimmed URL value (does not lowercase / strip query)", () => {
    const url = "https://Example.COM/Path?query=Value&other=1";
    const result = routeCoverValue("  " + url + "  ");
    expect(result.coverImageUrl).toBe(url);
  });

  it("strips leading/trailing whitespace from path-routed values too", () => {
    // Symmetry with the URL branch: a copy/paste with stray whitespace
    // around a Calibre-style path must NOT round-trip the spaces into
    // the database — the cover handler would resolve `" Smith/...jpg"`
    // against the library root and 404. Both branches return `trimmed`,
    // and the backend `routeCoverFieldsForUpdate` mirrors this trim for
    // defense-in-depth on non-frontend callers.
    const result = routeCoverValue("  Smith/Book/cover.jpg  ");
    expect(result.coverImagePath).toBe("Smith/Book/cover.jpg");
    expect(result.coverImageUrl).toBeNull();
  });

  it("routes mixed-case scheme to coverImageUrl", () => {
    // The URL constructor lower-cases the scheme on parse and our
    // `://` check normalises before comparing, so an unusually cased
    // input like "HTTPS://x.jpg" must still route to the URL column.
    // Locking this in prevents a future "case-sensitive prefix
    // check" refactor from quietly dropping these into the path branch.
    const result = routeCoverValue("HTTPS://x.example/c.jpg");
    expect(result.coverImageUrl).toBe("HTTPS://x.example/c.jpg");
    expect(result.coverImagePath).toBeNull();
  });

  it.each([
    "https://user:password@example.com/cover.jpg",
    "https://user@example.com/cover.jpg",
  ])("rejects embedded credentials in %s", (url) => {
    const routed = routeCoverValue(url);
    expect(routed.coverImageUrl).toBeNull();
    expect(routed.coverImagePath).toBeNull();
    expect(
      externalCoverUrlFor({
        id: 1,
        libraryId: 1,
        title: "Credentials",
        source: "manual",
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
        coverImageUrl: url,
      }),
    ).toBeNull();
  });

  it("returns plain object with both keys present (so payload spread sets both columns)", () => {
    const result = routeCoverValue("https://x.example/c.jpg");
    expect(Object.keys(result).sort()).toEqual(
      ["coverImagePath", "coverImageUrl"].sort(),
    );
  });
});
