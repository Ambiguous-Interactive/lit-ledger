import { Stack } from "expo-router";
import * as React from "react";

import { MobileAuthProvider } from "../src/auth/AuthProvider";
import { MobileQueryProvider } from "../src/data/MobileQueryProvider";
import { ThemeProvider } from "../src/theme/ThemeProvider";

export default function RootLayout(): React.JSX.Element {
  return (
    <ThemeProvider>
      <MobileAuthProvider>
        <MobileQueryProvider>
          <Stack
            screenOptions={{
              headerShown: false,
            }}
          />
        </MobileQueryProvider>
      </MobileAuthProvider>
    </ThemeProvider>
  );
}
