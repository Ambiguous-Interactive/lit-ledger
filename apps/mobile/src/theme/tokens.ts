// Mobile design tokens for lit-ledger.
//
// The canonical source of truth for the warm/paper/dusk palette, radius scale,
// density spacing, typography intent, and motion durations is the web token
// bridge in `web/src/index.css`. This module mirrors those values so Expo
// screens share the same semantic design system instead of re-creating web
// styles by hand. `theme-parity.test.ts` fails if the two ever drift.
//
// React Native cannot consume CSS custom properties, so the values are
// transcribed here as plain strings/numbers and resolved into a `Theme` object
// via `buildTheme`.

export type ThemeName = "warm" | "paper" | "dusk" | "dispatch";

export type DensityName = "compact" | "comfortable" | "spacious";

export type ColorSchemeName = "light" | "dark";

/** Semantic color tokens mirroring the web `--ll-*` custom properties. */
export interface ThemeColors {
  bgCanvas: string;
  bgSidebar: string;
  bgCard: string;
  bgElev: string;
  bgHover: string;
  bgTint: string;
  fg1: string;
  fg2: string;
  fg3: string;
  fg4: string;
  fgOnAccent: string;
  border: string;
  borderStrong: string;
  borderSubtle: string;
  accent: string;
  accentHover: string;
  accentPressed: string;
  accentSoft: string;
  ok500: string;
  okBg: string;
  warn500: string;
  warnBg: string;
  error500: string;
  errorBg: string;
  info500: string;
  infoBg: string;
}

/** Corner radius scale mirroring the web `--ll-r-*` tokens. */
export interface Radii {
  xs: number;
  sm: number;
  md: number;
  lg: number;
  xl: number;
  pill: number;
}

/** Density-driven spacing mirroring the web `--ll-row-h`/`--ll-pad-*` tokens. */
export interface DensitySpacing {
  rowHeight: number;
  cardPadding: number;
  cellPaddingVertical: number;
  cellPaddingHorizontal: number;
}

/** Primary font family names mirroring the first family of each web stack. */
export interface FontFamilies {
  sans: string;
  serif: string;
  mono: string;
}

/** Motion durations in milliseconds mirroring the web `--dur-*` tokens. */
export interface Motion {
  fast: number;
  base: number;
  slow: number;
}

/**
 * A React-Native-shaped shadow. The web token bridge layers two CSS box-shadows
 * per level over a warm `rgb(74, 48, 24)` tint; RN cannot express layered
 * shadows, so each level is approximated with a single shadow plus an Android
 * `elevation`. The tint is preserved so cards read as the same warm material.
 */
export interface Shadow {
  shadowColor: string;
  shadowOffset: { width: number; height: number };
  shadowOpacity: number;
  shadowRadius: number;
  elevation: number;
}

/** Elevation scale mirroring the web `--ll-shadow-*` tokens. */
export interface Elevation {
  sm: Shadow;
  md: Shadow;
  lg: Shadow;
}

export type FontWeight = "400" | "500" | "600" | "700";

/** A single text style: size, line height, weight, and font role. */
export interface TextStyle {
  fontSize: number;
  lineHeight: number;
  fontWeight: FontWeight;
  fontFamily: string;
  letterSpacing?: number;
  textTransform?: "uppercase";
}

/** Semantic text roles for mobile screens, built from the shared families. */
export interface Typography {
  eyebrow: TextStyle;
  title: TextStyle;
  heading: TextStyle;
  body: TextStyle;
  label: TextStyle;
  caption: TextStyle;
  mono: TextStyle;
}

/** A fully-resolved theme handed to mobile screens. */
export interface Theme {
  name: ThemeName;
  density: DensityName;
  colorScheme: ColorSchemeName;
  colors: ThemeColors;
  radii: Radii;
  spacing: DensitySpacing;
  fonts: FontFamilies;
  motion: Motion;
  elevation: Elevation;
  typography: Typography;
}

export const THEME_NAMES: readonly ThemeName[] = [
  "warm",
  "paper",
  "dusk",
  "dispatch",
];

export const DENSITY_NAMES: readonly DensityName[] = [
  "compact",
  "comfortable",
  "spacious",
];

