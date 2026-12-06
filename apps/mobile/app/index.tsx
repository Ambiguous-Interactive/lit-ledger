import * as React from "react";
import * as WebBrowser from "expo-web-browser";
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
import { useCurrentPrincipal } from "../src/data/principal";
import { useTheme } from "../src/theme/ThemeProvider";
import type { Theme } from "../src/theme/tokens";

export default function Home(): React.JSX.Element {
  const theme = useTheme();
  const styles = React.useMemo(() => createStyles(theme), [theme]);
  const {
    status,
    principal,
    serverBaseUrl,
    error: authError,
    beginOidcSignIn,
    completeOidcSignIn,
    logout,
    clearError,
  } = useMobileAuth();
  const [serverUrl, setServerUrl] = React.useState(serverBaseUrl ?? "");
  const [submitting, setSubmitting] = React.useState(false);
  const [formError, setFormError] = React.useState<string | null>(null);

  React.useEffect(() => {
    if (serverBaseUrl) {
      setServerUrl(serverBaseUrl);
    }
  }, [serverBaseUrl]);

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

  const onLogout = async () => {
    setSubmitting(true);
    setFormError(null);
    clearError();
    try {
      await logout();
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

  if (status === "authenticated" && principal) {
    return (
      <ScrollView
        contentContainerStyle={styles.container}
        keyboardShouldPersistTaps="handled"
      >
        <View style={styles.header}>
          <Text style={styles.eyebrow}>lit-ledger</Text>
          <Text style={styles.title}>Library access</Text>
        </View>

        <PrincipalPanel styles={styles} serverBaseUrl={serverBaseUrl} />

        <StatusMessage styles={styles} message={authError ?? formError} />

        <Pressable
          accessibilityRole="button"
          onPress={onLogout}
          disabled={submitting}
          style={({ pressed }) => [
            styles.secondaryButton,
            pressed && !submitting ? styles.pressedButton : null,
            submitting ? styles.disabledButton : null,
          ]}
        >
          <Text style={styles.secondaryButtonText}>
            {submitting ? "Signing out..." : "Sign out"}
          </Text>
        </Pressable>
      </ScrollView>
    );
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

function PrincipalPanel({
  serverBaseUrl,
  styles,
}: {
  serverBaseUrl: string | null;
  styles: ReturnType<typeof createStyles>;
}): React.JSX.Element | null {
  const { data: principal } = useCurrentPrincipal();
  if (!principal) {
    return null;
  }
  return (
    <View style={styles.panel}>
      <Text style={styles.label}>Signed in as</Text>
      <Text style={styles.primaryText}>{principal.user.displayName}</Text>
      {principal.user.email ? (
        <Text style={styles.secondaryText}>{principal.user.email}</Text>
      ) : null}
      <Text style={styles.metaText}>{serverBaseUrl}</Text>
    </View>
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
  const { colors, radii, spacing, typography } = theme;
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
    panel: {
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.md,
      padding: spacing.cardPadding,
      gap: 4,
      backgroundColor: colors.bgCard,
      ...theme.elevation.sm,
    },
    primaryText: {
      ...typography.heading,
      color: colors.fg1,
    },
    secondaryText: {
      ...typography.body,
      color: colors.fg3,
    },
    metaText: {
      ...typography.mono,
      color: colors.fg3,
      marginTop: 8,
    },
    errorText: {
      ...typography.caption,
      color: colors.error500,
      marginTop: 16,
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
    secondaryButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 52,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      borderRadius: radii.md,
      marginTop: 20,
      backgroundColor: colors.bgElev,
    },
    secondaryButtonText: {
      ...typography.label,
      fontSize: 16,
      color: colors.fg1,
    },
    pressedButton: {
      opacity: 0.82,
    },
    disabledButton: {
      opacity: 0.6,
    },
  });
}
