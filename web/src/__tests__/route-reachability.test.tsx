import { describe, it, expect } from "vitest";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { navItems } from "@/components/Layout";

// -----------------------------------------------------------------------------
// Route-reachability invariant.
//
// Every `<Route path="..." />` in App.tsx must be classifiable as:
//   - primary      — a path value present in `navItems` (sidebar-reachable)
//   - nested-detail — shares its leading URL segment with a primary route
//                     (e.g. `/books/:id` is nested under `/library` -> loose
//                      rule: "books" or "contacts" or "loans" etc. reached
//                      from a primary). We approximate by checking the first
//                      segment matches any primary's first segment OR any
//                      known primary "sibling" segment.
//   - orphan       — none of the above.
//
// Orphans MUST match the allowlist below exactly — adding a route without
// adding a nav entry or annotating it here is a reachability regression.
//
// When this test fails it's almost always because:
//   (a) a new route was added without a nav entry — either add one, move
//       the route under an existing nested-detail prefix, or annotate it
//       here with a rationale.
//   (b) a route was retired and the allowlist has stale entries — delete
//       them from the allowlist.
// -----------------------------------------------------------------------------

const ORPHAN_ALLOWLIST = new Set<string>([
  "/setup",
  // `/onboard` is the second-stage onboarding wizard (LibrarySeedWizard).
  // It is rendered inline by `OnboardGate` when the user has no books yet
  // and intentionally has no nav entry — it's a one-shot welcome flow that
  // disappears once `library_seeded === true`.
  "/onboard",
  "*",
  // "search" — retained as a thin redirect to `/library?q=…` so legacy
  // bookmarks resolve. Phase 2 absorbed SearchPage into Library; the
  // route itself is redirect-only and intentionally has no nav entry.
  "search",
  // "backup/calibre" — Phase 4 retired the standalone page; the route is
  // now a thin redirect to `/settings#backups` kept so legacy bookmarks
  // resolve. Redirect-only routes intentionally have no nav entry.
  "backup/calibre",
  // Legacy `mega-backup` URL redirects — kept as thin 302s so old bookmarks
  // still resolve. Retired by Phase 3 once redirects have shipped a cycle.
  "mega-backup",
  "mega-backup/*",
  // `/enrichment/jobs` is reached contextually from the Library page header
  // (the "Enrich Library" button + the active-job tooltip both point here)
  // and from in-app links rather than the global sidebar — operators
  // discover the page when a bulk enrichment is in flight, not as a
  // standalone destination. No standalone nav entry by design.
  "enrichment/jobs",
  // Public auth surfaces. These render OUTSIDE the authenticated app shell
  // (no sidebar, no nav entry) and are reached pre-login: `/login` is the
  // unauthenticated landing, `/auth/callback` is the OIDC redirect target,
  // and `/invite` is the invitation-redemption flow. The `RequireAuth` gate
  // sends unauthenticated users to `/login`; there is intentionally no nav
  // entry for any of them.
  "/login",
  "/auth/callback",
  "/invite",
  // Authenticated catch-all: `<Route path="/*">` wraps the entire signed-in
  // app subtree in `<RequireAuth>`. It is structural (the descendant-routes
  // boundary), not a navigable destination, so it carries no nav entry.
  "/*",
]);

// Secondary-detail root segments — detail-route trees that have no
// dedicated primary nav entry but are reachable from primaries (e.g. a
// `BookCard` click on `/library`). Adding one requires a matching
// "reachable from which primary?" rationale comment.
const SECONDARY_DETAIL_ROOTS = new Set<string>([
  // `/books/*` are reached from `/library` book grids and Dashboard rows;
  // there is no dedicated `/books` index page, and we deliberately don't
  // build one (plan: "no new Authors index" is the parallel call).
  "books",
]);

function loadAppSource(): string {
  // Vitest runs with `web/` as the cwd, so resolving relative to cwd is
  // the portable option. `import.meta.url` can be a non-file:// scheme
  // under the Vite-transformed module graph; avoid it here.
  const appPath = resolve(process.cwd(), "src/App.tsx");
  return readFileSync(appPath, "utf8");
}

