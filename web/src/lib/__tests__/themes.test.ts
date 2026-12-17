import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import {
  applyTheme,
  buildCustomTheme,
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

const staticMutedForegroundFallbacks = [
  ["Warm", ":root", "#805936"],
  ["Paper", '[data-theme="paper"]', "#7A614B"],
  ["Dusk", '[data-theme="dusk"]', "#A89173"],
] as const;

const staticThemeSelectors = {
  Warm: ":root",
  Paper: '[data-theme="paper"]',
  Dusk: '[data-theme="dusk"]',
  Dispatch: '[data-theme="dispatch"]',
} as const satisfies Record<string, string>;

const staticThemeColorTokens = {
  "--ll-bg-canvas": "background",
  "--ll-bg-sidebar": "sidebar",
  "--ll-bg-card": "card",
  "--ll-bg-elev": "popover",
  "--ll-fg-1": "foreground",
  "--ll-fg-3": "mutedForeground",
  "--ll-border": "border",
  "--ll-accent": "primary",
  "--ll-accent-soft": "accent",
} as const;

function cssRuleFromSource(source: string, selector: string): string {
  const withoutComments = source.replace(/\/\*[\s\S]*?\*\//g, " ");
  const blocks = [...withoutComments.matchAll(/([^{}]+){([^{}]*)}/g)]
    .filter((match) =>
      match[1]
        .split(",")
        .map((candidate) => candidate.trim().replace(/\s+/g, " "))
        .includes(selector),
    )
    .map((match) => match[2]);
  if (blocks.length === 0) {
    throw new Error(`Missing CSS rule for ${selector}`);
  }
  if (blocks.length > 1) {
    throw new Error(`Duplicate CSS rule for ${selector}`);
  }
  return blocks[0];
}

function cssRule(selector: string): string {
  return cssRuleFromSource(indexCss, selector);
}

function cssCustomProperty(selector: string, property: string): string {
  const escapedProperty = property.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const match = cssRule(selector).match(
    new RegExp(`${escapedProperty}:\\s*([^;]+);`),
  );
  if (!match) {
    throw new Error(`Missing ${property} in ${selector}`);
  }
  return match[1].trim();
}

function normalizeCssValue(value: string): string {
  return value.trim().replace(/\s+/g, " ").toLowerCase();
}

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
    ["Warm", "#805936"],
    ["Paper", "#7A614B"],
    ["Dusk", "#A89173"],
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
        mutedForeground: "#805936",
        warning: "#B58517",
      },
    };

    expect(parseTheme(JSON.stringify(legacy))).toEqual(current);
  });

  it("canonicalizes legacy persisted Dusk primary/ring accent colors", () => {
    const current = builtInThemes.find((theme) => theme.name === "Dusk");
    expect(current).toBeDefined();

    const legacy = {
      ...current,
      colors: {
        ...current!.colors,
        primary: "#D08B4A",
        ring: "#D08B4A",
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

  it("canonicalizes legacy persisted Dispatch warning foreground colors", () => {
    const current = builtInThemes.find((theme) => theme.name === "Dispatch");
    expect(current).toBeDefined();

    const legacy = {
      ...current,
      colors: {
        ...current!.colors,
        warningForeground: "#131312",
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

  it("parses custom themes with valid appearance data", () => {
    const dispatch = builtInThemes.find((theme) => theme.name === "Dispatch")!;
    const custom = buildCustomTheme(dispatch, {
      ...dispatch.colors,
      primary: "#ff5033",
    });

    expect(parseTheme(JSON.stringify(custom))).toEqual(custom);
  });

  it("strips malformed custom appearance data while preserving colors", () => {
    const dispatch = builtInThemes.find((theme) => theme.name === "Dispatch")!;
    const custom = {
      ...buildCustomTheme(dispatch, {
        ...dispatch.colors,
        primary: "#ff5033",
      }),
      appearance: {
        ...dispatch.appearance,
        chart: "not-a-chart-palette",
      },
    };

    expect(parseTheme(JSON.stringify(custom))).toEqual({
      name: "Custom",
      colors: custom.colors,
    });
  });

  it("rejects malformed persisted theme colors", () => {
    expect(parseTheme("{not-json")).toBeNull();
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

  it.each(staticMutedForegroundFallbacks)(
    "keeps static %s muted foreground fallback aligned to themes.ts",
    (_name, selector, value) => {
      const escapedSelector = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      expect(indexCss).toMatch(
        new RegExp(`${escapedSelector}[^}]*--ll-fg-3:\\s*${value};`, "i"),
      );
    },
  );

  it("rejects duplicate guarded CSS selectors in the test parser", () => {
    expect(() =>
      cssRuleFromSource(
        `
        .ll-serif { font-weight: var(--ll-heading-weight, 600); }
        .ll-serif /* duplicate override */, body { font-weight: 700; }
      `,
        ".ll-serif",
      ),
    ).toThrow(/Duplicate CSS rule/);
  });

  it("keeps static CSS built-in theme tokens aligned to builtInThemes", () => {
    for (const theme of builtInThemes) {
      const selector =
        staticThemeSelectors[theme.name as keyof typeof staticThemeSelectors];
      expect(selector, `${theme.name} static selector`).toBeDefined();

      for (const [cssToken, themeKey] of Object.entries(
        staticThemeColorTokens,
      ) as [string, keyof typeof theme.colors][]) {
        expect(
          normalizeCssValue(cssCustomProperty(selector, cssToken)),
          `${theme.name} ${cssToken} should match ThemeColors.${themeKey}`,
        ).toBe(normalizeCssValue(theme.colors[themeKey]));
      }
    }
  });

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

  it("registers the Dispatch built-in with a Geist, lowercase-heading appearance", () => {
    const dispatch = builtInThemes.find((theme) => theme.name === "Dispatch");
    expect(dispatch).toBeDefined();
    expect(dispatch!.appearance?.fontSans).toContain("Geist");
    expect(dispatch!.appearance?.headingTransform).toBe("lowercase");
    expect(dispatch!.appearance?.headingWeight).toBe("500");
    expect(dispatch!.colors.primary.toLowerCase()).toBe("#ff4023");
    expect(parseTheme(JSON.stringify(dispatch))).toEqual(dispatch);
  });

  it("keeps .ll-serif consuming heading appearance variables", () => {
    const rule = cssRule(".ll-serif");
    expect(rule).toContain(
      "text-transform: var(--ll-heading-transform, none);",
    );
    expect(rule).toContain("font-weight: var(--ll-heading-weight, 600);");
  });

  it("applies a per-theme appearance and resets it for themes without one", () => {
    const dispatch = builtInThemes.find((theme) => theme.name === "Dispatch")!;
    applyTheme(dispatch.colors, dispatch.appearance);

    const style = document.documentElement.style;
    expect(style.getPropertyValue("--font-sans")).toContain("Geist");
    expect(style.getPropertyValue("--ll-r-md")).toBe("6px");
    expect(style.getPropertyValue("--ll-heading-transform")).toBe("lowercase");
    expect(style.getPropertyValue("--ll-heading-weight")).toBe("500");
    expect(style.getPropertyValue("--ll-chart-1")).toBe("#5b8def");

    // Switching to a theme without an appearance restores the standard look.
    const warm = getDefaultTheme();
    applyTheme(warm.colors, warm.appearance);
    expect(style.getPropertyValue("--font-sans")).toContain(
      "Plus Jakarta Sans",
    );
    expect(style.getPropertyValue("--ll-r-md")).toBe("10px");
    expect(style.getPropertyValue("--ll-heading-transform")).toBe("none");
    expect(style.getPropertyValue("--ll-heading-weight")).toBe("600");
  });

  it("keeps every built-in primary action above AA after the accent rework", () => {
    // Guards the dusk #c4742f and dispatch #ff4023 accents specifically: their
    // computed button hover/pressed shades must stay >= 4.5:1 on the label.
    for (const name of ["Dusk", "Dispatch"]) {
      const theme = builtInThemes.find((candidate) => candidate.name === name)!;
      const action = getPrimaryActionColors(theme.colors);
      for (const background of [
        theme.colors.primary,
        action.hover,
        action.pressed,
      ]) {
        expect(
          contrastRatio(background, action.foreground),
          `${name} ${background}`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});
