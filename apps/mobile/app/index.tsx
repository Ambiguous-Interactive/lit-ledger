import * as React from "react";
import * as WebBrowser from "expo-web-browser";
import { Redirect } from "expo-router";
import {
  ActivityIndicator,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from "react-native";

import { useMobileAuth } from "../src/auth/AuthProvider";
import { useRememberedServers } from "../src/auth/useRememberedServers";
import { useTheme } from "../src/theme/ThemeProvider";
import type { Theme } from "../src/theme/tokens";

export default function Home(): React.JSX.Element {
  const theme = useTheme();
  const styles = React.useMemo(() => createStyles(theme), [theme]);
  const {
    status,
    serverBaseUrl,
    error: authError,
    beginOidcSignIn,
    completeOidcSignIn,
    clearError,
  } = useMobileAuth();
  const rememberedServers = useRememberedServers();
  const [serverUrl, setServerUrl] = React.useState(serverBaseUrl ?? "");
  const [submitting, setSubmitting] = React.useState(false);
  const [formError, setFormError] = React.useState<string | null>(null);

  React.useEffect(() => {
    if (serverBaseUrl) {
      setServerUrl(serverBaseUrl);
    }
  }, [serverBaseUrl]);

  React.useEffect(() => {
    // A returning user switches servers by picking a saved one; the field
    // only seeds while it is empty, never over what is being typed.
    setServerUrl((current) =>
      current === "" && rememberedServers.length > 0
        ? rememberedServers[0]
        : current,
    );
  }, [rememberedServers]);

  const onSignIn = async () => {
    setSubmitting(true);
    setFormError(null);
    clearError();
    try {
      const { authorizationUrl, redirectUri } =
        await beginOidcSignIn(serverUrl);
      const result = await WebBrowser.openAuthSessionAsync(
        authorizationUrl,
        redirectUri,
      );
      // On Android a dismissal can come before the redirect, which the
      // /auth/callback route then completes. The handoff stays for it.
      if (result.type !== "success") {
        return;
      }
      const callback = new URL(result.url);
      const code = callback.searchParams.get("code");
      const callbackState = callback.searchParams.get("state");
      if (!code || !callbackState) {
        throw new Error(
          "The sign-in callback is missing required information.",
        );
      }
      await completeOidcSignIn(code, callbackState);
    } catch (caught) {
      setFormError(errorMessage(caught));
    } finally {
      setSubmitting(false);
    }
  };

  if (status === "loading") {
    return (
      <View style={styles.centered}>
        <ActivityIndicator size="large" color={theme.colors.accent} />
        <Text style={styles.loadingText}>Loading session</Text>
      </View>
    );
  }

  if (status === "authenticated") {
    return <Redirect href="/catalog" />;
  }

  return (
    <KeyboardAvoidingView
      behavior={Platform.OS === "ios" ? "padding" : undefined}
      style={styles.flex}
    >
      <ScrollView
        contentContainerStyle={styles.container}
        keyboardShouldPersistTaps="handled"
      >
        <View style={styles.header}>
          <Text style={styles.eyebrow}>lit-ledger</Text>
          <Text style={styles.title}>Connect your library</Text>
          <Text style={styles.subtitle}>
            Enter the server you control, then continue with OIDC sign-in.
          </Text>
        </View>

        <View style={styles.fieldGroup}>
          <Text style={styles.label}>Server URL</Text>
          <TextInput
            autoCapitalize="none"
            autoCorrect={false}
            inputMode="url"
            keyboardType="url"
            onChangeText={setServerUrl}
            placeholder="https://library.example.com"
            placeholderTextColor={theme.colors.fg3}
            style={styles.input}
            testID="server-url"
            value={serverUrl}
            editable={!submitting}
          />
          {rememberedServers.length > 0 ? (
            <View style={styles.savedServers}>
              <Text style={styles.label}>Saved servers</Text>
              <View style={styles.savedServerRow}>
                {rememberedServers.map((url, index) => (
                  <Pressable
                    accessibilityLabel={`Use saved server ${url}`}
                    accessibilityRole="button"
                    key={url}
                    onPress={() => {
                      setServerUrl(url);
                    }}
                    style={({ pressed }) => [
                      styles.savedServerChip,
                      pressed ? styles.pressedButton : null,
                      url === serverUrl ? styles.savedServerChipActive : null,
                    ]}
                    testID={`saved-server-${String(index)}`}
                  >
                    <Text
                      style={[
                        styles.savedServerChipText,
                        url === serverUrl
                          ? styles.savedServerChipTextActive
                          : null,
                      ]}
                    >
                      {url}
                    </Text>
                  </Pressable>
                ))}
              </View>
            </View>
          ) : null}
        </View>

        <StatusMessage styles={styles} message={formError ?? authError} />

        <Pressable
          accessibilityRole="button"
          onPress={onSignIn}
          disabled={submitting}
          style={({ pressed }) => [
            styles.primaryButton,
            pressed && !submitting ? styles.pressedButton : null,
            submitting ? styles.disabledButton : null,
          ]}
        >
          <Text style={styles.primaryButtonText}>
            {submitting ? "Opening sign-in..." : "Continue with OIDC"}
          </Text>
        </Pressable>
      </ScrollView>
    </KeyboardAvoidingView>
  );
}

function StatusMessage({
  message,
  styles,
}: {
  message: string | null;
  styles: ReturnType<typeof createStyles>;
}): React.JSX.Element | null {
  if (!message) {
    return null;
  }
  return (
    <Text accessibilityRole="alert" style={styles.errorText}>
      {message}
    </Text>
  );
}

function errorMessage(error: unknown): string {
  if (error instanceof Error && error.message) {
    return error.message;
  }
  return "Something went wrong. Please try again.";
}

function createStyles(theme: Theme) {
  const { colors, radii, typography } = theme;
  return StyleSheet.create({
    flex: {
      flex: 1,
      backgroundColor: colors.bgCanvas,
    },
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
    container: {
      flexGrow: 1,
      justifyContent: "center",
      paddingHorizontal: 24,
      paddingVertical: 48,
      backgroundColor: colors.bgCanvas,
    },
    header: {
      gap: 8,
      marginBottom: 28,
    },
    eyebrow: {
      ...typography.eyebrow,
      color: colors.accent,
    },
    title: {
      ...typography.title,
      color: colors.fg1,
    },
    subtitle: {
      ...typography.body,
      color: colors.fg3,
    },
    fieldGroup: {
      gap: 8,
    },
    label: {
      ...typography.label,
      color: colors.fg2,
    },
    input: {
      minHeight: 52,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.md,
      paddingHorizontal: 14,
      paddingVertical: 12,
      color: colors.fg1,
      backgroundColor: colors.bgElev,
      fontSize: typography.body.fontSize,
      fontFamily: theme.fonts.sans,
    },
    errorText: {
      ...typography.caption,
      color: colors.error500,
      marginTop: 16,
    },
    savedServers: {
      marginTop: 12,
      gap: 8,
    },
    savedServerRow: {
      flexDirection: "row",
      flexWrap: "wrap",
      gap: 8,
    },
    savedServerChip: {
      borderRadius: radii.pill,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.bgElev,
      paddingHorizontal: 12,
      paddingVertical: 8,
    },
    savedServerChipActive: {
      borderColor: colors.accent,
    },
    savedServerChipText: {
      ...typography.caption,
      color: colors.fg2,
    },
    savedServerChipTextActive: {
      color: colors.accent,
    },
    primaryButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 52,
      borderRadius: radii.md,
      marginTop: 20,
      backgroundColor: colors.accent,
    },
    primaryButtonText: {
      ...typography.label,
      fontSize: 16,
      color: colors.fgOnAccent,
    },
    pressedButton: {
      opacity: 0.82,
    },
    disabledButton: {
      opacity: 0.6,
    },
  });
}