const themeColors: Record<ThemeName, ThemeColors> = {
  warm: {
    bgCanvas: "#faf1dd",
    bgSidebar: "#f4e6c8",
    bgCard: "#fbf6e8",
    bgElev: "#ffffff",
    bgHover: "rgba(154, 82, 36, 0.08)",
    bgTint: "#f1e3c4",
    fg1: "#3b2618",
    fg2: "#6b4a2d",
    fg3: "#805936",
    fg4: "#b39676",
    fgOnAccent: "#fbf6e8",
    border: "#e6d4b2",
    borderStrong: "#d4be93",
    borderSubtle: "#ede0c3",
    accent: "#9a5224",
    accentHover: "#864618",
    accentPressed: "#6e380f",
    accentSoft: "#e9d4be",
    ok500: "#608554",
    okBg: "#d8e3cc",
    warn500: "#966800",
    warnBg: "#f0dca8",
    error500: "#b3402b",
    errorBg: "#f0d2c6",
    info500: "#5c7aab",
    infoBg: "#d4dcea",
  },
  paper: {
    bgCanvas: "#f9f5ed",
    bgSidebar: "#f1eadb",
    bgCard: "#ffffff",
    bgElev: "#ffffff",
    bgHover: "rgba(106, 64, 30, 0.06)",
    bgTint: "#f1eadb",
    fg1: "#2b1f14",
    fg2: "#5d4631",
    fg3: "#7a614b",
    fg4: "#b5a18a",
    fgOnAccent: "#fffaf0",
    border: "#e7dcc7",
    borderStrong: "#cdbb9a",
    borderSubtle: "#efe6d3",
    accent: "#9a5224",
    accentHover: "#864618",
    accentPressed: "#6e380f",
    accentSoft: "#ecdcc7",
    ok500: "#557a48",
    okBg: "#dde7d2",
    warn500: "#966800",
    warnBg: "#f3e0aa",
    error500: "#b3402b",
    errorBg: "#f5d8ca",
    info500: "#4f6e9f",
    infoBg: "#d8dfed",
  },
  dusk: {
    bgCanvas: "#1f1812",
    bgSidebar: "#1a130d",
    bgCard: "#261d15",
    bgElev: "#2e231a",
    bgHover: "rgba(231, 184, 132, 0.06)",
    bgTint: "#2d2218",
    fg1: "#f3e6cf",
    fg2: "#c9b495",
    fg3: "#a89173",
    fg4: "#6c5a44",
    fgOnAccent: "#1f1812",
    border: "#3a2c1f",
    borderStrong: "#4d3a2a",
    borderSubtle: "#2b2017",
    accent: "#c4742f",
    accentHover: "#cb8548",
    accentPressed: "#d09059",
    accentSoft: "#3a2515",
    ok500: "#8aa978",
    okBg: "rgba(138, 169, 120, 0.16)",
    warn500: "#e0b657",
    warnBg: "rgba(224, 182, 87, 0.16)",
    error500: "#d8624a",
    errorBg: "rgba(216, 98, 74, 0.16)",
    info500: "#8aa3cf",
    infoBg: "rgba(138, 163, 207, 0.16)",
  },
  dispatch: {
    bgCanvas: "#131312",
    bgSidebar: "#0a0a09",
    bgCard: "#1c1c1b",
    bgElev: "#1c1c1b",
    bgHover: "rgba(255, 255, 255, 0.04)",
    bgTint: "#1c1c1b",
    fg1: "#ffffff",
    fg2: "#b8b8b3",
    fg3: "#8a8a85",
    fg4: "#5e5e5a",
    fgOnAccent: "#131312",
    border: "#3a3a37",
    borderStrong: "#8a8a85",
    borderSubtle: "#282826",
    accent: "#ff4023",
    accentHover: "#ff573d",
    accentPressed: "#ff664f",
    accentSoft: "rgba(255, 64, 35, 0.12)",
    ok500: "#25c277",
    okBg: "rgba(37, 194, 119, 0.12)",
    warn500: "#f5b13c",
    warnBg: "rgba(245, 177, 60, 0.12)",
    error500: "#ff4023",
    errorBg: "rgba(255, 64, 35, 0.1)",
    info500: "#5b8def",
    infoBg: "rgba(91, 141, 239, 0.12)",
  },
};

const colorSchemeByTheme: Record<ThemeName, ColorSchemeName> = {
  warm: "light",
  paper: "light",
  dusk: "dark",
  dispatch: "dark",
};

// warm/paper/dusk share the standard radius scale from web :root; dispatch uses
// the tighter operational scale from web [data-theme="dispatch"].
const standardRadii: Radii = {
  xs: 4,
  sm: 6,
  md: 10,
  lg: 14,
  xl: 20,
  pill: 999,
};

const dispatchRadii: Radii = {
  xs: 3,
  sm: 4,
  md: 6,
  lg: 8,
  xl: 12,
  pill: 999,
};

const radiiByTheme: Record<ThemeName, Radii> = {
  warm: standardRadii,
  paper: standardRadii,
  dusk: standardRadii,
  dispatch: dispatchRadii,
};

// Density mirrors the web bridge, with ONE intentional divergence: web compact
// row height is 42px, but mobile pins it at the 44px WCAG touch-target floor
// (compact rows are interactive on touch). theme-parity.test.ts encodes this
// exception; every other spacing value matches web exactly.
const COMPACT_TOUCH_FLOOR_ROW_HEIGHT = 44;

