import { describe, it, expect } from "vitest";
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, resolve } from "node:path";

// -----------------------------------------------------------------------------
// Cover-image cache-bust contract.
//
// Every reference to `/api/books/<id>/cover` in component source MUST
// carry a `?v=` segment so that a successful metadata-apply (which
// advances `book.updatedAt`) produces a new URL the browser treats as a
// distinct resource. Without the bust, the cover endpoint's
// `Cache-Control: private, max-age=3600` would let the browser serve
// the stale image for up to an hour after the user picks a new cover —
// the user-visible "I picked a new cover and nothing happened" bug.
//
// The canonical helper lives in `web/src/lib/cover-url.ts`
// (`coverUrlFor`). This contract test scans every TSX / JSX / TS / JS
// file under `web/src` for hand-rolled `/api/books/<id>/cover` URLs and
// fails CI if any new occurrence appears WITHOUT a `?v=` segment in the
// same expression. The test is intentionally heuristic — it greps for
// the URL substring and the surrounding token window — because a
// purely-AST contract would have to track template-string concatenation
// across helper functions, which is heavier than the bug warrants.
//
// Allowlist:
//   - The `coverUrlFor` helper itself defines the URL. It is the
//     producer of the safe shape; the test recognises it via the
//     filename match, not the contents (so the helper can keep its
//     literal URL without tripping the scan).
//   - Test files (`*.test.tsx`, `*.test.ts`) are exempt — they may
//     match URLs against the path *without* the bust to assert the
//     hardened endpoint shape (the bust is asserted separately in
//     `BookCover.test.tsx`).
//   - Doc / comment references are exempt — the regex below skips any
//     match that lives entirely inside a JSDoc block (`/** ... */`)
//     or a `//`-prefixed line.
// -----------------------------------------------------------------------------

const SRC_ROOT = resolve(process.cwd(), "src");

// File patterns to scan. Anything that ends in these is potentially
// component source.
const SCAN_EXTENSIONS = new Set([".tsx", ".ts", ".jsx", ".js"]);

// Filename allowlist — the producer of the URL contract. `cover-url.ts`
// owns the canonical builder; everything else routes through it.
const PRODUCER_FILENAMES = new Set(["cover-url.ts"]);

// Paths whose ENTIRE subtree is exempt. Tests (under `__tests__`) may
// reference the bare URL when asserting the hardened-endpoint shape.
// The `test/` helpers under `web/src/test/` similarly may stub the
// endpoint with bare-URL handlers.
const PATH_PREFIX_ALLOWLIST: ReadonlyArray<string> = [
  join(SRC_ROOT, "__tests__"),
  join(SRC_ROOT, "test"),
];

function isExemptPath(absPath: string): boolean {
  for (const prefix of PATH_PREFIX_ALLOWLIST) {
    if (absPath.startsWith(prefix + "/") || absPath === prefix) {
      return true;
    }
  }
  // Exempt nested `__tests__` directories anywhere under `src/`.
  if (absPath.includes("/__tests__/")) {
    return true;
  }
  // Exempt the producer file itself.
  const segments = absPath.split("/");
  const filename = segments[segments.length - 1];
  if (PRODUCER_FILENAMES.has(filename)) {
    return true;
  }
  // Skip test files explicitly (covers any future top-level `*.test.*`).
  if (filename.endsWith(".test.tsx") || filename.endsWith(".test.ts")) {
    return true;
  }
  return false;
}

function walkDir(dir: string): string[] {
  const out: string[] = [];
  const entries = readdirSync(dir);
  for (const name of entries) {
    if (name === "node_modules" || name === ".vite" || name === "dist")
      continue;
    const full = join(dir, name);
    const st = statSync(full);
    if (st.isDirectory()) {
      out.push(...walkDir(full));
      continue;
    }
    const idx = name.lastIndexOf(".");
    if (idx < 0) continue;
    const ext = name.slice(idx);
    if (!SCAN_EXTENSIONS.has(ext)) continue;
    out.push(full);
  }
  return out;
}

