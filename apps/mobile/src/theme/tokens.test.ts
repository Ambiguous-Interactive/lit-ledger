import { describe, expect, it } from "vitest";

import {
  DENSITY_NAMES,
  THEME_NAMES,
  buildTheme,
  defaultThemeForColorScheme,
} from "./tokens";

describe("buildTheme", () => {
  it("returns a fully-resolved theme for every theme/density pair", () => {
    for (const themeName of THEME_NAMES) {
      for (const densityName of DENSITY_NAMES) {
        const theme = buildTheme(themeName, densityName);
        expect(theme.name).toBe(themeName);
        expect(theme.density).toBe(densityName);
        expect(theme.colors.bgCanvas).toMatch(/^(#|rgba\()/);
        expect(theme.colors.accent).toMatch(/^#/);
        expect(theme.radii.pill).toBeGreaterThan(0);
        expect(theme.spacing.rowHeight).toBeGreaterThanOrEqual(44);
        expect(theme.typography.title.fontFamily).toBe(theme.fonts.serif);
        expect(theme.typography.body.fontFamily).toBe(theme.fonts.sans);
        expect(theme.typography.mono.fontFamily).toBe(theme.fonts.mono);
      }
    }
  });

  it("keeps every interactive row at least 44px tall for touch targets", () => {
    for (const densityName of DENSITY_NAMES) {
      expect(
        buildTheme("warm", densityName).spacing.rowHeight,
      ).toBeGreaterThanOrEqual(44);
    }
  });

  it("produces independent color objects per call so callers cannot mutate shared token state", () => {
    const first = buildTheme("warm", "comfortable");
    const second = buildTheme("warm", "comfortable");
    expect(first.colors).not.toBe(second.colors);
    first.colors.accent = "#000000";
    expect(second.colors.accent).not.toBe("#000000");
  });

  it("produces independent elevation objects (including nested shadowOffset) per call", () => {
    const first = buildTheme("warm", "comfortable");
    const second = buildTheme("warm", "comfortable");
    expect(first.elevation).not.toBe(second.elevation);
    expect(first.elevation.sm.shadowOffset).not.toBe(
      second.elevation.sm.shadowOffset,
    );
    first.elevation.sm.shadowColor = "#000000";
    first.elevation.sm.shadowOffset.height = 999;
    expect(second.elevation.sm.shadowColor).not.toBe("#000000");
    expect(second.elevation.sm.shadowOffset.height).not.toBe(999);
  });

  it("uses dark foreground text on primary controls in dusk per the design contract", () => {
    // design-system.md: "Dusk uses dark foreground text on primary controls;
    // do not assume primary-foreground is always light."
    const dusk = buildTheme("dusk", "comfortable");
    expect(dusk.colors.fgOnAccent).toBe("#1f1812");
    const warm = buildTheme("warm", "comfortable");
    expect(warm.colors.fgOnAccent).toBe("#fbf6e8");
  });
});

describe("defaultThemeForColorScheme", () => {
  it("selects dusk for dark and warm otherwise", () => {
    expect(defaultThemeForColorScheme("dark")).toBe("dusk");
    expect(defaultThemeForColorScheme("light")).toBe("warm");
    expect(defaultThemeForColorScheme(null)).toBe("warm");
    expect(defaultThemeForColorScheme(undefined)).toBe("warm");
  });
});
