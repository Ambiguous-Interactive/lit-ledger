import { Redirect } from "expo-router";
import * as React from "react";

import { useMobileAuth } from "../src/auth/AuthProvider";
import SettingsScreen from "../src/settings/SettingsScreen";

export default function Settings(): React.JSX.Element | null {
  const { status } = useMobileAuth();
  // The settings screen reads the signed-in session, so a deep link that
  // lands here before sign-in returns to the entry screen instead.
  if (status !== "authenticated") {
    return <Redirect href="/" />;
  }
  return <SettingsScreen />;
}
