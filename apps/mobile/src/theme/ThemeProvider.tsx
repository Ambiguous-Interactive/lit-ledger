import * as React from "react";
import { useColorScheme } from "react-native";

import {
  DENSITY_NAMES,
  THEME_NAMES,
  buildTheme,
  defaultThemeForColorScheme,
} from "./tokens";
import type { DensityName, Theme, ThemeName } from "./tokens";

const ThemeContext = React.createContext<Theme | null>(null);

export interface ThemeProviderProps {
  children: React.ReactNode;
  /** Force a specific theme; defaults to following the system color scheme. */
  theme?: ThemeName;
  /** Force a specific density; defaults to comfortable. */
  density?: DensityName;
}

function isThemeName(value: ThemeName | undefined): value is ThemeName {
  return value !== undefined && THEME_NAMES.includes(value);
}

function isDensityName(value: DensityName | undefined): value is DensityName {
  return value !== undefined && DENSITY_NAMES.includes(value);
}

/**
 * ThemeProvider resolves the active theme from explicit props or the system
 * color scheme and exposes it to descendants via {@link useTheme}.
 */
export function ThemeProvider({
  children,
  theme,
  density,
}: ThemeProviderProps): React.JSX.Element {
  const systemColorScheme = useColorScheme();
  const resolved = React.useMemo(() => {
    const themeName = isThemeName(theme)
      ? theme
      : defaultThemeForColorScheme(systemColorScheme);
    const densityName = isDensityName(density) ? density : "comfortable";
    return buildTheme(themeName, densityName);
  }, [theme, density, systemColorScheme]);

  return (
    <ThemeContext.Provider value={resolved}>{children}</ThemeContext.Provider>
  );
}

/**
 * useTheme returns the active {@link Theme}. It throws when used outside a
 * {@link ThemeProvider} so missing providers fail loudly during development.
 */
export function useTheme(): Theme {
  const theme = React.useContext(ThemeContext);
  if (!theme) {
    throw new Error("useTheme must be used within a ThemeProvider");
  }
  return theme;
}
