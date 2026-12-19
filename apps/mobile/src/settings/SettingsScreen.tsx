import { ApiError, deleteAccount } from "@lit-ledger/api-client";
import * as React from "react";
import { Pressable, ScrollView, StyleSheet, Text, View } from "react-native";

import { forgetRememberedServer } from "../auth/storage";
import { useMobileAuth } from "../auth/AuthProvider";
import { useSessionApi } from "../data/MobileQueryProvider";
import { useCurrentPrincipal } from "../data/principal";
import { useTheme } from "../theme/ThemeProvider";
import type { Theme } from "../theme/tokens";
import { exportAndShareProfileData } from "./exportProfileData";
import {
  openProfileExportSink,
  openProfileExportWithSheet,
} from "./shareProfileExport";

/**
 * The signed-in account screen (M5): the profile, the data export, account
 * deletion with an explicit confirmation, sign out, and switching or
 * removing the saved server. The server endpoints behind it —
 * `/api/profile/export` and `/api/profile/delete` — already existed, so
 * this screen only wires the store-required flows.
 */
export default function SettingsScreen(): React.JSX.Element {
  const theme = useTheme();
  const styles = React.useMemo(() => createStyles(theme), [theme]);
  const { logout, serverBaseUrl } = useMobileAuth();
  const { options } = useSessionApi();
  const { data: principal } = useCurrentPrincipal();

  const [exporting, setExporting] = React.useState(false);
  const [exportError, setExportError] = React.useState<string | null>(null);
  const [confirmingDelete, setConfirmingDelete] = React.useState(false);
  const [deleting, setDeleting] = React.useState(false);
  const [deleteError, setDeleteError] = React.useState<string | null>(null);
  const [serverBusy, setServerBusy] = React.useState(false);
  const [serverError, setServerError] = React.useState<string | null>(null);

  const onExport = async () => {
    setExportError(null);
    setExporting(true);
    try {
      await exportAndShareProfileData({
        options,
        saveExport: openProfileExportSink,
        openExport: openProfileExportWithSheet,
      });
    } catch {
      setExportError("Exporting your data failed. Please try again.");
    } finally {
      setExporting(false);
    }
  };

  const onDeleteAccount = async () => {
    setDeleteError(null);
    setDeleting(true);
    try {
      // The erasure revokes every session server-side; clearing the saved
      // session locally returns the route gate to the sign-in screen.
      await deleteAccount(options);
      await logout();
    } catch (caught) {
      setDeleting(false);
      if (caught instanceof ApiError && caught.status === 409) {
        setDeleteError(
          "This server needs its last active admin. Delete your account from the web app once another admin exists.",
        );
      } else {
        setDeleteError("Deleting your account failed. Please try again.");
      }
    }
  };

  const endSession = async () => {
    setServerError(null);
    setServerBusy(true);
    try {
      await logout();
      return true;
    } catch {
      setServerError("Signing out failed. Please try again.");
      return false;
    } finally {
      setServerBusy(false);
    }
  };

  const onSignOut = async () => {
    await endSession();
  };

  // Switching servers ends the session but keeps this server on the
  // saved-server list, so the sign-in screen offers it alongside the
  // others.
  const onSwitchServer = async () => {
    await endSession();
  };

  // Removing the saved server ends the session and drops it from the
  // saved-server list, so the next sign-in starts from an empty field.
  const onRemoveServer = async () => {
    setServerError(null);
    setServerBusy(true);
    try {
      if (serverBaseUrl) {
        await forgetRememberedServer(serverBaseUrl);
      }
      await logout();
    } catch {
      setServerError("Removing the saved server failed. Please try again.");
    } finally {
      setServerBusy(false);
    }
  };

  const busy = exporting || deleting || serverBusy;

  return (
    <ScrollView
      contentContainerStyle={styles.container}
      keyboardShouldPersistTaps="handled"
      testID="settings-screen"
    >
      <View style={styles.header}>
        <Text style={styles.eyebrow}>lit-ledger</Text>
        <Text style={styles.title}>Settings</Text>
        {principal ? (
          <>
            <Text style={styles.subtitle}>
              Signed in as {principal.user.displayName}
            </Text>
            {principal.user.email ? (
              <Text style={styles.metaText}>{principal.user.email}</Text>
            ) : null}
          </>
        ) : null}
      </View>

      <View style={styles.section}>
        <Text style={styles.sectionLabel}>Server</Text>
        <Text style={styles.serverUrl}>{serverBaseUrl}</Text>
        <View style={styles.buttonRow}>
          <Pressable
            accessibilityRole="button"
            disabled={busy}
            onPress={onSwitchServer}
            style={({ pressed }) => [
              styles.secondaryButton,
              pressed && !busy ? styles.pressedButton : null,
              busy ? styles.disabledButton : null,
            ]}
            testID="settings-switch-server"
          >
            <Text style={styles.secondaryButtonText}>Switch server</Text>
          </Pressable>
          <Pressable
            accessibilityRole="button"
            disabled={busy}
            onPress={onRemoveServer}
            style={({ pressed }) => [
              styles.secondaryButton,
              pressed && !busy ? styles.pressedButton : null,
              busy ? styles.disabledButton : null,
            ]}
            testID="settings-remove-server"
          >
            <Text style={styles.secondaryButtonText}>Remove saved server</Text>
          </Pressable>
        </View>
        <StatusNote
          styles={styles}
          testID="settings-server-error"
          message={serverError}
        />
      </View>

      <View style={styles.section}>
        <Text style={styles.sectionLabel}>Your data</Text>
        <Text style={styles.sectionHint}>
          Download a copy of your profile, ratings, reviews, reading status and
          progress.
        </Text>
        <Pressable
          accessibilityRole="button"
          disabled={busy}
          onPress={onExport}
          style={({ pressed }) => [
            styles.primaryButton,
            pressed && !busy ? styles.pressedButton : null,
            busy ? styles.disabledButton : null,
          ]}
          testID="settings-export"
        >
          <Text style={styles.primaryButtonText}>
            {exporting ? "Exporting..." : "Export my data"}
          </Text>
        </Pressable>
        <StatusNote
          styles={styles}
          testID="settings-export-error"
          message={exportError}
        />
      </View>

      <View style={styles.section}>
        <Text style={styles.sectionLabel}>Account</Text>
        <Pressable
          accessibilityRole="button"
          disabled={busy}
          onPress={onSignOut}
          style={({ pressed }) => [
            styles.secondaryButton,
            pressed && !busy ? styles.pressedButton : null,
            busy ? styles.disabledButton : null,
          ]}
          testID="settings-sign-out"
        >
          <Text style={styles.secondaryButtonText}>Sign out</Text>
        </Pressable>
        {confirmingDelete ? (
          <View style={styles.confirmPanel}>
            <Text style={styles.confirmText}>
              Deleting your account permanently erases your profile, ratings,
              reviews, reading status and progress on this server. This cannot
              be undone.
            </Text>
            <Pressable
              accessibilityRole="button"
              disabled={busy}
              onPress={onDeleteAccount}
              style={({ pressed }) => [
                styles.deleteButton,
                pressed && !busy ? styles.pressedButton : null,
                busy ? styles.disabledButton : null,
              ]}
              testID="settings-delete-confirm"
            >
              <Text style={styles.deleteButtonText}>
                {deleting ? "Deleting..." : "Permanently delete account"}
              </Text>
            </Pressable>
            <Pressable
              accessibilityRole="button"
              disabled={busy}
              onPress={() => {
                setConfirmingDelete(false);
                setDeleteError(null);
              }}
              style={({ pressed }) => [
                styles.secondaryButton,
                pressed && !busy ? styles.pressedButton : null,
              ]}
              testID="settings-delete-cancel"
            >
              <Text style={styles.secondaryButtonText}>Cancel</Text>
            </Pressable>
            <StatusNote
              styles={styles}
              testID="settings-delete-error"
              message={deleteError}
            />
          </View>
        ) : (
          <Pressable
            accessibilityRole="button"
            disabled={busy}
            onPress={() => {
              setDeleteError(null);
              setConfirmingDelete(true);
            }}
            style={({ pressed }) => [
              styles.deleteButton,
              pressed && !busy ? styles.pressedButton : null,
              busy ? styles.disabledButton : null,
            ]}
            testID="settings-delete"
          >
            <Text style={styles.deleteButtonText}>Delete account</Text>
          </Pressable>
        )}
      </View>
    </ScrollView>
  );
}