const densitySpacing: Record<DensityName, DensitySpacing> = {
  compact: {
    rowHeight: COMPACT_TOUCH_FLOOR_ROW_HEIGHT,
    cardPadding: 16,
    cellPaddingVertical: 8,
    cellPaddingHorizontal: 14,
  },
  comfortable: {
    rowHeight: 52,
    cardPadding: 22,
    cellPaddingVertical: 12,
    cellPaddingHorizontal: 16,
  },
  spacious: {
    rowHeight: 64,
    cardPadding: 30,
    cellPaddingVertical: 16,
    cellPaddingHorizontal: 20,
  },
};

// warm/paper/dusk share the serif/sans/mono stacks; dispatch uses Geist.
const standardFonts: FontFamilies = {
  sans: "Plus Jakarta Sans",
  serif: "Newsreader",
  mono: "JetBrains Mono",
};

const dispatchFonts: FontFamilies = {
  sans: "Geist",
  serif: "Geist",
  mono: "Geist Mono",
};

const fontsByTheme: Record<ThemeName, FontFamilies> = {
  warm: standardFonts,
  paper: standardFonts,
  dusk: standardFonts,
  dispatch: dispatchFonts,
};

const motion: Motion = {
  fast: 120,
  base: 180,
  slow: 320,
};

// Warm shadow tint shared by every web `--ll-shadow-*` token: rgb(74, 48, 24).
const shadowTint = "#4a3018";

const elevation: Elevation = {
  sm: {
    shadowColor: shadowTint,
    shadowOffset: { width: 0, height: 1 },
    shadowOpacity: 0.09,
    shadowRadius: 2,
    elevation: 1,
  },
  md: {
    shadowColor: shadowTint,
    shadowOffset: { width: 0, height: 4 },
    shadowOpacity: 0.12,
    shadowRadius: 16,
    elevation: 4,
  },
  lg: {
    shadowColor: shadowTint,
    shadowOffset: { width: 0, height: 16 },
    shadowOpacity: 0.2,
    shadowRadius: 40,
    elevation: 12,
  },
};

function cloneElevation(): Elevation {
  return {
    sm: { ...elevation.sm, shadowOffset: { ...elevation.sm.shadowOffset } },
    md: { ...elevation.md, shadowOffset: { ...elevation.md.shadowOffset } },
    lg: { ...elevation.lg, shadowOffset: { ...elevation.lg.shadowOffset } },
  };
}

function buildTypography(fonts: FontFamilies): Typography {
  return {
    eyebrow: {
      fontSize: 11,
      lineHeight: 16,
      fontWeight: "700",
      fontFamily: fonts.sans,
      letterSpacing: 1,
      textTransform: "uppercase",
    },
    title: {
      fontSize: 28,
      lineHeight: 34,
      fontWeight: "700",
      fontFamily: fonts.serif,
    },
    heading: {
      fontSize: 20,
      lineHeight: 26,
      fontWeight: "700",
      fontFamily: fonts.sans,
    },
    body: {
      fontSize: 16,
      lineHeight: 24,
      fontWeight: "400",
      fontFamily: fonts.sans,
    },
    label: {
      fontSize: 14,
      lineHeight: 20,
      fontWeight: "600",
      fontFamily: fonts.sans,
    },
    caption: {
      fontSize: 13,
      lineHeight: 18,
      fontWeight: "400",
      fontFamily: fonts.sans,
    },
    mono: {
      fontSize: 13,
      lineHeight: 18,
      fontWeight: "400",
      fontFamily: fonts.mono,
    },
  };
}

/**
 * buildTheme resolves a theme name and density into a fully-populated Theme.
 * Color, spacing, and typography objects are freshly cloned per call so callers
 * can never mutate the shared token tables.
 */
export function buildTheme(name: ThemeName, density: DensityName): Theme {
  const fonts = fontsByTheme[name];
  return {
    name,
    density,
    colorScheme: colorSchemeByTheme[name],
    colors: { ...themeColors[name] },
    radii: { ...radiiByTheme[name] },
    spacing: { ...densitySpacing[density] },
    fonts: { ...fonts },
    motion: { ...motion },
    elevation: cloneElevation(),
    typography: buildTypography(fonts),
  };
}

/**
 * defaultThemeForColorScheme maps the device/system color scheme to the default
 * theme, mirroring the web default of warm in light mode and dusk in dark mode.
 * Accepts a broad input so it composes with React Native's `useColorScheme`
 * (which can also yield `"unspecified"`); anything other than `"dark"` resolves
 * to the warm light default.
 */
export function defaultThemeForColorScheme(
  scheme: string | null | undefined,
): ThemeName {
  return scheme === "dark" ? "dusk" : "warm";
}
