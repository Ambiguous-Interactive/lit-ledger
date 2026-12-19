import { Redirect } from "expo-router";
import * as React from "react";

import { useMobileAuth } from "../src/auth/AuthProvider";
import SettingsScreen from "../src/settings/SettingsScreen";

export default function Settings(): React.JSX.Element | null {
  const { status } = useMobileAuth();
  // A cold-start deep link lands while the saved session is still being
  // validated: hold instead of redirecting, so a valid session is not
  // bounced to sign-in.
  if (status === "loading") {
    return null;
  }
  // The settings screen reads the signed-in session, so a link that lands
  // here without one returns to the entry screen instead.
  if (status !== "authenticated") {
    return <Redirect href="/" />;
  }
  return <SettingsScreen />;
}
