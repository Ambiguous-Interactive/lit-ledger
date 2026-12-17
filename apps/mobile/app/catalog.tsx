import { Redirect } from "expo-router";
import * as React from "react";

import { useMobileAuth } from "../src/auth/AuthProvider";
import CatalogScreen from "../src/catalog/CatalogScreen";

export default function Catalog(): React.JSX.Element | null {
  const { status } = useMobileAuth();
  // The catalog reads the signed-in session, so a deep link that lands here
  // before sign-in returns to the entry screen instead.
  if (status !== "authenticated") {
    return <Redirect href="/" />;
  }
  return <CatalogScreen />;
}