function StatusNote({
  message,
  styles,
  testID,
}: {
  message: string | null;
  styles: ReturnType<typeof createStyles>;
  testID: string;
}): React.JSX.Element | null {
  if (!message) {
    return null;
  }
  return (
    <Text accessibilityRole="alert" style={styles.errorText} testID={testID}>
      {message}
    </Text>
  );
}

function createStyles(theme: Theme) {
  const { colors, radii, typography } = theme;
  return StyleSheet.create({
    container: {
      flexGrow: 1,
      paddingHorizontal: 24,
      paddingVertical: 48,
      backgroundColor: colors.bgCanvas,
      gap: 24,
    },
    header: {
      gap: 8,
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
      color: colors.fg2,
    },
    metaText: {
      ...typography.caption,
      color: colors.fg3,
    },
    section: {
      gap: 10,
    },
    sectionLabel: {
      ...typography.label,
      color: colors.fg2,
    },
    sectionHint: {
      ...typography.caption,
      color: colors.fg3,
    },
    serverUrl: {
      ...typography.body,
      color: colors.fg1,
    },
    buttonRow: {
      flexDirection: "row",
      flexWrap: "wrap",
      gap: 10,
    },
    primaryButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 52,
      borderRadius: radii.md,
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
      minHeight: 48,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.bgElev,
      paddingHorizontal: 16,
    },
    secondaryButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    deleteButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 48,
      borderRadius: radii.md,
      backgroundColor: colors.error500,
      paddingHorizontal: 16,
    },
    deleteButtonText: {
      ...typography.label,
      color: colors.fgOnAccent,
    },
    confirmPanel: {
      gap: 10,
      padding: 16,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.error500,
      backgroundColor: colors.errorBg,
    },
    confirmText: {
      ...typography.body,
      color: colors.fg1,
    },
    errorText: {
      ...typography.caption,
      color: colors.error500,
    },
    pressedButton: {
      opacity: 0.82,
    },
    disabledButton: {
      opacity: 0.6,
    },
  });
}
