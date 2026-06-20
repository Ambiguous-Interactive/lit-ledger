import { describe, expect, it } from "vitest";

/**
 * Design-system regression guard (Phase 6.5).
 *
 * Production web UI must express color through the semantic token vocabulary
 * (`text-success`, `bg-warning-bg`, `text-destructive`, `text-info`,
 * `bg-card`, `text-muted-foreground`, ...) or the shared tone components
 * (`Badge`, `Pill`, `Banner`, `Toast`), never through raw Tailwind palette
 * classes such as `text-emerald-500`, `bg-green-100`, or `dark:text-red-400`.
 *
 * Raw palette classes are banned for two reasons:
 *  1. They ignore the warm/paper/dusk theme system: the semantic tokens are
 *     redefined per theme by `applyTheme()` (see `lib/themes.ts`), while raw
 *     palette classes are fixed hues.
 *  2. Their `dark:` variants key off `prefers-color-scheme`, NOT the app's
 *     selected `data-theme`, so they fail to track the chosen theme at all.
 *
 * Achromatic overlays (`bg-black/50` scrims, `bg-black/25` spine shadows,
 * `border-black/10` swatch hairlines) are intentionally NOT matched here —
 * they are decorative scrims, not semantic palette colors.
 *
 * SCOPE: this guard detects Tailwind palette *utility classes* only. Fixed
 * hues expressed as raw hex/`rgb()`/`hsl()` literals in JSX props (e.g. the
 * recharts `fill="#dc2626"` / `SERIES_COLOURS` arrays in the observability
 * panels) are a SEPARATE concern — they need a theme-aware categorical chart
 * palette, tracked as a follow-up — and are deliberately out of this guard's
 * reach. Arbitrary-value classes (`bg-[#abc123]`) are likewise not matched.
 */

// All source modules under web/src, loaded as raw text via Vite's glob import.
const sourceModules = import.meta.glob("../**/*.{ts,tsx}", {
  query: "?raw",
  eager: true,
  import: "default",
}) as Record<string, string>;

const TEST_PATH_FRAGMENTS = ["/__tests__/", "/test/", ".test.", ".spec."];

// Tailwind color-utility prefixes that take a palette color.
const UTILITY_PREFIX =
  "(?:text|bg|border|border-[trblxyse]|ring|ring-offset|from|via|to|fill|stroke|divide|divide-[xy]|outline|decoration|placeholder|accent|caret|shadow)";

// The full chromatic Tailwind palette (achromatic white/black/transparent are
// deliberately excluded).
const PALETTE_COLOR =
  "(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)";

const PALETTE_SCALE = "(?:50|100|200|300|400|500|600|700|800|900|950)";

// A `dark:`/`hover:`/`lg:` variant prefix simply sits in front of the utility,
// so matching the bare `utility-color-scale` substring catches every variant
// form (e.g. `dark:text-emerald-400` contains `text-emerald-400`). An optional
// `/<opacity>` suffix (e.g. `bg-red-900/30`) is tolerated.
const rawPaletteClass = new RegExp(
  `\\b${UTILITY_PREFIX}-${PALETTE_COLOR}-${PALETTE_SCALE}(?:\\/\\d{1,3})?\\b`,
  "g",
);

function isProductionSource(path: string): boolean {
  if (!path.endsWith(".ts") && !path.endsWith(".tsx")) return false;
  return !TEST_PATH_FRAGMENTS.some((fragment) => path.includes(fragment));
}

interface Violation {
  path: string;
  line: number;
  text: string;
  match: string;
}

function findViolations(): Violation[] {
  const violations: Violation[] = [];
  for (const [path, source] of Object.entries(sourceModules)) {
    if (!isProductionSource(path)) continue;
    const lines = source.split("\n");
    lines.forEach((line, index) => {
      const matches = line.match(rawPaletteClass);
      if (matches) {
        for (const match of matches) {
          violations.push({
            path: path.replace(/^\.\.\//, "src/"),
            line: index + 1,
            text: line.trim(),
            match,
          });
        }
      }
    });
  }
  return violations;
}

describe("design-system: no raw Tailwind palette color classes", () => {
  it("matches every flavor of raw palette class (self-check)", () => {
    // Guards the detector itself so a future regex refactor cannot silently
    // stop catching variants, border-side, or opacity-suffixed forms.
    const positives = [
      "text-emerald-500",
      "bg-green-100",
      "dark:text-red-400",
      "hover:bg-blue-200",
      "border-amber-500/30",
      "border-l-orange-500",
      "ring-red-500",
      "bg-red-900/30",
      "text-gray-500",
      "lg:text-violet-800",
    ];
    for (const sample of positives) {
      expect(sample, `${sample} should be detected`).toMatch(rawPaletteClass);
    }

    const negatives = [
      "text-success",
      "bg-warning-bg",
      "text-destructive",
      "text-info",
      "bg-card",
      "text-muted-foreground",
      "bg-black/50",
      "bg-black/25",
      "border-black/10",
      "text-success-foreground",
    ];
    for (const sample of negatives) {
      expect(sample, `${sample} should NOT be detected`).not.toMatch(
        rawPaletteClass,
      );
    }
  });

  it("scans a non-trivial number of production source files", () => {
    const scanned = Object.keys(sourceModules).filter(isProductionSource);
    // Sanity check that the glob actually resolved real files; a broken glob
    // would otherwise make the guard pass vacuously.
    expect(scanned.length).toBeGreaterThan(50);
  });

  it("is absent from production web UI source", () => {
    const violations = findViolations();
    const report = violations
      .map((v) => `  ${v.path}:${v.line}  [${v.match}]  ${v.text}`)
      .join("\n");
    expect(
      violations,
      violations.length === 0
        ? ""
        : `Found ${violations.length} raw Tailwind palette color class(es) in production UI. ` +
            `Replace each with a semantic token (text-success / bg-warning-bg / ` +
            `text-destructive / text-info / bg-card / text-muted-foreground / ...) ` +
            `or a shared tone component (Badge / Pill / Banner / Toast):\n${report}`,
    ).toHaveLength(0);
  });
});
