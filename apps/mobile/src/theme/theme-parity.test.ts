/// <reference types="node" />
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

import {
  DENSITY_NAMES,
  THEME_NAMES,
  buildTheme,
  defaultThemeForColorScheme,
} from "./tokens";
import type { DensityName, ThemeColors, ThemeName } from "./tokens";

// The web token bridge in web/src/index.css is the single source of truth for
// the warm/paper/dusk palette, radii, density, typography, and motion tokens.
// These tests assert the mobile theme module mirrors it byte-for-byte so the
// two clients never drift. If web/src/index.css changes, this test fails until
// apps/mobile/src/theme/tokens.ts is updated to match.

const here = dirname(fileURLToPath(import.meta.url));
const webTokenCss = readFileSync(
  resolve(here, "../../../../web/src/index.css"),
  "utf8",
);

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function ruleDeclarations(css: string, selector: string): Map<string, string> {
  const match = css.match(
    new RegExp(escapeRegExp(selector) + "\\s*\\{([^}]*)\\}"),
  );
  if (!match) {
    throw new Error(`selector ${selector} not found in web/src/index.css`);
  }
  const declarations = new Map<string, string>();
  for (const segment of match[1].split(";")) {
    const colon = segment.indexOf(":");
    if (colon === -1) {
      continue;
    }
    const key = segment.slice(0, colon).trim();
    const value = segment
      .slice(colon + 1)
      .trim()
      .replace(/\s+/g, " ");
    if (key.startsWith("--")) {
      declarations.set(key, value);
    }
  }
  return declarations;
}

const themeSelectors: Record<ThemeName, string> = {
  warm: ":root",
  paper: '[data-theme="paper"]',
  dusk: '[data-theme="dusk"]',
  dispatch: '[data-theme="dispatch"]',
};

const densitySelectors: Record<DensityName, string> = {
  compact: '[data-density="compact"]',
  comfortable: '[data-density="comfortable"]',
  spacious: '[data-density="spacious"]',
};

// Maps each web `--ll-*` custom property to its mobile ThemeColors key.
const colorTokenMap: Record<string, keyof ThemeColors> = {
  "--ll-bg-canvas": "bgCanvas",
  "--ll-bg-sidebar": "bgSidebar",
  "--ll-bg-card": "bgCard",
  "--ll-bg-elev": "bgElev",
  "--ll-bg-hover": "bgHover",
  "--ll-bg-tint": "bgTint",
  "--ll-fg-1": "fg1",
  "--ll-fg-2": "fg2",
  "--ll-fg-3": "fg3",
  "--ll-fg-4": "fg4",
  "--ll-fg-onaccent": "fgOnAccent",
  "--ll-border": "border",
  "--ll-border-strong": "borderStrong",
  "--ll-border-subtle": "borderSubtle",
  "--ll-accent": "accent",
  "--ll-accent-hover": "accentHover",
  "--ll-accent-pressed": "accentPressed",
  "--ll-accent-soft": "accentSoft",
  "--ll-ok-500": "ok500",
  "--ll-ok-bg": "okBg",
  "--ll-warn-500": "warn500",
  "--ll-warn-bg": "warnBg",
  "--ll-error-500": "error500",
  "--ll-error-bg": "errorBg",
  "--ll-info-500": "info500",
  "--ll-info-bg": "infoBg",
};

function pixels(value: string | undefined): number {
  if (value === undefined) {
    throw new Error("missing pixel token");
  }
  const parsed = Number.parseInt(value.replace("px", ""), 10);
  if (!Number.isFinite(parsed)) {
    throw new Error(`unparseable pixel token: ${value}`);
  }
  return parsed;
}

function firstQuotedFamily(value: string | undefined): string {
  if (value === undefined) {
    throw new Error("missing font token");
  }
  const match = value.match(/"([^"]+)"/);
  if (!match) {
    throw new Error(`no quoted font family in: ${value}`);
  }
  return match[1];
}

