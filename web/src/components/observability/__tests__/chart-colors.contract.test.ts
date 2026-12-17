import { describe, expect, it } from "vitest";

const sourceModules = import.meta.glob("../*.{ts,tsx}", {
  query: "?raw",
  eager: true,
  import: "default",
}) as Record<string, string>;

const rawColorLiteral =
  /(["'`])(?:\\.|(?!\1)[^\\])*(?:#[0-9a-f]{3,8}\b|(?:rgba?|hsla?)\()(?:\\.|(?!\1)[^\\])*\1/gi;

describe("observability chart colors", () => {
  it("scans the production observability panels", () => {
    expect(Object.keys(sourceModules).sort()).toEqual(
      expect.arrayContaining([
        "../LatencyPanel.tsx",
        "../LogsPanel.tsx",
        "../RequestRatePanel.tsx",
        "../chart-palette.ts",
      ]),
    );
  });

  it("uses semantic CSS variables instead of raw chart hex literals", () => {
    const violations = Object.entries(sourceModules).flatMap(
      ([path, source]) => {
        const matches = [...source.matchAll(rawColorLiteral)];
        return matches.map((match) => ({
          path: path.replace(/^\.\.\//, "components/observability/"),
          match: match[0],
        }));
      },
    );

    expect(
      violations,
      violations.length === 0
        ? ""
        : `Observability charts must use the shared semantic chart palette, not raw color literals: ${violations
            .map((violation) => `${violation.path} ${violation.match}`)
            .join(", ")}`,
    ).toHaveLength(0);
  });

  it("keeps the shared palette on dedicated chart CSS variables", async () => {
    const palette = await import("../chart-palette");

    expect([...palette.OBSERVABILITY_SERIES_COLORS]).toEqual([
      "var(--ll-chart-1)",
      "var(--ll-chart-2)",
      "var(--ll-chart-3)",
      "var(--ll-chart-4)",
      "var(--ll-chart-5)",
      "var(--ll-chart-6)",
    ]);
    expect([...palette.OBSERVABILITY_STROKE_PATTERNS]).toEqual([
      "",
      "5 3",
      "2 2",
      "8 2 2 2",
      "10 3 2 3",
      "1 4",
      "12 2 4 2",
    ]);
    expect(palette.OBSERVABILITY_ERROR_FILL).toBe("var(--ll-chart-danger)");
  });
});
