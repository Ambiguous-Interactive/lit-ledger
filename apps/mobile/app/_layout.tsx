import { Stack } from "expo-router";
import * as React from "react";

import { MobileAuthProvider } from "../src/auth/AuthProvider";

export default function RootLayout(): React.JSX.Element {
  return (
    <MobileAuthProvider>
      <Stack
        screenOptions={{
          headerShown: false,
        }}
      />
    </MobileAuthProvider>
  );
}
