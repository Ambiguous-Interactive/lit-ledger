import { Stack } from "expo-router";
import * as React from "react";

import { MobileAuthProvider } from "../src/auth/AuthProvider";
import { ThemeProvider } from "../src/theme/ThemeProvider";

export default function RootLayout(): React.JSX.Element {
  return (
    <ThemeProvider>
      <MobileAuthProvider>
        <Stack
          screenOptions={{
            headerShown: false,
          }}
        />
      </MobileAuthProvider>
    </ThemeProvider>
  );
}