function extractRoutePaths(source: string): string[] {
  // Matches: <Route path="..." ... /> and <Route path="..." ...>
  //
  // `[^>]*?` is a negated character class that DOES permit newlines by
  // default, so attribute lists that break across lines are tolerated
  // already — `s` (dotall) is added for defense-in-depth in case the
  // regex is later refactored to use `.*?`, and makes the intent
  // explicit to future readers.
  const paths: string[] = [];
  const re = /<Route\s+[^>]*?path=["']([^"']+)["']/gs;
  let m: RegExpExecArray | null;
  while ((m = re.exec(source)) !== null) {
    paths.push(m[1]);
  }
  return paths;
}

function primaryPaths(): Set<string> {
  return new Set(navItems.map((i) => i.to));
}

function primaryLeadingSegments(): Set<string> {
  const segs = new Set<string>();
  for (const to of primaryPaths()) {
    // to === "/" -> ""; skip empty so only non-root segments count toward
    // the nested-detail classification.
    const seg = to.replace(/^\//, "").split("/")[0];
    if (seg) segs.add(seg);
  }
  return segs;
}

type Classification = "primary" | "nested-detail" | "orphan";

function classify(path: string): Classification {
  // App.tsx uses relative paths under `<Route path="/" element={<Layout />}>`
  // so a nav entry `to: "/library"` maps to the route path `library`. Also
  // accept absolute matches for defense-in-depth.
  const absolute = path.startsWith("/") ? path : `/${path}`;
  const primaries = primaryPaths();
  if (primaries.has(absolute)) return "primary";
  // The index route (empty path / "/") maps to navItems "/".
  if ((path === "/" || path === "") && primaries.has("/")) return "primary";
  const leading = absolute.replace(/^\//, "").split("/")[0];
  if (leading && primaryLeadingSegments().has(leading)) {
    return "nested-detail";
  }
  if (leading && SECONDARY_DETAIL_ROOTS.has(leading)) {
    return "nested-detail";
  }
  return "orphan";
}

describe("route reachability contract", () => {
  it("every <Route> in App.tsx classifies as primary, nested-detail, or an allowlisted orphan", () => {
    const src = loadAppSource();
    const paths = extractRoutePaths(src);
    expect(paths.length).toBeGreaterThan(0);

    const unclassified: string[] = [];
    const unexpectedOrphans: string[] = [];
    for (const p of paths) {
      const kind = classify(p);
      if (kind === "primary" || kind === "nested-detail") continue;
      if (ORPHAN_ALLOWLIST.has(p)) continue;
      // Both absolute and relative representations may appear; accept
      // either form in the allowlist.
      const asAbs = p.startsWith("/") ? p : `/${p}`;
      if (ORPHAN_ALLOWLIST.has(asAbs)) continue;
      unexpectedOrphans.push(p);
      unclassified.push(`${p} → orphan`);
    }

    expect(
      unexpectedOrphans,
      `unexpected orphan routes — add a nav entry or extend the allowlist with a rationale: ${JSON.stringify(unexpectedOrphans)}`,
    ).toEqual([]);
  });

  it("allowlist entries are not stale (every allowlisted path still exists as a <Route>)", () => {
    const src = loadAppSource();
    const paths = new Set(extractRoutePaths(src));
    const pathsPlus = new Set<string>();
    for (const p of paths) {
      pathsPlus.add(p);
      pathsPlus.add(p.startsWith("/") ? p : `/${p}`);
    }
    const stale: string[] = [];
    for (const entry of ORPHAN_ALLOWLIST) {
      if (!pathsPlus.has(entry) && !pathsPlus.has(entry.replace(/^\//, ""))) {
        stale.push(entry);
      }
    }
    expect(
      stale,
      `stale orphan allowlist entries — remove them from ORPHAN_ALLOWLIST: ${JSON.stringify(stale)}`,
    ).toEqual([]);
  });
});
