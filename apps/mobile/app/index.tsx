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

export default function Home(): React.JSX.Element {
  const {
    status,
    principal,
    serverBaseUrl,
    error: authError,
    beginOidcSignIn,
    cancelOidcSignIn,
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
      const {
        authorizationUrl,
        redirectUri,
        state: pendingState,
      } = await beginOidcSignIn(serverUrl);
      const result = await WebBrowser.openAuthSessionAsync(
        authorizationUrl,
        redirectUri,
      );
      if (result.type !== "success") {
        await cancelOidcSignIn(pendingState);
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
        <ActivityIndicator size="large" color="#2563eb" />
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

        <View style={styles.panel}>
          <Text style={styles.label}>Signed in as</Text>
          <Text style={styles.primaryText}>{principal.user.displayName}</Text>
          {principal.user.email ? (
            <Text style={styles.secondaryText}>{principal.user.email}</Text>
          ) : null}
          <Text style={styles.metaText}>{serverBaseUrl}</Text>
        </View>

        <StatusMessage message={authError ?? formError} />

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
            placeholderTextColor="#6b7280"
            style={styles.input}
            value={serverUrl}
            editable={!submitting}
          />
        </View>

        <StatusMessage message={formError ?? authError} />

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
}: {
  message: string | null;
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

const styles = StyleSheet.create({
  flex: {
    flex: 1,
    backgroundColor: "#f8fafc",
  },
  centered: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
    gap: 12,
    backgroundColor: "#f8fafc",
  },
  loadingText: {
    color: "#334155",
    fontSize: 15,
  },
  container: {
    flexGrow: 1,
    justifyContent: "center",
    paddingHorizontal: 24,
    paddingVertical: 48,
    backgroundColor: "#f8fafc",
  },
  header: {
    gap: 8,
    marginBottom: 28,
  },
  eyebrow: {
    color: "#2563eb",
    fontSize: 13,
    fontWeight: "700",
    textTransform: "uppercase",
  },
  title: {
    color: "#111827",
    fontSize: 30,
    fontWeight: "700",
  },
  subtitle: {
    color: "#475569",
    fontSize: 16,
    lineHeight: 22,
  },
  fieldGroup: {
    gap: 8,
  },
  label: {
    color: "#334155",
    fontSize: 14,
    fontWeight: "600",
  },
  input: {
    minHeight: 52,
    borderWidth: 1,
    borderColor: "#cbd5e1",
    borderRadius: 8,
    paddingHorizontal: 14,
    paddingVertical: 12,
    color: "#111827",
    backgroundColor: "#ffffff",
    fontSize: 16,
  },
  panel: {
    borderWidth: 1,
    borderColor: "#d1d5db",
    borderRadius: 8,
    padding: 16,
    gap: 4,
    backgroundColor: "#ffffff",
  },
  primaryText: {
    color: "#111827",
    fontSize: 20,
    fontWeight: "700",
  },
  secondaryText: {
    color: "#475569",
    fontSize: 15,
  },
  metaText: {
    color: "#64748b",
    fontSize: 13,
    marginTop: 8,
  },
  errorText: {
    color: "#b91c1c",
    fontSize: 14,
    lineHeight: 20,
    marginTop: 16,
  },
  primaryButton: {
    alignItems: "center",
    justifyContent: "center",
    minHeight: 52,
    borderRadius: 8,
    marginTop: 20,
    backgroundColor: "#2563eb",
  },
  primaryButtonText: {
    color: "#ffffff",
    fontSize: 16,
    fontWeight: "700",
  },
  secondaryButton: {
    alignItems: "center",
    justifyContent: "center",
    minHeight: 52,
    borderWidth: 1,
    borderColor: "#94a3b8",
    borderRadius: 8,
    marginTop: 20,
    backgroundColor: "#ffffff",
  },
  secondaryButtonText: {
    color: "#0f172a",
    fontSize: 16,
    fontWeight: "700",
  },
  pressedButton: {
    opacity: 0.82,
  },
  disabledButton: {
    opacity: 0.6,
  },
});
