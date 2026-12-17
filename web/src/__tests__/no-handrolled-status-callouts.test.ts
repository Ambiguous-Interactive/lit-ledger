import { describe, expect, it } from "vitest";

/**
 * Design-system regression guard (Phase 6.5/6.6).
 *
 * Inline status callouts — form errors, degraded-mode notices, remediation
 * hints, import outcomes — must render through the shared `Banner` primitive
 * (`components/ui/banner.tsx`), never through a hand-rolled
 * `<div className="... border-destructive/50 bg-destructive/10 p-3 ...">`.
 *
 * Hand-rolled callouts are banned because every copy drifts independently:
 * before this guard landed, production carried three different error surfaces
 * (`border-destructive/50` vs `border-destructive/30` vs no border at all),
 * inconsistent icons, and inconsistent live-region roles — so the same failure
 * announced differently depending on which screen surfaced it. `Banner` owns
 * the tone surface (`ui/status-tone.ts`), the leading icon, and the
 * `role="alert"` (error) / `role="status"` (everything else) mapping in one
 * place.
 *
 * DETECTION SHAPE: a single class-name string literal that carries BOTH a
 * tone-tinted background utility (`bg-destructive/10`, `bg-warning-bg`, ...)
 * AND its own padding (`p-3`, `px-3`, `py-2`, ...). Padding is the
 * discriminator that separates a *callout surface* from the legitimate
 * non-callout uses of the same tone tints:
 *  - `Badge`/`Pill` variant class overrides (tone tint, no padding of their
 *    own — the primitive supplies it), and
 *  - hover/focus affordances (`hover:bg-warning/20`), which are variant-
 *    prefixed and therefore excluded by the leading-boundary rule.
 *
 * SCOPE: production `.ts`/`.tsx` under `web/src`, excluding `components/ui/`
 * — the primitives themselves are where these surfaces are legitimately
 * defined.
 *
 * OUT OF SCOPE (the guard does NOT promise to catch these): a callout whose
 * tint and padding are split across separate literals, e.g.
 * `cn("rounded-md border p-3", isError && "bg-destructive/10")`. Detecting
 * that needs class-name flow analysis rather than a literal scan; the shape has
 * never appeared in this codebase, and the review rule in
 * `.llm/design-system.md` covers it.
 */

const sourceModules = import.meta.glob("../**/*.{ts,tsx}", {
  query: "?raw",
  eager: true,
  import: "default",
}) as Record<string, string>;

const TEST_PATH_FRAGMENTS = ["/__tests__/", "/test/", ".test.", ".spec."];

// The design-system primitives own these surfaces by definition.
const PRIMITIVE_PATH_FRAGMENT = "/components/ui/";

const TONE = "(?:destructive|warning|success|info)";

// A tone-*tinted* background utility with no variant prefix. Only the two
// tinted spellings count — `bg-<tone>-bg` and `bg-<tone>/<opacity>`; a solid
// `bg-destructive` fill is a badge/dot, not a callout surface. The leading
// boundary rejects `hover:bg-warning/20` and `group-hover:bg-success-bg`
// (the char before `bg-` would be `:`), while still matching at string start.
const TONE_BACKGROUND = new RegExp(
  `(?<![\\w:/-])bg-${TONE}(?:-bg(?![\\w-])|\\/\\d{1,3}(?![\\w-]))`,
);

// Self-supplied padding — the marker of a standalone callout surface.
const OWN_PADDING = /(?<![\w:/-])p[trblxy]?-(?:\d|\[)/;

// Double-quoted, single-quoted, and backtick string literals. Class-name
// strings are never split across lines by Prettier, but `cn(...)` template
// literals can be, so literals are extracted from the whole file rather than
// line by line.
const STRING_LITERAL = /"[^"\n]*"|'[^'\n]*'|`[^`]*`/g;

function isProductionSource(path: string): boolean {
  if (!path.endsWith(".ts") && !path.endsWith(".tsx")) return false;
  if (path.includes(PRIMITIVE_PATH_FRAGMENT)) return false;
  return !TEST_PATH_FRAGMENTS.some((fragment) => path.includes(fragment));
}

