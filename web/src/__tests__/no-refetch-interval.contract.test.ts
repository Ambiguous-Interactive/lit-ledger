import { describe, expect, it } from "vitest";
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative, resolve } from "node:path";

// -----------------------------------------------------------------------------
// `refetchInterval` is forbidden on the new realtime-by-default surface.
//
// Phase 2 of the realtime overhaul replaced every TanStack Query
// `refetchInterval` poll with `useRealtimeInvalidate(...)`, which subscribes
// to the in-process eventbus over SSE and invalidates query keys reactively
// instead of beating the API every N seconds. The contract guards every
// `*.ts` / `*.tsx` file under `web/src/pages/` and `web/src/components/`
// against the literal token `refetchInterval`.
//
// Allowlist (sorted, unique, asserted):
//
//   • web/src/components/NotificationCenter.tsx — keeps a 30-second
//     `refetchInterval` as a belt-and-suspenders fallback for when the SSE
//     stream is degraded. Notifications are critical-path UX so the
//     fallback poll is intentional.
//   • web/src/pages/ActivityDetail.tsx — keeps a 2-second
//     `refetchInterval` on FOUR queries: the snapshot query against
//     `/api/activity` that resolves the page header, AND the per-tab
//     logs/spans/events queries below it. All four are ACTIVE only
//     while the underlying activity is in-flight. Activity drill-down
//     is a transient view that exists for the duration of one
//     long-running job; the new ring-buffer records (and the activity
//     snapshot) do not have a per-record SSE topic, so polling is the
//     only available "fresh data" signal until the activity terminates.
//     Polling auto-stops on terminal status (the snapshot query uses a
//     functional `refetchInterval` that returns false when the matching
//     entry is missing or has a terminal status; the three per-tab
//     queries gate on the derived `inFlight` boolean).
//   • web/src/pages/Library.tsx — keeps a SHORT 2-second `refetchInterval`
//     ON THE ACTIVE bulk-enrichment job query as a belt-and-suspenders
//     guard around the realtime invalidation; the long poll is only active
//     while a job is running and is documented inline.
//   • web/src/__tests__/no-refetch-interval.contract.test.ts — this file
//     itself contains the literal forbidden token in its rule
//     enforcement.
//
// Failure message points at `.llm/skills/realtime-by-default/SKILL.md` so authors
// have a single place to learn the migration pattern.
// -----------------------------------------------------------------------------

const REPO_ROOT = resolve(__dirname, "..", "..", "..");
const WEB_ROOT = resolve(__dirname, "..", "..");

const ALLOWLIST: ReadonlyArray<string> = [
  "web/src/__tests__/no-refetch-interval.contract.test.ts",
  "web/src/components/NotificationCenter.tsx",
  "web/src/pages/ActivityDetail.tsx",
  "web/src/pages/Library.tsx",
];

// SKIP_DIRS lists directory base names that are pruned during the walk.
// `__tests__` is excluded because Phase-2 regression tests legitimately
// mention the literal token in test rationale comments and msw fixtures
// (e.g. asserting that the previous `refetchInterval` ladder no longer
// fires); production source under `pages/` and `components/` is the
// surface the realtime contract guards.
const SKIP_DIRS = new Set<string>(["__tests__"]);

function listSourceFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir)) {
    const abs = join(dir, entry);
    const stat = statSync(abs);
    if (stat.isDirectory()) {
      if (SKIP_DIRS.has(entry)) {
        continue;
      }
      out.push(...listSourceFiles(abs));
      continue;
    }
    if (!stat.isFile()) {
      continue;
    }
    if (!(entry.endsWith(".ts") || entry.endsWith(".tsx"))) {
      continue;
    }
    out.push(abs);
  }
  return out;
}

describe("refetchInterval is forbidden on realtime-by-default surfaces", () => {
  it("allowlist is sorted and unique", () => {
    const sorted = [...ALLOWLIST].sort();
    expect(ALLOWLIST).toEqual(sorted);
    expect(new Set(ALLOWLIST).size).toBe(ALLOWLIST.length);
  });

  it("no .ts/.tsx file under pages/ or components/ contains refetchInterval (allowlist excepted)", () => {
    const roots = [
      resolve(WEB_ROOT, "src", "pages"),
      resolve(WEB_ROOT, "src", "components"),
    ];
    const violations: string[] = [];
    for (const root of roots) {
      for (const abs of listSourceFiles(root)) {
        const repoRel = relative(REPO_ROOT, abs).split("\\").join("/");
        if (ALLOWLIST.includes(repoRel)) {
          continue;
        }
        const contents = readFileSync(abs, "utf8");
        if (!contents.includes("refetchInterval")) {
          continue;
        }
        violations.push(
          `${repoRel} contains refetchInterval — replace with useRealtimeInvalidate(...) per .llm/skills/realtime-by-default/SKILL.md`,
        );
      }
    }
    if (violations.length > 0) {
      throw new Error(
        `refetchInterval contract violations:\n  ${violations.sort().join("\n  ")}`,
      );
    }
  });
});
