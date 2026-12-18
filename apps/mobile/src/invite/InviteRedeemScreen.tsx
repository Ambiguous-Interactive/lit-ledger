import { ApiError } from "@lit-ledger/api-client";
import { useRouter } from "expo-router";
import * as React from "react";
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

import { useMobileAuth } from "../auth/AuthProvider";
import { useTheme } from "../theme/ThemeProvider";
import type { Theme } from "../theme/tokens";

/**
 * The invite deep link's redemption screen (M4a): `litledger://invite/<token>`
 * lands here with the invitation code, the invitee enters — or the link
 * carries — the family server, and one press redeems the code into a
 * signed-in session. Expired, revoked, already-used and sign-on-only codes
 * say so instead of failing silently, and the one-use code is only spent on
 * an explicit press.
 */
export default function InviteRedeemScreen({
  invitationToken,
  initialServerUrl,
}: {
  invitationToken: string | null;
  initialServerUrl: string | null;
}): React.JSX.Element {
  const theme = useTheme();
  const styles = React.useMemo(() => createStyles(theme), [theme]);
  const router = useRouter();
  const { status, redeemInviteSignIn } = useMobileAuth();
  const [serverUrl, setServerUrl] = React.useState(initialServerUrl ?? "");
  const [submitting, setSubmitting] = React.useState(false);
  const [formError, setFormError] = React.useState<string | null>(null);

  if (!invitationToken) {
    return (
      <View style={styles.centered} testID="invite-missing-token">
        <Text style={styles.title}>Invite link incomplete</Text>
        <Text accessibilityRole="alert" style={styles.errorText}>
          This invite link is missing its code. Ask for a new link.
        </Text>
        <Pressable
          accessibilityRole="button"
          onPress={() => router.replace("/")}
          style={({ pressed }) => [
            styles.primaryButton,
            pressed ? styles.pressedButton : null,
          ]}
          testID="invite-back"
        >
          <Text style={styles.primaryButtonText}>Back to sign in</Text>
        </Pressable>
      </View>
    );
  }

  // A saved session is still being validated on a cold start. Redeeming now
  // could race that validation and let it overwrite the redeemed session, so
  // the form appears only once the auth status settles.
  if (status === "loading") {
    return (
      <View style={styles.centered} testID="invite-loading">
        <ActivityIndicator size="large" color={theme.colors.accent} />
        <Text style={styles.loadingText}>Loading session</Text>
      </View>
    );
  }

  const onRedeem = async () => {
    if (submitting) {
      return;
    }
    setSubmitting(true);
    setFormError(null);
    try {
      await redeemInviteSignIn(serverUrl, invitationToken);
      router.replace("/");
    } catch (caught) {
      setFormError(redeemErrorMessage(caught));
    } finally {
      setSubmitting(false);
    }
  };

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
          <Text style={styles.title}>Join your library</Text>
          <Text style={styles.subtitle}>
            You were invited to a family&apos;s Lit Ledger library. Confirm the
            server, then join with your invitation code.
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
            testID="invite-server-url"
            value={serverUrl}
            editable={!submitting}
          />
        </View>

        {formError ? (
          <Text
            accessibilityRole="alert"
            style={styles.errorText}
            testID="invite-error"
          >
            {formError}
          </Text>
        ) : null}

        <Pressable
          accessibilityRole="button"
          onPress={() => void onRedeem()}
          disabled={submitting}
          style={({ pressed }) => [
            styles.primaryButton,
            pressed && !submitting ? styles.pressedButton : null,
            submitting ? styles.disabledButton : null,
          ]}
          testID="invite-redeem"
        >
          <Text style={styles.primaryButtonText}>
            {submitting ? "Joining..." : "Join your library"}
          </Text>
        </Pressable>
        {submitting ? (
          <View style={styles.stateRow} testID="invite-progress">
            <ActivityIndicator size="small" color={theme.colors.accent} />
          </View>
        ) : null}
      </ScrollView>
    </KeyboardAvoidingView>
  );
}

// The server's redemption answers carry the reason in the status code, so the
// app states it the same way the web invite page does.
function redeemErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.status) {
      case 410:
        return "This invitation has expired or been revoked. Ask for a new one.";
      case 409:
        return "This invitation has already been redeemed.";
      case 401:
        return "We don't recognize that invitation code. Check it and try again.";
      case 403:
        return "This invitation requires single sign-on.";
      case 400:
        return "This invitation is tied to a different email address.";
      default:
        break;
    }
  }
  return "We couldn't redeem that invitation. Please try again.";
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
      padding: 24,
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
    stateRow: {
      flexDirection: "row",
      justifyContent: "center",
      paddingTop: 16,
    },
  });
}