function isHandRolledCallout(classNameLiteral: string): boolean {
  return (
    TONE_BACKGROUND.test(classNameLiteral) && OWN_PADDING.test(classNameLiteral)
  );
}

interface Violation {
  path: string;
  line: number;
  literal: string;
}

function findViolations(): Violation[] {
  const violations: Violation[] = [];
  for (const [path, source] of Object.entries(sourceModules)) {
    if (!isProductionSource(path)) continue;
    for (const match of source.matchAll(STRING_LITERAL)) {
      const literal = match[0];
      if (!isHandRolledCallout(literal)) continue;
      violations.push({
        path: path.replace(/^\.\.\//, "src/"),
        line: source.slice(0, match.index).split("\n").length,
        literal: literal.slice(0, 160),
      });
    }
  }
  return violations;
}

describe("design-system: no hand-rolled status callouts", () => {
  it("matches callout surfaces and spares primitive/affordance tints (self-check)", () => {
    const positives = [
      '"flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive"',
      '"mb-4 flex items-start gap-2 rounded-lg border border-warning/50 bg-warning/10 p-3 text-sm"',
      '"flex flex-col gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs"',
      '"rounded-lg border border-success/30 bg-success-bg p-3 text-sm text-foreground"',
      '"border-b border-warning/40 bg-warning-bg px-3 py-1.5 text-xs text-foreground"',
      '"rounded-md bg-destructive/10 p-2 text-sm text-destructive"',
    ];
    for (const sample of positives) {
      expect(isHandRolledCallout(sample), `${sample} should be detected`).toBe(
        true,
      );
    }

    const negatives = [
      // Badge/Pill variant overrides: tone tint, no padding of their own.
      '"border-warning/40 bg-warning/15 text-warning-foreground"',
      '"bg-success-bg text-foreground hover:bg-success-bg"',
      '"bg-destructive/10 text-foreground hover:bg-destructive/10"',
      // Variant-prefixed affordances keep their padding but are not surfaces.
      '"rounded-md px-3 py-1.5 text-sm text-destructive hover:bg-destructive/10"',
      '"inline-flex items-center gap-1 rounded border border-warning/40 bg-background/60 px-2 py-1 hover:bg-warning/20"',
      // Banner call sites: padding overrides with no tone tint of their own.
      '"px-3 py-2 text-xs"',
      '"mb-4"',
      // Neutral surfaces are not tone callouts.
      '"rounded-md border border-border bg-muted/50 p-2 text-xs text-muted-foreground"',
      // Solid tone fills are badges/dots, not tinted callout surfaces.
      '"flex h-5 min-w-5 items-center justify-center rounded-full bg-destructive px-1 text-[10px] text-destructive-foreground"',
      '"rounded-full bg-success px-2 py-0.5 text-success-foreground"',
    ];
    for (const sample of negatives) {
      expect(
        isHandRolledCallout(sample),
        `${sample} should NOT be detected`,
      ).toBe(false);
    }
  });

  it("scans a non-trivial number of production source files", () => {
    const scanned = Object.keys(sourceModules).filter(isProductionSource);
    // A broken glob or an over-broad exclusion would make the guard pass
    // vacuously; pin the scanned surface so that regresses loudly.
    expect(scanned.length).toBeGreaterThan(50);
  });

  it("is absent from production web UI source", () => {
    const violations = findViolations();
    const report = violations
      .map((v) => `  ${v.path}:${v.line}  ${v.literal}`)
      .join("\n");
    expect(
      violations,
      violations.length === 0
        ? ""
        : `Found ${violations.length} hand-rolled status callout(s) in production UI. ` +
            `Render inline status through <Banner tone="error|warning|success|info"> ` +
            `(components/ui/banner.tsx) so the tone surface, icon, and live-region ` +
            `role stay consistent:\n${report}`,
    ).toHaveLength(0);
  });
});
