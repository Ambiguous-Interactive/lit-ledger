import type { ThemeColors, ThemeDefinition } from "./types";

// Parse a JSON string into a ThemeDefinition, returning null if invalid.
export function parseTheme(json: string): ThemeDefinition | null {
  try {
    const parsed = JSON.parse(json);
    if (typeof parsed?.name === "string" && parsed?.colors) {
      return parsed as ThemeDefinition;
    }
  } catch {
    /* invalid JSON */
  }
  return null;
}

// Autumn: warm oranges/tans/cream — matches the CSS @theme defaults in index.css
const autumn: ThemeDefinition = {
  name: "Autumn",
  colors: {
    primary: "#A04F11",
    primaryForeground: "#FFF8DC",
    secondary: "#CD853F",
    secondaryForeground: "#3E2723",
    accent: "#DEB887",
    accentForeground: "#3E2723",
    background: "#FFF8DC",
    foreground: "#3E2723",
    muted: "#F5DEB3",
    mutedForeground: "#6D4C41",
    card: "#FFFFFF",
    cardForeground: "#3E2723",
    border: "#D2B48C",
    input: "#D2B48C",
    ring: "#A04F11",
    destructive: "#DC2626",
    destructiveForeground: "#FFFFFF",
    sidebar: "#FAEBD7",
    sidebarForeground: "#3E2723",
    popover: "#FFFFFF",
    popoverForeground: "#3E2723",
    success: "#16A34A",
    successForeground: "#FFFFFF",
    warning: "#D97706",
    warningForeground: "#FFFFFF",
    sidebarBorder: "#D2B48C",
    sidebarAccent: "#F5DEB3",
    sidebarAccentForeground: "#3E2723",
  },
};

// Ocean: blues/teals/white
const ocean: ThemeDefinition = {
  name: "Ocean",
  colors: {
    primary: "#0077B6",
    primaryForeground: "#FFFFFF",
    secondary: "#00B4D8",
    secondaryForeground: "#023047",
    accent: "#90E0EF",
    accentForeground: "#023047",
    background: "#F0F8FF",
    foreground: "#023047",
    muted: "#CAF0F8",
    mutedForeground: "#4A6D7C",
    card: "#FFFFFF",
    cardForeground: "#023047",
    border: "#ADE8F4",
    input: "#ADE8F4",
    ring: "#0077B6",
    destructive: "#DC2626",
    destructiveForeground: "#FFFFFF",
    sidebar: "#E0F2FE",
    sidebarForeground: "#023047",
    popover: "#FFFFFF",
    popoverForeground: "#0C4A6E",
    success: "#16A34A",
    successForeground: "#FFFFFF",
    warning: "#D97706",
    warningForeground: "#FFFFFF",
    sidebarBorder: "#7DD3FC",
    sidebarAccent: "#BAE6FD",
    sidebarAccentForeground: "#0C4A6E",
  },
};

// Forest: greens/earthy tones
const forest: ThemeDefinition = {
  name: "Forest",
  colors: {
    primary: "#2D6A4F",
    primaryForeground: "#FFFFFF",
    secondary: "#52B788",
    secondaryForeground: "#1B4332",
    accent: "#95D5B2",
    accentForeground: "#1B4332",
    background: "#F5FFF5",
    foreground: "#1B4332",
    muted: "#D8F3DC",
    mutedForeground: "#40916C",
    card: "#FFFFFF",
    cardForeground: "#1B4332",
    border: "#B7E4C7",
    input: "#B7E4C7",
    ring: "#2D6A4F",
    destructive: "#DC2626",
    destructiveForeground: "#FFFFFF",
    sidebar: "#E8F5E9",
    sidebarForeground: "#1B4332",
    popover: "#FFFFFF",
    popoverForeground: "#1A2E1A",
    success: "#16A34A",
    successForeground: "#FFFFFF",
    warning: "#D97706",
    warningForeground: "#FFFFFF",
    sidebarBorder: "#86EFAC",
    sidebarAccent: "#DCFCE7",
    sidebarAccentForeground: "#1A2E1A",
  },
};

// Midnight: dark theme with indigo/slate
const midnight: ThemeDefinition = {
  name: "Midnight",
  colors: {
    primary: "#818CF8",
    primaryForeground: "#FFFFFF",
    secondary: "#6366F1",
    secondaryForeground: "#E0E7FF",
    accent: "#4F46E5",
    accentForeground: "#E0E7FF",
    background: "#0F172A",
    foreground: "#E2E8F0",
    muted: "#1E293B",
    mutedForeground: "#94A3B8",
    card: "#1E293B",
    cardForeground: "#E2E8F0",
    border: "#334155",
    input: "#334155",
    ring: "#818CF8",
    destructive: "#EF4444",
    destructiveForeground: "#FFFFFF",
    sidebar: "#1E293B",
    sidebarForeground: "#E2E8F0",
    popover: "#1E293B",
    popoverForeground: "#E2E8F0",
    success: "#22C55E",
    successForeground: "#FFFFFF",
    warning: "#F59E0B",
    warningForeground: "#FFFFFF",
    sidebarBorder: "#334155",
    sidebarAccent: "#334155",
    sidebarAccentForeground: "#E2E8F0",
  },
};

export const builtInThemes: ThemeDefinition[] = [
  autumn,
  ocean,
  forest,
  midnight,
];

// Convert a camelCase key to a kebab-case CSS variable name.
// e.g. "primaryForeground" -> "--color-primary-foreground"
function toColorVar(key: string): string {
  const kebab = key.replace(/([A-Z])/g, "-$1").toLowerCase();
  return `--color-${kebab}`;
}

// Apply a set of theme colors to the document root as CSS custom properties.
export function applyTheme(colors: ThemeColors): void {
  const root = document.documentElement.style;
  for (const [key, value] of Object.entries(colors)) {
    root.setProperty(toColorVar(key), value);
  }
}

// Returns the default (Autumn) theme.
export function getDefaultTheme(): ThemeDefinition {
  return autumn;
}
