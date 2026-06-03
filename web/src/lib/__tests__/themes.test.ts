import { describe, expect, it } from "vitest";

import {
  builtInThemes,
  getDefaultTheme,
  getPrimaryActionColors,
  parseTheme,
} from "@/lib/themes";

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
});
