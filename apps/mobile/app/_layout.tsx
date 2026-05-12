import { Stack } from "expo-router";
import * as React from "react";

export default function RootLayout(): React.JSX.Element {
  return (
    <Stack
      screenOptions={{
        headerShown: false,
      }}
    />
  );
}
