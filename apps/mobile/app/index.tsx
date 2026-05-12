import { apiPaths } from "@lit-ledger/api-client";
import type { LibraryRole } from "@lit-ledger/domain";
import * as React from "react";
import { StyleSheet, Text, View } from "react-native";

// Reference the generated API client + shared domain types so the workspace
// dependency wiring is exercised at typecheck time. These are placeholders
// for the real screens that will be built in Phase 2.
const SHELL_ROLE: LibraryRole = "reader";
const SHELL_PATHS: ReadonlyArray<string> = apiPaths;

export default function Home(): React.JSX.Element {
  return (
    <View style={styles.container}>
      <Text style={styles.title}>lit-ledger</Text>
      <Text style={styles.subtitle}>Mobile shell</Text>
      <Text style={styles.meta}>
        role: {SHELL_ROLE} | paths: {SHELL_PATHS.length}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
    padding: 24,
  },
  title: {
    fontSize: 28,
    fontWeight: "600",
  },
  subtitle: {
    fontSize: 16,
    marginTop: 8,
    opacity: 0.7,
  },
  meta: {
    fontSize: 12,
    marginTop: 16,
    opacity: 0.5,
  },
});
