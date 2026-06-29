import { describe, it, expect } from "vitest";

import { builtInThemes } from "@/lib/themes";
import type { ThemeColors, ThemeDefinition } from "@/lib/types";

// These guards pin the accessibility contract for the shared status-tone
// surfaces used by Banner and Toast: body text (`text-foreground`) sitting on a
// tone-tinted background must stay above WCAG AA (4.5:1) in every built-in
// theme. The tints mirror the production CSS (`--color-*-bg` is the tone color
// alpha-composited over the surface at the documented opacity; the error tone
// uses `bg-destructive/10`).

function toRgb(hex: string): [number, number, number] {
  const match = hex.match(/^#([0-9a-f]{6})$/i);
  if (!match) {
    throw new Error(`Expected a 6-digit hex color, got ${hex}`);
  }
  return [0, 2, 4].map((index) =>
    Number.parseInt(match[1].slice(index, index + 2), 16),
  ) as [number, number, number];
}

function relativeLuminance(hex: string): number {
  const channels = toRgb(hex).map((channel) => channel / 255);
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

// Alpha-composite `tone` at `alpha` opacity over an opaque `surface`, matching
// how `color-mix(in srgb, tone X%, transparent)` renders over a background.
function composite(tone: string, surface: string, alpha: number): string {
  const toneRgb = toRgb(tone);
  const surfaceRgb = toRgb(surface);
  const mixed = toneRgb.map((channel, index) =>
    Math.round(channel * alpha + surfaceRgb[index] * (1 - alpha)),
  );
  return `#${mixed
    .map((channel) => channel.toString(16).padStart(2, "0"))
    .join("")}`;
}

function mix(base: string, target: string, baseWeight: number): string {
  const baseRgb = toRgb(base);
  const targetRgb = toRgb(target);
  const mixed = baseRgb.map((channel, index) =>
    Math.round(channel * baseWeight + targetRgb[index] * (1 - baseWeight)),
  );
  return `#${mixed
    .map((channel) => channel.toString(16).padStart(2, "0"))
    .join("")}`;
}

function infoColor(theme: ThemeDefinition): string {
  // Mirrors `applyTheme` in lib/themes.ts: info is theme-fixed, not part of the
  // persisted ThemeColors wire shape.
  return theme.name === "Dusk" ? "#8AA3CF" : "#5C7AAB";
}

const tints: ReadonlyArray<{
  name: string;
  color: (theme: ThemeDefinition) => string;
  alpha: number;
}> = [
  { name: "info", color: infoColor, alpha: 0.2 },
  { name: "success", color: (theme) => theme.colors.success, alpha: 0.2 },
  { name: "warning", color: (theme) => theme.colors.warning, alpha: 0.22 },
  { name: "error", color: (theme) => theme.colors.destructive, alpha: 0.1 },
];

const surfaces: ReadonlyArray<{
  name: string;
  color: (colors: ThemeColors) => string;
}> = [
  { name: "background", color: (colors) => colors.background },
  { name: "card", color: (colors) => colors.card },
  { name: "popover", color: (colors) => colors.popover },
];

describe("status-tone surface contrast", () => {
  it("keeps body text above AA on every tinted tone surface", () => {
    for (const theme of builtInThemes) {
      for (const tint of tints) {
        for (const surface of surfaces) {
          const effective = composite(
            tint.color(theme),
            surface.color(theme.colors),
            tint.alpha,
          );
          expect(
            contrastRatio(theme.colors.foreground, effective),
            `${theme.name} ${tint.name} tint over ${surface.name} should pass AA for body text`,
          ).toBeGreaterThanOrEqual(4.5);
        }
      }
    }
  });

  it("keeps body text above AA on the opaque neutral surfaces", () => {
    for (const theme of builtInThemes) {
      for (const surface of ["muted", "popover", "card"] as const) {
        expect(
          contrastRatio(theme.colors.foreground, theme.colors[surface]),
          `${theme.name} foreground on ${surface} should pass AA`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }
  });

  it("keeps warning icons and dots above WCAG non-text contrast on matching tinted surfaces", () => {
    const warningTint = tints.find((tint) => tint.name === "warning");
    expect(warningTint).toBeDefined();
    for (const theme of builtInThemes) {
      for (const surface of surfaces) {
        const effective = composite(
          warningTint!.color(theme),
          surface.color(theme.colors),
          warningTint!.alpha,
        );
        expect(
          contrastRatio(warningTint!.color(theme), effective),
          `${theme.name} warning icon over warning tint on ${surface.name} should pass WCAG 1.4.11`,
        ).toBeGreaterThanOrEqual(3);
      }
    }
  });

  it("keeps warning foreground text above AA on matching tinted surfaces", () => {
    const warningTint = tints.find((tint) => tint.name === "warning");
    expect(warningTint).toBeDefined();
    for (const theme of builtInThemes) {
      for (const surface of surfaces) {
        const effective = composite(
          warningTint!.color(theme),
          surface.color(theme.colors),
          warningTint!.alpha,
        );
        expect(
          contrastRatio(theme.colors.warningForeground, effective),
          `${theme.name} warning foreground over warning tint on ${surface.name} should pass AA`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }
  });

  it("keeps plain tone text colors above AA on neutral surfaces", () => {
    const textTones: ReadonlyArray<{
      name: string;
      color: (theme: ThemeDefinition) => string;
    }> = [
      {
        name: "success",
        color: (theme) =>
          mix(theme.colors.success, theme.colors.foreground, 0.7),
      },
      {
        name: "warning",
        color: (theme) =>
          mix(theme.colors.warning, theme.colors.foreground, 0.7),
      },
      {
        name: "destructive",
        color: (theme) =>
          mix(theme.colors.destructive, theme.colors.foreground, 0.7),
      },
    ];

    for (const theme of builtInThemes) {
      for (const tone of textTones) {
        for (const surface of surfaces) {
          expect(
            contrastRatio(tone.color(theme), surface.color(theme.colors)),
            `${theme.name} ${tone.name} text over ${surface.name} should pass AA`,
          ).toBeGreaterThanOrEqual(4.5);
        }
      }
    }
  });
});
