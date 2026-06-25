import type { ThemeColors, ThemeDefinition } from "./types";

const THEME_COLOR_KEYS = [
  "primary",
  "primaryForeground",
  "secondary",
  "secondaryForeground",
  "accent",
  "accentForeground",
  "background",
  "foreground",
  "muted",
  "mutedForeground",
  "card",
  "cardForeground",
  "border",
  "input",
  "ring",
  "destructive",
  "destructiveForeground",
  "sidebar",
  "sidebarForeground",
  "popover",
  "popoverForeground",
  "success",
  "successForeground",
  "warning",
  "warningForeground",
  "sidebarBorder",
  "sidebarAccent",
  "sidebarAccentForeground",
] as const satisfies readonly (keyof ThemeColors)[];

function isThemeColors(value: unknown): value is ThemeColors {
  if (value === null || typeof value !== "object") {
    return false;
  }
  const record = value as Record<string, unknown>;
  return THEME_COLOR_KEYS.every((key) => typeof record[key] === "string");
}

function colorsMatch(
  left: ThemeColors,
  right: ThemeColors,
  options: { ignoreKeys?: readonly (keyof ThemeColors)[] } = {},
): boolean {
  const ignored = new Set(options.ignoreKeys ?? []);
  return THEME_COLOR_KEYS.every(
    (key) =>
      ignored.has(key) || left[key].toLowerCase() === right[key].toLowerCase(),
  );
}