// Match any reference to `/api/books/{id}/cover` where {id} is a
// template-string interpolation OR a literal number. The regex is
// intentionally line-anchored so we can cheaply tell line-comment lines
// apart; multi-line JSDoc blocks are stripped before scanning.
//
// The `(?=[?"'`)\s}]|$)` boundary lookahead ensures we only match the
// exact `/cover` endpoint and not a `/cover-large`, `/coverart`, or
// `/cover-thumbnail` sibling — without it, the trailing capture would
// greedily eat `-large`/`art`/`-thumbnail` and falsely flag those URLs
// as missing the `?v=` cache-bust segment.
const COVER_URL_RE =
  /\/api\/books\/(?:\$\{[^}]+\}|\d+)\/cover(?=[?"'`)\s}]|$)([^"'`)\s]*)/g;

// JSDoc/block-comment stripper. Naive but sufficient: matches `/* ... */`
// lazily and replaces with whitespace so line numbers stay stable. Does
// NOT handle comments inside string literals; the cost of a false
// positive there is zero (we'd flag a string that mentions the URL,
// which is itself a potential bug worth surfacing).
function stripBlockComments(src: string): string {
  return src.replace(/\/\*[\s\S]*?\*\//g, (m) => m.replace(/[^\n]/g, " "));
}

interface Violation {
  file: string;
  line: number;
  match: string;
}

function findViolations(file: string): Violation[] {
  const raw = readFileSync(file, "utf8");
  const stripped = stripBlockComments(raw);
  const lines = stripped.split("\n");
  const violations: Violation[] = [];
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    // Skip whole-line `//` comments outright.
    if (line.trimStart().startsWith("//")) continue;
    let m: RegExpExecArray | null;
    COVER_URL_RE.lastIndex = 0;
    while ((m = COVER_URL_RE.exec(line)) !== null) {
      const trailing = m[1] ?? "";
      // The bust contract: a `?v=` segment must appear after `/cover`
      // before any closing string delimiter / whitespace. The regex
      // captures everything up to the first `"`/`'`/backtick/`)`/space;
      // a compliant URL has `?v=...` somewhere in that capture.
      if (!trailing.includes("?v=")) {
        violations.push({
          file,
          line: i + 1,
          match: m[0],
        });
      }
    }
  }
  return violations;
}

describe("cover-cache-bust contract (Fix 2)", () => {
  it("every cover URL in component source carries a ?v= cache-bust segment", () => {
    const files = walkDir(SRC_ROOT).filter((f) => !isExemptPath(f));
    const allViolations: Violation[] = [];
    for (const f of files) {
      allViolations.push(...findViolations(f));
    }
    const message =
      allViolations.length === 0
        ? ""
        : "Hand-rolled cover URL without ?v= cache-bust found. " +
          "Use coverUrlFor() from @/lib/cover-url instead. Offenders:\n" +
          allViolations
            .map((v) => `  ${v.file}:${v.line}: ${v.match}`)
            .join("\n");
    expect(allViolations, message).toEqual([]);
  });

  it("self-test: a synthetic offending sample is detected", () => {
    // Lock in the regex against future refactors. If this drift-detect
    // test stops firing on the synthetic sample, the regex above is no
    // longer catching the class of offender it was written for.
    const sample = `const url = "/api/books/42/cover";`;
    const detected = sample.match(
      /\/api\/books\/(?:\$\{[^}]+\}|\d+)\/cover(?=[?"'`)\s}]|$)([^"'`)\s]*)/,
    );
    expect(detected).not.toBeNull();
    const trailing = detected![1] ?? "";
    expect(trailing.includes("?v=")).toBe(false);
  });

  it("self-test: a compliant URL passes the regex", () => {
    const sample = `const url = "/api/books/42/cover?v=abc";`;
    const detected = sample.match(
      /\/api\/books\/(?:\$\{[^}]+\}|\d+)\/cover(?=[?"'`)\s}]|$)([^"'`)\s]*)/,
    );
    expect(detected).not.toBeNull();
    const trailing = detected![1] ?? "";
    expect(trailing.includes("?v=")).toBe(true);
  });

  it("self-test: a sibling /cover-thumbnail endpoint is NOT flagged", () => {
    // Boundary check — the regex must not over-match `/cover-*` paths.
    // Before the lookahead tightening, the trailing capture greedily
    // ate `-thumbnail`, the capture lacked `?v=`, and the test
    // false-positive flagged a perfectly valid sibling endpoint.
    const sample = "const url = `/api/books/${id}/cover-thumbnail`;";
    const detected = sample.match(
      /\/api\/books\/(?:\$\{[^}]+\}|\d+)\/cover(?=[?"'`)\s}]|$)([^"'`)\s]*)/,
    );
    expect(detected).toBeNull();
  });

  it("self-test: a bare /cover (no ?v=) on a template id is still flagged", () => {
    // Regression check on the lookahead — the boundary must allow
    // backtick (template-literal end) so a hand-rolled
    // `/api/books/${id}/cover` without a bust still trips the contract.
    const sample = "const url = `/api/books/${id}/cover`;";
    const detected = sample.match(
      /\/api\/books\/(?:\$\{[^}]+\}|\d+)\/cover(?=[?"'`)\s}]|$)([^"'`)\s]*)/,
    );
    expect(detected).not.toBeNull();
    const trailing = detected![1] ?? "";
    expect(trailing.includes("?v=")).toBe(false);
  });
});
