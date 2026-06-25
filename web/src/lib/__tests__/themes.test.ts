import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import {
  applyTheme,
  builtInThemes,
  getDefaultTheme,
  getPrimaryActionColors,
  parseTheme,
} from "@/lib/themes";

const indexCss = readFileSync(resolve(process.cwd(), "src/index.css"), {
  encoding: "utf8",
});

const staticCssFallbacks = [
  {
    property: "--color-warning-foreground",
    value: "var(--ll-fg-1)",
  },
] as const;

function relativeLuminance(hex: string): number {
  const match = hex.match(/^#([0-9a-f]{6})$/i);
  if (!match) {
    throw new Error(`Expected a 6-digit hex color, got ${hex}`);
  }
  const channels = [0, 2, 4].map(
    (index) => Number.parseInt(match[1].slice(index, index + 2), 16) / 255,
  );
  const [red, green, blue] = channels.map((channel) =>
    channel <= 0.03928 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4,
  );
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}

function contrastRatio(a: string, b: string): number {
  const [lighter, darker] = [relativeLuminance(a), relativeLuminance(b)].sort(
    (left, right) => right - left,
  );
  return (lighter + 0.05) / (darker + 0.05);
}

describe("themes", () => {
  it("parses a complete persisted theme", () => {
    const theme = getDefaultTheme();

    expect(parseTheme(JSON.stringify(theme))).toEqual(theme);
  });

  it.each([
    ["Warm", "#8E6A47"],
    ["Paper", "#87705A"],
    ["Dusk", "#998468"],
  ] as const)(
    "canonicalizes legacy persisted %s built-in colors",
    (name, oldMutedForeground) => {
      const current = builtInThemes.find((theme) => theme.name === name);
      expect(current).toBeDefined();

      const legacy = {
        ...current,
        colors: {
          ...current!.colors,
          mutedForeground: oldMutedForeground,
        },
      };

      expect(parseTheme(JSON.stringify(legacy))).toEqual(current);
    },
  );

  it.each([
    ["Warm", "#B58517"],
    ["Paper", "#A87A13"],
  ] as const)(
    "canonicalizes legacy persisted %s warning colors",
    (name, oldWarning) => {
      const current = builtInThemes.find((theme) => theme.name === name);
      expect(current).toBeDefined();

      const legacy = {
        ...current,
        colors: {
          ...current!.colors,
          warning: oldWarning,
        },
      };

      expect(parseTheme(JSON.stringify(legacy))).toEqual(current);
    },
  );

  it("canonicalizes persisted built-ins with multiple legacy token values", () => {
    const current = builtInThemes.find((theme) => theme.name === "Warm");
    expect(current).toBeDefined();

    const legacy = {
      ...current,
      colors: {
        ...current!.colors,
        mutedForeground: "#8E6A47",
        warning: "#B58517",
      },
    };

    expect(parseTheme(JSON.stringify(legacy))).toEqual(current);
  });

  it("canonicalizes legacy persisted Dusk warning foreground colors", () => {
    const current = builtInThemes.find((theme) => theme.name === "Dusk");
    expect(current).toBeDefined();

    const legacy = {
      ...current,
      colors: {
        ...current!.colors,
        warningForeground: "#1F1812",
      },
    };

    expect(parseTheme(JSON.stringify(legacy))).toEqual(current);
  });

  it("does not rewrite a custom palette that reuses a built-in name", () => {
    const current = getDefaultTheme();
    const customNamedWarm = {
      ...current,
      colors: {
        ...current.colors,
        background: "#ffffff",
        mutedForeground: "#8E6A47",
      },
    };

    expect(parseTheme(JSON.stringify(customNamedWarm))).toEqual(
      customNamedWarm,
    );
  });

  it("rejects malformed persisted theme colors", () => {
    expect(
      parseTheme(JSON.stringify({ name: "Broken", colors: {} })),
    ).toBeNull();
    expect(
      parseTheme(
        JSON.stringify({
          name: "Broken",
          colors: { ...getDefaultTheme().colors, background: null },
        }),
      ),
    ).toBeNull();
  });

  it("keeps built-in primary action states above AA text contrast", () => {
    for (const theme of builtInThemes) {
      const action = getPrimaryActionColors(theme.colors);
      for (const background of [
        theme.colors.primary,
        action.hover,
        action.pressed,
      ]) {
        expect(
          contrastRatio(background, action.foreground),
          `${theme.name} primary action ${background} should pass AA`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }
  });

  it("keeps built-in muted text above AA contrast on common surfaces", () => {
    for (const theme of builtInThemes) {
      const surfaces = [
        ["background", theme.colors.background],
        ["sidebar", theme.colors.sidebar],
        ["muted", theme.colors.muted],
        ["card", theme.colors.card],
        ["popover", theme.colors.popover],
      ] as const;

      for (const [surfaceName, background] of surfaces) {
        expect(
          contrastRatio(theme.colors.mutedForeground, background),
          `${theme.name} mutedForeground on ${surfaceName} should pass AA`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }
  });

  it.each(staticCssFallbacks)(
    "keeps static CSS $property aligned to $value",
    ({ property, value }) => {
      expect(indexCss).toContain(`${property}: ${value};`);
    },
  );

  it("uses the dark chart palette for custom dark themes", () => {
    const customDark = {
      ...getDefaultTheme().colors,
      background: "#101010",
      card: "#181818",
      popover: "#202020",
    };

    applyTheme(customDark);

    const style = document.documentElement.style;
    expect(style.getPropertyValue("--ll-chart-1")).toBe("#78a6d8");
    expect(style.getPropertyValue("--ll-chart-danger")).toBe("#e17767");
    expect(style.getPropertyValue("--ll-info-500")).toBe("#8AA3CF");
    expect(style.getPropertyValue("color-scheme")).toBe("dark");
  });

  it("uses the dark chart palette for valid shorthand custom dark themes", () => {
    const customDark = {
      ...getDefaultTheme().colors,
      background: "#111",
      card: "#181818",
      popover: "#222",
    };

    applyTheme(customDark);

    const style = document.documentElement.style;
    expect(style.getPropertyValue("--ll-chart-1")).toBe("#78a6d8");
    expect(style.getPropertyValue("--ll-chart-danger")).toBe("#e17767");
    expect(style.getPropertyValue("color-scheme")).toBe("dark");
  });
});
