import { describe, it, expect } from "vitest";
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";

// -----------------------------------------------------------------------------
// Browser-initiated authenticated-request contract.
//
// Every `/api/**` route except the small public auth set requires an
// `Authorization: Bearer <token>` header. Requests the BROWSER issues on our
// behalf — `<img src>`, `<a href>` navigations, `window.open`,
// `location.assign` — cannot carry that header, so pointing any of them at an
// authenticated route produces a 401 instead of the asset.
//
// That is not a hypothetical: it is how book covers silently fell back to
// generated art and how every "Download" link in the app 401'd
// (Ambiguous-Interactive/lit-ledger#74). The fix is to fetch the bytes through
// the authenticated path and hand the browser a `blob:` URL — see
// `src/lib/authed-media.ts`.
//
// This test fails the build when a new call site reintroduces the shape.
//
// Known limitation (documented rather than papered over): the scan is
// textual, so it catches a `/api/` literal inside the attribute and a call to
// a `*Url(...)` builder, but NOT an API path that arrives through a variable
// assigned elsewhere. The URL builders themselves (`coverUrlFor`,
// `downloadBackupUrl`, `exportJsonUrl`, `exportCsvUrl`) are pinned by their
// own call-site tests.
// -----------------------------------------------------------------------------

const SRC_ROOT = resolve(process.cwd(), "src");
const SCAN_EXTENSIONS = new Set([".tsx", ".ts", ".jsx", ".js"]);

// `src/lib/authed-media.ts` is the sanctioned consumer: it takes the `/api/`
// path and fetches it. `src/test/` holds fixtures that name bare endpoints.
const PATH_ALLOWLIST: ReadonlyArray<string> = [
  join(SRC_ROOT, "lib", "authed-media.ts"),
  join(SRC_ROOT, "test"),
];

function isExempt(absPath: string): boolean {
  if (absPath.includes("__tests__")) return true;
  if (/\.test\.(tsx?|jsx?)$/.test(absPath)) return true;
  return PATH_ALLOWLIST.some(
    (prefix) => absPath === prefix || absPath.startsWith(prefix + "/"),
  );
}

function collectSourceFiles(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir)) {
    const abs = join(dir, entry);
    if (statSync(abs).isDirectory()) {
      if (entry === "node_modules") continue;
      collectSourceFiles(abs, out);
      continue;
    }
    const dot = entry.lastIndexOf(".");
    if (dot < 0) continue;
    if (!SCAN_EXTENSIONS.has(entry.slice(dot))) continue;
    if (isExempt(abs)) continue;
    out.push(abs);
  }
  return out;
}

/** Strips `//` line comments and block comments so doc references don't trip. */
function stripComments(source: string): string {
  return source
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/^[ \t]*\/\/.*$/gm, "");
}

interface Offense {
  file: string;
  line: number;
  snippet: string;
  rule: string;
}

// `src=` / `href=` whose attribute value carries an `/api/` literal or calls a
// URL builder. The value is bounded to one line: multi-line attribute
// expressions that build API URLs are not idiomatic here, and a greedy
// multi-line match produces noise.
// The lookbehind keeps `location.href = ...` out of the attribute rule so a
// programmatic navigation is reported once, by its own rule.
const ATTRIBUTE_RE =
  /(?<![.\w])(?:src|href)\s*=\s*(\{[^}\n]*\}|"[^"\n]*"|'[^'\n]*')/g;
const API_LITERAL_RE = /["'`]\/api\//;
const URL_BUILDER_RE = /\b\w*Url(?:For)?\s*\(/;

// Programmatic navigations to an API path.
const NAVIGATION_RE =
  /(?:window\.open|location\.assign|location\.replace|location\.href\s*=)\s*\(?\s*[`"']\/api\//g;

function findOffenses(file: string, source: string): Offense[] {
  const cleaned = stripComments(source);
  const lines = cleaned.split("\n");
  const offenses: Offense[] = [];

  lines.forEach((line, index) => {
    for (const match of line.matchAll(ATTRIBUTE_RE)) {
      const value = match[1];
      if (API_LITERAL_RE.test(value)) {
        offenses.push({
          file,
          line: index + 1,
          snippet: match[0].trim(),
          rule: "api-path-in-src-or-href",
        });
      } else if (URL_BUILDER_RE.test(value)) {
        offenses.push({
          file,
          line: index + 1,
          snippet: match[0].trim(),
          rule: "url-builder-in-src-or-href",
        });
      }
    }
    for (const match of line.matchAll(NAVIGATION_RE)) {
      offenses.push({
        file,
        line: index + 1,
        snippet: match[0].trim(),
        rule: "api-path-in-programmatic-navigation",
      });
    }
  });

  return offenses;
}

describe("browser-initiated authenticated API requests", () => {
  it("no component hands an /api/ URL to the browser as src/href/navigation", () => {
    const offenses = collectSourceFiles(SRC_ROOT).flatMap((abs) =>
      findOffenses(relative(SRC_ROOT, abs), readFileSync(abs, "utf8")),
    );

    expect(
      offenses,
      offenses.length === 0
        ? ""
        : "Browser-issued requests cannot carry the bearer token, so these 401 " +
            "instead of loading. Fetch through fetchMediaObjectUrl / " +
            "downloadMediaFile in @/lib/authed-media instead. Offenders:\n" +
            offenses
              .map((o) => `  ${o.file}:${o.line} [${o.rule}] ${o.snippet}`)
              .join("\n"),
    ).toEqual([]);
  });

  it("detects each offending shape (self-check)", () => {
    // Guards the scanner itself: a regex that silently stops matching would
    // turn this contract into a no-op.
    const offenses = findOffenses(
      "fixture.tsx",
      [
        'const a = <img src={`/api/books/${id}/cover`} />;',
        'const b = <a href="/api/export/json" download />;',
        "const c = <a href={downloadBackupUrl(id)} />;",
        "const d = <img src={coverUrlFor(book)} />;",
        'window.open("/api/export/csv");',
        'location.href = "/api/backups/1/download";',
      ].join("\n"),
    );
    expect(offenses.map((o) => o.rule)).toEqual([
      "api-path-in-src-or-href",
      "api-path-in-src-or-href",
      "url-builder-in-src-or-href",
      "url-builder-in-src-or-href",
      "api-path-in-programmatic-navigation",
      "api-path-in-programmatic-navigation",
    ]);
  });

  it("does not flag non-API urls or comments (self-check)", () => {
    const offenses = findOffenses(
      "fixture.tsx",
      [
        "// <img src={`/api/books/1/cover`} /> in a comment is fine",
        "/* href=\"/api/export/json\" in a block comment is fine */",
        'const a = <img src={trimmed} />;',
        'const b = <a href="https://example.com/docs" />;',
        "const c = <a href={docsHref} />;",
        'const d = <img src={src ?? undefined} />;',
      ].join("\n"),
    );
    expect(offenses).toEqual([]);
  });
});
