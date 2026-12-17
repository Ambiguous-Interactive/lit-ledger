import { Redirect, useLocalSearchParams } from "expo-router";
import * as React from "react";
import { ActivityIndicator, StyleSheet, Text, View } from "react-native";

import { useMobileAuth } from "../../src/auth/AuthProvider";
import BookDetailScreen from "../../src/book/BookDetailScreen";
import { useTheme } from "../../src/theme/ThemeProvider";
import type { Theme } from "../../src/theme/tokens";

/**
 * One book's detail route. Like the catalog, the screen reads the signed-in
 * session, so a deep link that lands here before sign-in returns to the
 * entry screen — but only once the saved session is confirmed absent: while
 * it is still loading, a loading state keeps the book id intact.
 */
export default function BookDetail(): React.JSX.Element | null {
  const { status } = useMobileAuth();
  const theme = useTheme();
  const styles = React.useMemo(() => createStyles(theme), [theme]);
  const params = useLocalSearchParams<{ id?: string | string[] }>();
  const rawId = Array.isArray(params.id) ? params.id[0] : params.id;
  const bookId = Number(rawId);

  if (status === "loading") {
    return (
      <View style={styles.centered}>
        <ActivityIndicator size="large" color={theme.colors.accent} />
        <Text style={styles.loadingText}>Loading session</Text>
      </View>
    );
  }
  if (status !== "authenticated") {
    return <Redirect href="/" />;
  }
  if (!Number.isInteger(bookId) || bookId < 1) {
    return <Redirect href="/catalog" />;
  }
  return <BookDetailScreen bookId={bookId} />;
}

function createStyles(theme: Theme) {
  const { colors, typography } = theme;
  return StyleSheet.create({
    centered: {
      flex: 1,
      alignItems: "center",
      justifyContent: "center",
      gap: 12,
      backgroundColor: colors.bgCanvas,
    },
    loadingText: {
      ...typography.body,
      color: colors.fg2,
    },
  });
}