describe("mobile theme parity with web/src/index.css", () => {
  it("covers exactly the warm/paper/dusk/dispatch themes the web bridge defines", () => {
    expect([...THEME_NAMES].sort()).toEqual([
      "dispatch",
      "dusk",
      "paper",
      "warm",
    ]);
    expect([...DENSITY_NAMES].sort()).toEqual([
      "comfortable",
      "compact",
      "spacious",
    ]);
  });

  // Per-theme blocks override only the tokens they change; warm reads from
  // :root, others fall back to :root for any token they do not redefine.
  function themeToken(themeName: ThemeName, key: string): string | undefined {
    const root = ruleDeclarations(webTokenCss, ":root");
    if (themeName === "warm") {
      return root.get(key);
    }
    const block = ruleDeclarations(webTokenCss, themeSelectors[themeName]);
    return block.get(key) ?? root.get(key);
  }

  for (const themeName of THEME_NAMES) {
    it(`mirrors every color token for the ${themeName} theme`, () => {
      const declarations = ruleDeclarations(
        webTokenCss,
        themeSelectors[themeName],
      );
      const { colors } = buildTheme(themeName, "comfortable");
      const checkedKeys = new Set<keyof ThemeColors>();
      for (const [cssKey, jsKey] of Object.entries(colorTokenMap)) {
        expect(declarations.get(cssKey), `${themeName} ${cssKey}`).toBe(
          colors[jsKey],
        );
        checkedKeys.add(jsKey);
      }
      // Every mobile color must be backed by a mirrored web token: no extra
      // mobile-only colors can sneak in unverified.
      for (const key of Object.keys(colors) as (keyof ThemeColors)[]) {
        expect(checkedKeys.has(key), `unmapped mobile color ${key}`).toBe(true);
      }
    });
  }

  for (const themeName of THEME_NAMES) {
    it(`mirrors the radius scale for the ${themeName} theme`, () => {
      const { radii } = buildTheme(themeName, "comfortable");
      expect(radii.xs).toBe(pixels(themeToken(themeName, "--ll-r-xs")));
      expect(radii.sm).toBe(pixels(themeToken(themeName, "--ll-r-sm")));
      expect(radii.md).toBe(pixels(themeToken(themeName, "--ll-r-md")));
      expect(radii.lg).toBe(pixels(themeToken(themeName, "--ll-r-lg")));
      expect(radii.xl).toBe(pixels(themeToken(themeName, "--ll-r-xl")));
      expect(radii.pill).toBe(pixels(themeToken(themeName, "--ll-r-pill")));
    });
  }

  for (const densityName of DENSITY_NAMES) {
    it(`mirrors the ${densityName} density spacing`, () => {
      const declarations = ruleDeclarations(
        webTokenCss,
        densitySelectors[densityName],
      );
      const { spacing } = buildTheme("warm", densityName);
      const webRowHeight = pixels(declarations.get("--ll-row-h"));
      if (densityName === "compact") {
        // Intentional divergence: web compact row height is 42px, but mobile
        // pins compact rows to the 44px WCAG touch-target floor. Every other
        // density value still mirrors web exactly.
        expect(webRowHeight).toBe(42);
        expect(spacing.rowHeight).toBe(44);
      } else {
        expect(spacing.rowHeight).toBe(webRowHeight);
      }
      expect(spacing.cardPadding).toBe(
        pixels(declarations.get("--ll-pad-card")),
      );
      const [cellY, cellX] = (declarations.get("--ll-pad-cell") ?? "").split(
        " ",
      );
      expect(spacing.cellPaddingVertical).toBe(pixels(cellY));
      expect(spacing.cellPaddingHorizontal).toBe(pixels(cellX));
    });
  }

  it("mirrors the motion durations from :root", () => {
    const root = ruleDeclarations(webTokenCss, ":root");
    const { motion } = buildTheme("warm", "comfortable");
    expect(`${motion.fast}ms`).toBe(root.get("--dur-fast"));
    expect(`${motion.base}ms`).toBe(root.get("--dur-base"));
    expect(`${motion.slow}ms`).toBe(root.get("--dur-slow"));
  });

  for (const themeName of THEME_NAMES) {
    it(`mirrors the primary font family of each role for ${themeName}`, () => {
      const { fonts } = buildTheme(themeName, "comfortable");
      expect(fonts.sans).toBe(
        firstQuotedFamily(themeToken(themeName, "--font-sans")),
      );
      expect(fonts.serif).toBe(
        firstQuotedFamily(themeToken(themeName, "--font-serif")),
      );
      expect(fonts.mono).toBe(
        firstQuotedFamily(themeToken(themeName, "--font-mono")),
      );
    });
  }

  it("uses the warm shadow tint the web --ll-shadow-* tokens are built on", () => {
    const root = ruleDeclarations(webTokenCss, ":root");
    // Web layers two box-shadows per level over the same rgb tint; RN cannot do
    // layered shadows, so we mirror only the tint and ensure the scale grows.
    const rgb = (root.get("--ll-shadow-1") ?? "").match(
      /rgba\((\d+),\s*(\d+),\s*(\d+)/,
    );
    if (!rgb) {
      throw new Error("could not parse --ll-shadow-1 rgb tint");
    }
    const toHex = (n: string) =>
      Number.parseInt(n, 10).toString(16).padStart(2, "0");
    const tint = `#${toHex(rgb[1])}${toHex(rgb[2])}${toHex(rgb[3])}`;
    const { elevation } = buildTheme("warm", "comfortable");
    for (const level of [elevation.sm, elevation.md, elevation.lg]) {
      expect(level.shadowColor).toBe(tint);
    }
    expect(elevation.sm.shadowRadius).toBeLessThan(elevation.md.shadowRadius);
    expect(elevation.md.shadowRadius).toBeLessThan(elevation.lg.shadowRadius);
    expect(elevation.sm.elevation).toBeLessThan(elevation.lg.elevation);
  });

  it("matches the web color-scheme intent for light vs dark themes", () => {
    expect(ruleDeclarations(webTokenCss, ":root").get("color-scheme")).toBe(
      undefined,
    );
    expect(webTokenCss).toMatch(/:root\s*\{[^}]*color-scheme:\s*light/);
    expect(webTokenCss).toMatch(
      /\[data-theme="dusk"\]\s*\{[^}]*color-scheme:\s*dark/,
    );
    expect(webTokenCss).toMatch(
      /\[data-theme="dispatch"\]\s*\{[^}]*color-scheme:\s*dark/,
    );
    expect(buildTheme("warm", "comfortable").colorScheme).toBe("light");
    expect(buildTheme("paper", "comfortable").colorScheme).toBe("light");
    expect(buildTheme("dusk", "comfortable").colorScheme).toBe("dark");
    expect(buildTheme("dispatch", "comfortable").colorScheme).toBe("dark");
  });

  it("maps the system color scheme to a default theme", () => {
    expect(defaultThemeForColorScheme("dark")).toBe("dusk");
    expect(defaultThemeForColorScheme("light")).toBe("warm");
    expect(defaultThemeForColorScheme(null)).toBe("warm");
    expect(defaultThemeForColorScheme(undefined)).toBe("warm");
  });
});