function hexToRgb(value: string): [number, number, number] | null {
  const match = value.match(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
  if (!match) {
    return null;
  }
  const hex =
    match[1].length === 3
      ? match[1]
          .split("")
          .map((digit) => `${digit}${digit}`)
          .join("")
      : match[1];
  return [0, 2, 4].map((index) =>
    Number.parseInt(hex.slice(index, index + 2), 16),
  ) as [number, number, number];
}

function relativeLuminance(value: string): number | null {
  const rgb = hexToRgb(value);
  if (!rgb) {
    return null;
  }
  const [red, green, blue] = rgb
    .map((channel) => channel / 255)
    .map((channel) =>
      channel <= 0.03928 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4,
    );
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}

function isDarkThemeColors(colors: ThemeColors): boolean {
  const luminance = relativeLuminance(colors.background);
  if (luminance !== null) {
    return luminance < 0.18;
  }
  return (
    colors.background.toLowerCase() === dusk.colors.background.toLowerCase()
  );
}

function mixHexColor(base: string, target: string, baseWeight: number): string {
  const baseRgb = hexToRgb(base);
  const targetRgb = hexToRgb(target);
  if (!baseRgb || !targetRgb) {
    return `color-mix(in srgb, ${base} ${Math.round(baseWeight * 100)}%, ${target})`;
  }

  const mixed = baseRgb.map((channel, index) =>
    Math.round(channel * baseWeight + targetRgb[index] * (1 - baseWeight)),
  );
  return `#${mixed.map((channel) => channel.toString(16).padStart(2, "0")).join("")}`;
}

export function getPrimaryActionColors(colors: ThemeColors): {
  foreground: string;
  hover: string;
  pressed: string;
} {
  const pressedWeight = isDarkThemeColors(colors) ? 0.84 : 0.76;
  return {
    foreground: colors.primaryForeground,
    hover: mixHexColor(colors.primary, "#000000", 0.88),
    pressed: mixHexColor(colors.primary, "#000000", pressedWeight),
  };
}

// Parse a JSON string into a ThemeDefinition, returning null if invalid.
export function parseTheme(json: string): ThemeDefinition | null {
  try {
    const parsed = JSON.parse(json);
    if (typeof parsed?.name === "string" && isThemeColors(parsed.colors)) {
      return canonicalizePersistedTheme(parsed as ThemeDefinition);
    }
  } catch {
    /* invalid JSON */
  }
  return null;
}

// Warm: the Claude Design default. Paper and Dusk mirror the exported
// `design-system/tokens.css` palettes while preserving the existing ThemeColors
// wire shape used by Settings and persisted config values.
const warm: ThemeDefinition = {
  name: "Warm",
  colors: {
    primary: "#9A5224",
    primaryForeground: "#FBF6E8",
    secondary: "#F1E3C4",
    secondaryForeground: "#6B4A2D",
    accent: "#E9D4BE",
    accentForeground: "#3B2618",
    background: "#FAF1DD",
    foreground: "#3B2618",
    muted: "#F1E3C4",
    mutedForeground: "#805936",
    card: "#FBF6E8",
    cardForeground: "#3B2618",
    border: "#E6D4B2",
    input: "#E6D4B2",
    ring: "#9A5224",
    destructive: "#B3402B",
    destructiveForeground: "#FFFFFF",
    sidebar: "#F4E6C8",
    sidebarForeground: "#3B2618",
    popover: "#FFFFFF",
    popoverForeground: "#3B2618",
    success: "#608554",
    successForeground: "#FFFFFF",
    warning: "#966800",
    warningForeground: "#3B2618",
    sidebarBorder: "#EDE0C3",
    sidebarAccent: "#F1E3C4",
    sidebarAccentForeground: "#3B2618",
  },
};

const paper: ThemeDefinition = {
  name: "Paper",
  colors: {
    primary: "#9A5224",
    primaryForeground: "#FFFAF0",
    secondary: "#F1EADB",
    secondaryForeground: "#5D4631",
    accent: "#ECDCC7",
    accentForeground: "#2B1F14",
    background: "#F9F5ED",
    foreground: "#2B1F14",
    muted: "#F1EADB",
    mutedForeground: "#7A614B",
    card: "#FFFFFF",
    cardForeground: "#2B1F14",
    border: "#E7DCC7",
    input: "#E7DCC7",
    ring: "#9A5224",
    destructive: "#B3402B",
    destructiveForeground: "#FFFFFF",
    sidebar: "#F1EADB",
    sidebarForeground: "#2B1F14",
    popover: "#FFFFFF",
    popoverForeground: "#2B1F14",
    success: "#557A48",
    successForeground: "#FFFFFF",
    warning: "#966800",
    warningForeground: "#2B1F14",
    sidebarBorder: "#EFE6D3",
    sidebarAccent: "#F1EADB",
    sidebarAccentForeground: "#2B1F14",
  },
};

const dusk: ThemeDefinition = {
  name: "Dusk",
  colors: {
    primary: "#D08B4A",
    primaryForeground: "#1F1812",
    secondary: "#2D2218",
    secondaryForeground: "#C9B495",
    accent: "#3A2515",
    accentForeground: "#F3E6CF",
    background: "#1F1812",
    foreground: "#F3E6CF",
    muted: "#2D2218",
    mutedForeground: "#A89173",
    card: "#261D15",
    cardForeground: "#F3E6CF",
    border: "#3A2C1F",
    input: "#3A2C1F",
    ring: "#D08B4A",
    destructive: "#D8624A",
    destructiveForeground: "#1F1812",
    sidebar: "#1A130D",
    sidebarForeground: "#F3E6CF",
    popover: "#2E231A",
    popoverForeground: "#F3E6CF",
    success: "#8AA978",
    successForeground: "#1F1812",
    warning: "#E0B657",
    warningForeground: "#F3E6CF",
    sidebarBorder: "#2B2017",
    sidebarAccent: "#2D2218",
    sidebarAccentForeground: "#F3E6CF",
  },
};

export const builtInThemes: ThemeDefinition[] = [warm, paper, dusk];

const LEGACY_BUILT_IN_COLOR_VALUES: Record<
  string,
  Partial<Record<keyof ThemeColors, readonly string[]>>
> = {
  Warm: {
    mutedForeground: ["#8E6A47"],
    warning: ["#B58517"],
  },
  Paper: {
    mutedForeground: ["#87705A"],
    warning: ["#A87A13"],
  },
  Dusk: {
    mutedForeground: ["#998468"],
    warningForeground: ["#1F1812"],
  },
};

const lightChartPalette = [
  "#1f6f8b",
  "#5f7f2a",
  "#9a5f00",
  "#b0443e",
  "#6d5aa7",
  "#0f766e",
] as const;

const duskChartPalette = [
  "#78a6d8",
  "#9fca72",
  "#f0b35a",
  "#e17767",
  "#b39ddb",
  "#6dd0c4",
] as const;

function colorsMatchCurrentOrLegacyBuiltIn(
  colors: ThemeColors,
  builtIn: ThemeDefinition,
): boolean {
  const legacyColors = LEGACY_BUILT_IN_COLOR_VALUES[builtIn.name] ?? {};
  return THEME_COLOR_KEYS.every((key) => {
    const value = colors[key].toLowerCase();
    if (value === builtIn.colors[key].toLowerCase()) {
      return true;
    }
    return (legacyColors[key] ?? []).some(
      (legacy) => value === legacy.toLowerCase(),
    );
  });
}

function canonicalizePersistedTheme(theme: ThemeDefinition): ThemeDefinition {
  const builtIn = builtInThemes.find(
    (candidate) => candidate.name === theme.name,
  );
  if (!builtIn) {
    return theme;
  }

  if (colorsMatch(theme.colors, builtIn.colors)) {
    return builtIn;
  }

  if (colorsMatchCurrentOrLegacyBuiltIn(theme.colors, builtIn)) {
    return builtIn;
  }

  return theme;
}

// Convert a camelCase key to a kebab-case CSS variable name.
// e.g. "primaryForeground" -> "--color-primary-foreground"
function toColorVar(key: string): string {
  const kebab = key.replace(/([A-Z])/g, "-$1").toLowerCase();
  return `--color-${kebab}`;
}

// Apply a set of theme colors to the document root as CSS custom properties.
export function applyTheme(colors: ThemeColors): void {
  const rootElement = document.documentElement;
  const root = rootElement.style;
  const isDark = isDarkThemeColors(colors);
  const info = isDark ? "#8AA3CF" : "#5C7AAB";
  const primaryAction = getPrimaryActionColors(colors);
  for (const [key, value] of Object.entries(colors)) {
    root.setProperty(toColorVar(key), value);
  }

  root.setProperty("--color-primary-hover", primaryAction.hover);
  root.setProperty("--color-primary-pressed", primaryAction.pressed);
  root.setProperty(
    "--color-hover",
    `color-mix(in srgb, ${colors.primary} 8%, transparent)`,
  );
  root.setProperty("--color-tint", colors.muted);
  root.setProperty("--color-elev", colors.popover);
  root.setProperty("--color-border-strong", colors.input);
  root.setProperty("--color-border-subtle", colors.sidebarBorder);
  root.setProperty(
    "--color-success-bg",
    `color-mix(in srgb, ${colors.success} 20%, transparent)`,
  );
  root.setProperty(
    "--color-warning-bg",
    `color-mix(in srgb, ${colors.warning} 22%, transparent)`,
  );
  root.setProperty("--color-info", info);
  root.setProperty(
    "--color-info-bg",
    `color-mix(in srgb, ${info} 20%, transparent)`,
  );

  root.setProperty("--ll-bg-canvas", colors.background);
  root.setProperty("--ll-bg-sidebar", colors.sidebar);
  root.setProperty("--ll-bg-card", colors.card);
  root.setProperty("--ll-bg-elev", colors.popover);
  root.setProperty(
    "--ll-bg-hover",
    `color-mix(in srgb, ${colors.primary} 8%, transparent)`,
  );
  root.setProperty("--ll-bg-tint", colors.muted);
  root.setProperty("--ll-fg-1", colors.foreground);
  root.setProperty("--ll-fg-2", colors.secondaryForeground);
  root.setProperty("--ll-fg-3", colors.mutedForeground);
  root.setProperty("--ll-fg-onaccent", colors.primaryForeground);
  root.setProperty("--ll-border", colors.border);
  root.setProperty("--ll-border-strong", colors.input);
  root.setProperty("--ll-border-subtle", colors.sidebarBorder);
  root.setProperty("--ll-accent", colors.primary);
  root.setProperty("--ll-accent-hover", primaryAction.hover);
  root.setProperty("--ll-accent-pressed", primaryAction.pressed);
  root.setProperty("--ll-accent-soft", colors.accent);
  root.setProperty("--ll-ok-500", colors.success);
  root.setProperty(
    "--ll-ok-bg",
    `color-mix(in srgb, ${colors.success} 20%, transparent)`,
  );
  root.setProperty("--ll-warn-500", colors.warning);
  root.setProperty(
    "--ll-warn-bg",
    `color-mix(in srgb, ${colors.warning} 22%, transparent)`,
  );
  root.setProperty("--ll-error-500", colors.destructive);
  root.setProperty(
    "--ll-error-bg",
    `color-mix(in srgb, ${colors.destructive} 18%, transparent)`,
  );
  root.setProperty("--ll-info-500", info);
  root.setProperty(
    "--ll-info-bg",
    `color-mix(in srgb, ${info} 20%, transparent)`,
  );
  const chartPalette = isDark ? duskChartPalette : lightChartPalette;
  chartPalette.forEach((color, index) => {
    root.setProperty(`--ll-chart-${index + 1}`, color);
  });
  root.setProperty("--ll-chart-danger", chartPalette[3]);
  root.setProperty("color-scheme", isDark ? "dark" : "light");
}

// Returns the default Claude Design warm theme.
export function getDefaultTheme(): ThemeDefinition {
  return warm;
}
