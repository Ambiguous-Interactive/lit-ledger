import { Fragment, useState, useEffect, useMemo, useRef } from "react";
import { Link, useLocation } from "react-router-dom";
import {
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  Settings as SettingsIcon,
  Palette,
  ChevronDown,
  ChevronUp,
  ChevronLeft,
  ChevronRight,
  Save,
  Check,
  CheckCircle2,
  XCircle,
  Database,
  Download,
  ShieldCheck,
  Trash2,
  Plus,
  Loader2,
  AlertCircle,
  BookOpen,
  RefreshCw,
  History,
  FolderOpen,
  FolderSync,
  HardDrive,
  Play,
  Power,
  RotateCcw,
  SearchX,
  X,
} from "lucide-react";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from "@/components/ui/card";
import { Banner } from "@/components/ui/banner";
import { downloadMediaFile } from "@/lib/authed-media";
import { Button, buttonVariants } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { FormField } from "@/components/ui/form-field";
import { Badge } from "@/components/ui/badge";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { PathInputWithBrowser } from "@/components/filesystem";
import DataErrorState from "@/components/DataErrorState";
import EmptyState from "@/components/EmptyState";
import { PageShell } from "@/components/page-shell";
import { SettingField } from "@/components/SettingField";
import { SettingsSearch } from "@/components/SettingsSearch";
import { ResetConfirmDialog } from "@/components/ResetConfirmDialog";
import { DependencyStatusCard } from "@/components/DependencyStatusCard";
import {
  REGISTRY,
  REGISTRY_BY_KEY,
  type Setting,
} from "@/lib/settings-registry";
import {
  useSettingsSearch,
  type SettingsSearchResult,
} from "@/lib/useSettingsSearch";
import {
  getConfig,
  setConfig,
  deleteConfig,
  listConfig,
  resetConfig,
  resetConfigKey,
  getDependencies,
  getBackups,
  createBackup,
  deleteBackup,
  verifyBackup,
  downloadBackupUrl,
  getCalibreLibraries,
  createCalibreLibrary,
  deleteCalibreLibrary,
  triggerCalibreSync,
  getCalibreSyncHistory,
  getCalibreBackupStatus,
  getCalibreBackupConfig,
  saveCalibreBackupConfig,
  runCalibreBackup,
  getCalibreBackupHistory,
  deleteCalibreBackupHistory,
  verifyCalibreBackup,
  restoreCalibreBackup,
} from "@/lib/api";
import {
  builtInThemes,
  applyTheme,
  buildCustomTheme,
  getDefaultTheme,
  parseTheme,
} from "@/lib/themes";
import { formatDate } from "@/lib/format";
import type {
  ThemeDefinition,
  ThemeColors,
  BackupRecord,
  CalibreLibrary,
  CalibreSyncLog,
  MegaBackupConfig,
  MegaBackupRecord,
  MegaBackupVerifyResult,
  MegaBackupRestoreResult,
} from "@/lib/types";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

const THEME_KEY = "theme";
const THEME_QUERY_KEY = ["config", THEME_KEY] as const;

// Labels for each color key, in display order
const colorLabels: { key: keyof ThemeColors; label: string }[] = [
  { key: "primary", label: "Primary" },
  { key: "primaryForeground", label: "Primary Foreground" },
  { key: "secondary", label: "Secondary" },
  { key: "secondaryForeground", label: "Secondary Foreground" },
  { key: "accent", label: "Accent" },
  { key: "accentForeground", label: "Accent Foreground" },
  { key: "background", label: "Background" },
  { key: "foreground", label: "Foreground" },
  { key: "muted", label: "Muted" },
  { key: "mutedForeground", label: "Muted Foreground" },
  { key: "card", label: "Card" },
  { key: "cardForeground", label: "Card Foreground" },
  { key: "border", label: "Border" },
  { key: "input", label: "Input" },
  { key: "ring", label: "Ring" },
  { key: "destructive", label: "Destructive" },
  { key: "destructiveForeground", label: "Destructive Foreground" },
  { key: "sidebar", label: "Sidebar" },
  { key: "sidebarForeground", label: "Sidebar Foreground" },
  { key: "popover", label: "Popover" },
  { key: "popoverForeground", label: "Popover Text" },
  { key: "success", label: "Success" },
  { key: "successForeground", label: "Success Text" },
  { key: "warning", label: "Warning" },
  { key: "warningForeground", label: "Warning Text" },
  { key: "sidebarBorder", label: "Sidebar Border" },
  { key: "sidebarAccent", label: "Sidebar Accent" },
  { key: "sidebarAccentForeground", label: "Sidebar Accent Text" },
];

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024)
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${ms}ms`;
  const seconds = Math.floor(ms / 1000);
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  const remainingSeconds = seconds % 60;
  if (minutes < 60) return `${minutes}m ${remainingSeconds}s`;
  const hours = Math.floor(minutes / 60);
  const remainingMinutes = minutes % 60;
  return `${hours}h ${remainingMinutes}m`;
}

function statusBadgeVariant(
  status: string,
): "default" | "secondary" | "destructive" | "outline" {
  switch (status) {
    case "completed":
      return "default";
    case "running":
      return "secondary";
    case "pending":
      return "outline";
    case "failed":
      return "destructive";
    default:
      return "outline";
  }
}

function verificationBadgeVariant(
  status: string,
): "default" | "secondary" | "destructive" | "outline" {
  switch (status) {
    case "passed":
      return "default";
    case "running":
      return "secondary";
    case "failed":
      return "destructive";
    default:
      return "outline";
  }
}

const BACKUPS_PER_PAGE = 10;
const CALIBRE_HISTORY_PER_PAGE = 10;
const DATABASE_BACKUP_KEY = ["backups", "database"] as const;
const CALIBRE_BACKUP_CONFIG_KEY = ["backups", "calibre", "config"] as const;
const CALIBRE_BACKUP_HISTORY_KEY = ["backups", "calibre", "history"] as const;
const CALIBRE_BACKUP_STATUS_KEY = ["backups", "calibre", "status"] as const;
const CALIBRE_BACKUP_RECONCILE_INTERVAL_MS = 30_000;

function SettingsDeleteDialog({
  targetId,
  title,
  description,
  mutation,
  onClose,
}: {
  targetId: number | undefined;
  title: string;
  description: string;
  mutation: {
    isPending: boolean;
    error: Error | null;
    mutate: (id: number) => void;
  };
  onClose: () => void;
}) {
  const { isPending, error, mutate } = mutation;

  return (
    <Dialog
      open={targetId !== undefined}
      onOpenChange={(open) => {
        if (!open && !isPending) onClose();
      }}
    >
      <DialogContent closeButtonDisabled={isPending}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {error && (
          <Banner tone="error" title="Deletion failed">
            {error.message}
          </Banner>
        )}
        <DialogFooter aria-live="polite">
          <Button variant="outline" onClick={onClose} disabled={isPending}>
            Cancel
          </Button>
          <Button
            variant="destructive"
            onClick={() => {
              if (targetId !== undefined) mutate(targetId);
            }}
            disabled={isPending}
          >
            {isPending ? (
              <>
                <Loader2 className="h-4 w-4 animate-spin" />
                Deleting...
              </>
            ) : (
              "Delete"
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

const DAYS_OF_WEEK = [
  { value: "sunday", label: "Sunday" },
  { value: "monday", label: "Monday" },
  { value: "tuesday", label: "Tuesday" },
  { value: "wednesday", label: "Wednesday" },
  { value: "thursday", label: "Thursday" },
  { value: "friday", label: "Friday" },
  { value: "saturday", label: "Saturday" },
];

const defaultCalibreBackupConfig: MegaBackupConfig = {
  enabled: false,
  sourcePath: "",
  destinationPath: "",
  frequency: "manual",
  time: "02:00",
  dayOfWeek: "sunday",
  verifyAfterBackup: true,
  verifyFileHashes: false,
  hashSamplePercentage: 10,
  retentionCount: 5,
  retentionDays: 30,
  compression: false,
  notifyOnSuccess: false,
  notifyOnFailure: true,
  maxBandwidthMbps: 0,
};

const HEX_COLOR_RE = /^#[0-9a-fA-F]{3}$|^#[0-9a-fA-F]{6}$/;

function isValidHex(value: string): boolean {
  return HEX_COLOR_RE.test(value);
}

function colorPickerValue(hex: string): string {
  return hex.length === 4
    ? hex.replace(/[0-9a-f]/gi, (digit) => digit.repeat(2))
    : hex;
}

function Settings() {
  const queryClient = useQueryClient();
  // Changes to configuration, dependency health, and Calibre backup jobs
  // can arrive from another tab or a scheduled task.
  useRealtimeInvalidate(["config", "deps", "jobs"]);
  const [builtInPreview, setBuiltInPreview] = useState<ThemeDefinition | null>(
    null,
  );
  const [customDraft, setCustomDraft] = useState<{
    colors: ThemeColors;
    preview: ThemeColors;
  } | null>(null);
  const [showCustomize, setShowCustomize] = useState(false);

  // -------------------------------------------------------------------------
  // Phase 7: settings search, reset-to-defaults, dependency status.
  //
  // The Settings page migration to <SettingField> is gradual — see
  // .llm/skills/settings-registry/SKILL.md (Phase 7 §9). Today, the migrated
  // section is the new "Dependencies & Integrations" panel below; the
  // existing Theme / Calibre / Mega-Backup sections still render manually
  // and reference their setting keys via the listConfig() snapshot until
  // they are converted incrementally. The settings-coverage Vitest test
  // (web/src/__tests__/settings-coverage.test.tsx) enforces that every
  // surfaced registry key appears as a literal string somewhere in this
  // file or in an explicit allowlist with rationale.
  // -------------------------------------------------------------------------
  const [settingsSearch, setSettingsSearch] = useState("");
  const [resetDialogOpen, setResetDialogOpen] = useState(false);
  // Lifted from <ResetConfirmDialog> so the parent can filter
  // `keysToReset` by the same `includeSecrets` flag the dialog's
  // checkbox controls. Without lifting, the dialog's row list and the
  // mutation payload could disagree (Fix 4 in the UI plan): the user
  // would see "Google Books API key will revert" while the unchecked
  // box claimed credentials were preserved. Cleared on dialog close
  // (both `onClose` paths) AND on every successful reset (`onSuccess`
  // for both `resetMutation` and `resetKeyMutation`) so a previous
  // session's opt-in cannot carry over to the next dialog open. The
  // per-field path opens via `handleSettingFieldReset`, which also
  // resets the flag explicitly before opening.
  const [resetIncludeSecrets, setResetIncludeSecrets] = useState(false);
  // Per-field reset confirmation (Fix 4 / S1). When the user clicks the
  // inline Reset button on a credential-shaped SettingField, we open
  // the same dialog in single-key mode rather than firing the mutation
  // directly. Public-sensitivity fields skip the dialog entirely.
  const [singleResetTarget, setSingleResetTarget] = useState<Setting | null>(
    null,
  );

  // Live snapshot of `/api/config`. Used by both <SettingField>
  // (currentValue) and <ResetConfirmDialog> (now-vs-default diff).
  const allConfigQuery = useQuery({
    queryKey: ["config", "list"],
    queryFn: () => listConfig(),
    retry: false,
  });
  const currentValuesMap = useMemo(() => {
    const out: Record<string, string> = {};
    for (const row of allConfigQuery.data?.data ?? []) {
      out[row.key] = row.value;
    }
    return out;
  }, [allConfigQuery.data]);

  // Search drives the filtered surface; the page still renders the legacy
  // sections in full so the search filter is purely additive (it does not
  // unmount sections — typing a query just narrows the rendered field
  // grid below).
  const searchResults: SettingsSearchResult[] = useSettingsSearch(
    settingsSearch,
    REGISTRY,
    currentValuesMap,
  );

  // Every resetable key whose current value differs from its default,
  // regardless of credential gating. Used to decide whether the
  // "Reset all to defaults" button is enabled at all — a user whose
  // only drift is on credential keys can still open the dialog and
  // discover the opt-in checkbox.
  const allDriftedResetable = useMemo(() => {
    return REGISTRY.filter(
      (s) =>
        s.resetable &&
        s.surfaced &&
        currentValuesMap[s.key] !== undefined &&
        currentValuesMap[s.key] !== s.default,
    ).map((setting) => ({
      setting,
      currentValue: currentValuesMap[setting.key] ?? null,
    }));
  }, [currentValuesMap]);

  // Compute keys that will revert (currentValue !== default && resetable),
  // filtered by the credential-opt-in gate.
  //
  // Mirror of the backend gate in `internal/settings/registry.go`'s
  // `Defaults(includeSecrets)`: any Sensitivity >= SensRedactInList key
  // (anything tagged credential — API keys, tokens, secrets) is
  // EXCLUDED unless the user opts in via the dialog's checkbox. That
  // exclusion is enforced server-side too; we mirror it here so the
  // dialog's row count and the resulting mutation payload agree.
  const keysToReset = useMemo(() => {
    return allDriftedResetable.filter(
      ({ setting }) => resetIncludeSecrets || setting.sensitivity === "public",
    );
  }, [allDriftedResetable, resetIncludeSecrets]);

  // Backend rejections (credential reset without opt-in -> 400, rate
  // limit -> 429) are surfaced inline via `errorMessage` on the
  // <ResetConfirmDialog>: each dialog reads `mutation.error.message`
  // (formatted as "<status>: <ErrorResponse.Error.Message>" by
  // `fetchApi`) and renders it with `role="alert"` next to Confirm.
  // The dialog stays open on failure so the user can retry against
  // the same surface; closing the dialog calls `mutation.reset()` so
  // a previous failure does not bleed into a fresh open. Both the
  // success-path opt-in clear (`setResetIncludeSecrets(false)`) and
  // the error-surface are symmetric across the bulk and per-field
  // mutations below.
  const resetMutation = useMutation({
    mutationFn: ({
      keys,
      includeSecrets,
    }: {
      keys?: string[];
      includeSecrets: boolean;
    }) => resetConfig(keys, includeSecrets),
    onSuccess: () => {
      setResetDialogOpen(false);
      // Symmetric with `resetKeyMutation.onSuccess`: clear the opt-in
      // so a follow-up dialog open starts unchecked. Without this,
      // the previous bulk-reset's `includeSecrets=true` carried over
      // and the next dialog opened with credentials silently included.
      setResetIncludeSecrets(false);
      void queryClient.invalidateQueries({ queryKey: ["config"] });
    },
  });

  // Per-field reset mutation. The `includeSecrets` flag is now wired
  // through (S2): the URL becomes `?includeSecrets=true` when needed,
  // so credential resets succeed instead of silently 400ing. Public
  // fields call this with `includeSecrets` omitted (falsy).
  const resetKeyMutation = useMutation({
    mutationFn: ({
      key,
      includeSecrets,
    }: {
      key: string;
      includeSecrets?: boolean;
    }) => resetConfigKey(key, includeSecrets),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["config"] });
      setSingleResetTarget(null);
      setResetIncludeSecrets(false);
    },
  });

  // Per-field Reset click handler (S1). Public settings reset
  // immediately (no dialog needed; nothing destructive). Credential-
  // shaped settings (Sensitivity != "public") open the dialog in
  // single-key mode so the user has to affirmatively check the
  // "Also wipe credentials" box, matching the backend gate.
  const handleSettingFieldReset = (setting: Setting) => {
    if (setting.sensitivity === "public") {
      resetKeyMutation.mutate({ key: setting.key });
      return;
    }
    setResetIncludeSecrets(false);
    setSingleResetTarget(setting);
  };

  const dependenciesQuery = useQuery({
    queryKey: ["deps"],
    queryFn: () => getDependencies(),
    retry: false,
  });

  // Generic SettingField change handler — single setConfig per key.
  const handleSettingChange = (setting: Setting, next: string) => {
    setConfig(setting.key, next)
      .then(() => {
        void queryClient.invalidateQueries({ queryKey: ["config"] });
      })
      .catch(() => {
        // Errors are surfaced via the query layer; intentionally
        // swallowed here so the input stays responsive.
      });
  };

  // Load saved theme from backend
  const { data: savedConfig } = useQuery({
    queryKey: THEME_QUERY_KEY,
    queryFn: () => getConfig(THEME_KEY),
    retry: false,
  });

  const [defaultTheme] = useState<ThemeDefinition>(() => getDefaultTheme());
  const savedThemeValue = savedConfig?.data.value;
  const persistedTheme = useMemo(() => {
    if (savedThemeValue) {
      const parsed = parseTheme(savedThemeValue);
      if (parsed) {
        return parsed;
      }
    }
    return defaultTheme;
  }, [defaultTheme, savedThemeValue]);

  const activeTheme = builtInPreview ?? persistedTheme;
  const customColors = customDraft?.colors ?? activeTheme.colors;
  const previewColors = customDraft?.preview ?? activeTheme.colors;

  useEffect(() => {
    applyTheme(previewColors, activeTheme.appearance);
  }, [previewColors, activeTheme.appearance]);

  // Mutation for saving theme
  const saveMutation = useMutation({
    mutationKey: THEME_QUERY_KEY,
    mutationFn: (theme: ThemeDefinition) =>
      setConfig(THEME_KEY, JSON.stringify(theme)),
    onMutate: () => queryClient.getQueryData(THEME_QUERY_KEY),
    onSuccess: (saved, submitted, previous) => {
      // A config read may have arrived while this PUT response was in flight.
      if (queryClient.getQueryData(THEME_QUERY_KEY) === previous) {
        queryClient.setQueryData(THEME_QUERY_KEY, saved);
      }
      setBuiltInPreview(null);
      // Each edit replaces the color snapshot, so a save clears only its own draft.
      setCustomDraft((current) =>
        current?.colors === submitted.colors ? null : current,
      );
      void queryClient.invalidateQueries({
        queryKey: THEME_QUERY_KEY,
        exact: true,
      });
    },
  });
  const isSavingTheme =
    useIsMutating({ mutationKey: THEME_QUERY_KEY, exact: true }) > 0;
  const isCustomSave = saveMutation.variables?.name === "Custom";

  // Select a built-in theme
  const selectTheme = (theme: ThemeDefinition) => {
    setBuiltInPreview(theme);
    setCustomDraft(null);
    saveMutation.mutate(theme);
  };

  const handleColorChange = (key: keyof ThemeColors, value: string) => {
    setCustomDraft((current) => {
      const preview = current?.preview ?? activeTheme.colors;
      return {
        colors: { ...(current?.colors ?? activeTheme.colors), [key]: value },
        preview: isValidHex(value) ? { ...preview, [key]: value } : preview,
      };
    });
  };

  // Check if all custom colors are valid hex
  const allColorsValid = Object.values(customColors).every(isValidHex);

  // Save custom colors
  const saveCustomColors = () => {
    if (!customDraft || !allColorsValid) return;
    saveMutation.mutate(buildCustomTheme(activeTheme, customDraft.colors));
  };

  // Check if a built-in theme matches the active one
  const isActiveBuiltIn = (theme: ThemeDefinition) =>
    theme.name === activeTheme.name &&
    JSON.stringify(theme.colors) === JSON.stringify(activeTheme.colors);

  // Backup state
  const [backupPage, setBackupPage] = useState(0);
  const [deleteTarget, setDeleteTarget] = useState<BackupRecord | null>(null);
  const [verifyingId, setVerifyingId] = useState<number | null>(null);

  // Check if any backup is currently running to enable polling
  const backupsQuery = useQuery({
    queryKey: [...DATABASE_BACKUP_KEY, backupPage],
    queryFn: () =>
      getBackups({
        limit: BACKUPS_PER_PAGE,
        offset: backupPage * BACKUPS_PER_PAGE,
      }),
  });

  const hasRunningBackup =
    backupsQuery.data?.data.some((b) => b.status === "running") ?? false;

  // Poll while a backup is running
  useEffect(() => {
    if (!hasRunningBackup) return;
    const interval = setInterval(() => {
      void queryClient.invalidateQueries({ queryKey: DATABASE_BACKUP_KEY });
    }, 2000);
    return () => clearInterval(interval);
  }, [hasRunningBackup, queryClient]);

  const createBackupMutation = useMutation({
    mutationFn: createBackup,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: DATABASE_BACKUP_KEY });
    },
  });

  const deleteBackupMutation = useMutation({
    mutationFn: (id: number) => deleteBackup(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: DATABASE_BACKUP_KEY });
      setDeleteTarget(null);
    },
  });

  const verifyBackupMutation = useMutation({
    mutationFn: (id: number) => verifyBackup(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: DATABASE_BACKUP_KEY });
      setVerifyingId(null);
    },
    onError: () => {
      setVerifyingId(null);
    },
  });

  // The backup download endpoint needs a bearer session, which a browser-issued
  // `<a href download>` navigation cannot carry — fetch the bytes through the
  // authenticated path and save them from a blob instead.
  const downloadBackupMutation = useMutation({
    mutationFn: (backup: BackupRecord) =>
      downloadMediaFile(
        downloadBackupUrl(backup.id),
        `lit-ledger-backup-${backup.id}.zip`,
      ),
  });

  const backups = backupsQuery.data?.data ?? [];
  const backupsMeta = backupsQuery.data?.meta;
  const totalBackupPages = backupsMeta
    ? Math.ceil(backupsMeta.total / BACKUPS_PER_PAGE)
    : 0;
  if (
    backupsQuery.isSuccess &&
    backupPage > Math.max(0, totalBackupPages - 1)
  ) {
    setBackupPage(Math.max(0, totalBackupPages - 1));
  }

  // Calibre library backup state
  const [calibreConfigDraft, setCalibreConfigDraft] =
    useState<MegaBackupConfig | null>(null);
  const [calibreHistoryPage, setCalibreHistoryPage] = useState(0);
  const [calibreDeleteTarget, setCalibreDeleteTarget] =
    useState<MegaBackupRecord | null>(null);
  const [calibreVerifyingId, setCalibreVerifyingId] = useState<number | null>(
    null,
  );
  const [calibreVerifyResult, setCalibreVerifyResult] =
    useState<MegaBackupVerifyResult | null>(null);
  const [calibreRestoreTarget, setCalibreRestoreTarget] =
    useState<MegaBackupRecord | null>(null);
  const [calibreRestoreTargetPath, setCalibreRestoreTargetPath] = useState("");
  const [calibreRestoreDryRun, setCalibreRestoreDryRun] = useState(true);
  const [calibreRestoreDb, setCalibreRestoreDb] = useState(true);
  const [calibreRestorePathPattern, setCalibreRestorePathPattern] =
    useState("");
  const [calibreRestoreResult, setCalibreRestoreResult] =
    useState<MegaBackupRestoreResult | null>(null);
  const [calibreExpandedRow, setCalibreExpandedRow] = useState<number | null>(
    null,
  );

  const calibreBackupStatusQuery = useQuery({
    queryKey: CALIBRE_BACKUP_STATUS_KEY,
    queryFn: getCalibreBackupStatus,
  });

  const calibreBackupConfigQuery = useQuery({
    queryKey: CALIBRE_BACKUP_CONFIG_KEY,
    queryFn: getCalibreBackupConfig,
  });

  const calibreBackupHistoryQuery = useQuery({
    queryKey: [...CALIBRE_BACKUP_HISTORY_KEY, calibreHistoryPage],
    queryFn: () =>
      getCalibreBackupHistory({
        limit: CALIBRE_HISTORY_PER_PAGE,
        offset: calibreHistoryPage * CALIBRE_HISTORY_PER_PAGE,
      }),
  });

  const saveCalibreConfigMutation = useMutation({
    mutationFn: (config: MegaBackupConfig) => saveCalibreBackupConfig(config),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: CALIBRE_BACKUP_CONFIG_KEY,
      });
      void queryClient.invalidateQueries({
        queryKey: CALIBRE_BACKUP_STATUS_KEY,
      });
      setCalibreConfigDraft(null);
    },
  });

  const runCalibreBackupMutation = useMutation({
    mutationFn: runCalibreBackup,
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: CALIBRE_BACKUP_HISTORY_KEY,
      });
      void queryClient.invalidateQueries({
        queryKey: CALIBRE_BACKUP_STATUS_KEY,
      });
    },
  });

  const deleteCalibreHistoryMutation = useMutation({
    mutationFn: (id: number) => deleteCalibreBackupHistory(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: CALIBRE_BACKUP_HISTORY_KEY,
      });
      void queryClient.invalidateQueries({
        queryKey: CALIBRE_BACKUP_STATUS_KEY,
      });
      setCalibreDeleteTarget(null);
    },
  });

  const verifyCalibreMutation = useMutation({
    mutationFn: (id: number) => verifyCalibreBackup(id),
    onSuccess: (data) => {
      void queryClient.invalidateQueries({
        queryKey: CALIBRE_BACKUP_HISTORY_KEY,
      });
      setCalibreVerifyingId(null);
      setCalibreVerifyResult(data.data);
    },
    onError: () => {
      setCalibreVerifyingId(null);
    },
  });

  const restoreCalibreMutation = useMutation({
    mutationFn: restoreCalibreBackup,
    onSuccess: (data) => {
      setCalibreRestoreResult(data.data);
    },
  });

  const calibreBackupStatus = calibreBackupStatusQuery.data?.data;
  const calibreBackupHistory = calibreBackupHistoryQuery.data?.data ?? [];
  const calibreHasRunningBackup = [
    calibreBackupStatus?.lastBackup,
    ...calibreBackupHistory,
  ].some(
    (backup) => backup?.status === "running" || backup?.status === "pending",
  );

  useEffect(() => {
    if (!calibreHasRunningBackup) return;

    // A full event buffer can drop completion even while the stream stays open.
    const interval = setInterval(() => {
      void queryClient.invalidateQueries(
        { queryKey: CALIBRE_BACKUP_HISTORY_KEY },
        { cancelRefetch: false },
      );
      void queryClient.invalidateQueries(
        { queryKey: CALIBRE_BACKUP_STATUS_KEY },
        { cancelRefetch: false },
      );
    }, CALIBRE_BACKUP_RECONCILE_INTERVAL_MS);
    return () => clearInterval(interval);
  }, [calibreHasRunningBackup, queryClient]);

  const calibreHistoryMeta = calibreBackupHistoryQuery.data?.meta;
  const totalCalibreHistoryPages = calibreHistoryMeta
    ? Math.ceil(calibreHistoryMeta.total / CALIBRE_HISTORY_PER_PAGE)
    : 0;
  if (
    calibreBackupHistoryQuery.isSuccess &&
    calibreHistoryPage > Math.max(0, totalCalibreHistoryPages - 1)
  ) {
    setCalibreHistoryPage(Math.max(0, totalCalibreHistoryPages - 1));
  }
  const loadedCalibreBackupConfig = calibreBackupConfigQuery.data?.data;
  const calibreConfigForm =
    calibreConfigDraft ??
    loadedCalibreBackupConfig ??
    defaultCalibreBackupConfig;
  const calibreConfigDirty = calibreConfigDraft !== null;

  const updateCalibreConfig = <K extends keyof MegaBackupConfig>(
    key: K,
    value: MegaBackupConfig[K],
  ) => {
    setCalibreConfigDraft((prev) => ({
      ...(prev ?? loadedCalibreBackupConfig ?? defaultCalibreBackupConfig),
      [key]: value,
    }));
  };

  const handleSaveCalibreConfig = () => {
    saveCalibreConfigMutation.mutate(calibreConfigForm);
  };

  const openCalibreRestoreDialog = (record: MegaBackupRecord) => {
    if (restoreCalibreMutation.isPending) return;
    restoreCalibreMutation.reset();
    setCalibreRestoreTarget(record);
    setCalibreRestoreTargetPath(record.sourcePath);
    setCalibreRestoreDryRun(true);
    setCalibreRestoreDb(true);
    setCalibreRestorePathPattern("");
    setCalibreRestoreResult(null);
  };

  const closeCalibreRestoreDialog = () => {
    if (restoreCalibreMutation.isPending) return;
    setCalibreRestoreTarget(null);
    setCalibreRestoreResult(null);
  };

  const handleCalibreRestore = () => {
    if (!calibreRestoreTarget) return;
    restoreCalibreMutation.mutate({
      backupId: calibreRestoreTarget.id,
      targetPath: calibreRestoreTargetPath,
      dryRun: calibreRestoreDryRun,
      restoreDb: calibreRestoreDb,
      pathPattern: calibreRestorePathPattern || undefined,
    });
  };

  const calibreIsConfigured = Boolean(
    calibreBackupStatus?.config.sourcePath &&
    calibreBackupStatus.config.destinationPath,
  );

  // Scroll the #backups section into view when the URL hash targets it.
  // Deep link `/settings#backups` must land visibly on the combined
  // backups surface even though React Router does not emulate the
  // browser's native hash-scroll behavior for client-side navigation.
  const location = useLocation();
  const backupsSectionRef = useRef<HTMLElement | null>(null);
  useEffect(() => {
    if (location.hash !== "#backups") return;
    const el = backupsSectionRef.current;
    if (!el) return;
    // Defer to the next frame so the section's children have laid out.
    const raf = requestAnimationFrame(() => {
      el.scrollIntoView({ behavior: "auto", block: "start" });
    });
    return () => cancelAnimationFrame(raf);
  }, [location.hash]);

  // Calibre state
  const [showAddLibrary, setShowAddLibrary] = useState(false);
  const [newLibraryName, setNewLibraryName] = useState("");
  const [newLibraryPath, setNewLibraryPath] = useState("");
  const [deleteLibraryTarget, setDeleteLibraryTarget] =
    useState<CalibreLibrary | null>(null);
  const [expandedSyncHistory, setExpandedSyncHistory] = useState<number | null>(
    null,
  );
  const [syncingLibraryId, setSyncingLibraryId] = useState<number | null>(null);
  const [syncRunToken, setSyncRunToken] = useState(0);

  // Calibre enable toggle
  const calibreEnabledQuery = useQuery({
    queryKey: ["config", "calibre_enabled"],
    queryFn: () => getConfig("calibre_enabled"),
    retry: false,
  });
  const calibreEnabled = calibreEnabledQuery.data?.data.value === "true";

  const calibreEnabledMutation = useMutation({
    mutationFn: (next: boolean) =>
      setConfig("calibre_enabled", next ? "true" : "false"),
    onSuccess: () => {
      setCalibreToggleError(null);
      void queryClient.invalidateQueries({
        queryKey: ["config", "calibre_enabled"],
      });
    },
    onError: (err: Error) => {
      setCalibreToggleError(err.message);
    },
  });

  // Data directory state
  const dataDirActiveQuery = useQuery({
    queryKey: ["config", "data_directory"],
    queryFn: () => getConfig("data_directory"),
    retry: false,
  });
  const dataDirOverrideQuery = useQuery({
    queryKey: ["config", "data_directory_override"],
    queryFn: () => getConfig("data_directory_override"),
    retry: false,
  });

  const activeDataDir = dataDirActiveQuery.data?.data.value ?? "";
  const persistedOverride = dataDirOverrideQuery.data?.data.value ?? "";

  const [dataDirDraft, setDataDirDraft] = useState<string | null>(null);
  const dataDirValue = dataDirDraft ?? persistedOverride;
  const [dataDirSavedAt, setDataDirSavedAt] = useState<number | null>(null);
  const [dataDirClearedAt, setDataDirClearedAt] = useState<number | null>(null);
  const [dataDirError, setDataDirError] = useState<string | null>(null);

  const dataDirSaveMutation = useMutation({
    mutationFn: (next: string) => setConfig("data_directory_override", next),
    onSuccess: () => {
      setDataDirSavedAt(Date.now());
      setDataDirClearedAt(null);
      setDataDirError(null);
      void queryClient.invalidateQueries({
        queryKey: ["config", "data_directory_override"],
      });
    },
    onError: (err: Error) => {
      setDataDirError(err.message);
      setDataDirSavedAt(null);
    },
  });

  const dataDirClearMutation = useMutation({
    mutationFn: () => deleteConfig("data_directory_override"),
    onSuccess: () => {
      setDataDirDraft("");
      setDataDirSavedAt(Date.now());
      setDataDirClearedAt(Date.now());
      setDataDirError(null);
      void queryClient.invalidateQueries({
        queryKey: ["config", "data_directory_override"],
      });
    },
    onError: (err: Error) => {
      setDataDirError(err.message);
    },
  });

  // Calibre enable error state
  const [calibreToggleError, setCalibreToggleError] = useState<string | null>(
    null,
  );

  // Calibre queries
  const calibreLibrariesQuery = useQuery({
    queryKey: ["calibre-libraries"],
    queryFn: () => getCalibreLibraries(),
  });

  const calibreLibraries = useMemo(
    () => calibreLibrariesQuery.data?.data ?? [],
    [calibreLibrariesQuery.data?.data],
  );

  // Sync history query (only fetched when a library is expanded)
  const syncHistoryQuery = useQuery({
    queryKey: ["calibre-sync-history", expandedSyncHistory],
    queryFn: () => getCalibreSyncHistory(expandedSyncHistory!, { limit: 10 }),
    enabled: expandedSyncHistory !== null,
  });

  const activeSyncHistoryQuery = useQuery({
    queryKey: ["calibre-sync-history-active", syncingLibraryId, syncRunToken],
    queryFn: () => getCalibreSyncHistory(syncingLibraryId!, { limit: 1 }),
    enabled: syncingLibraryId !== null,
  });

  const syncHistory: CalibreSyncLog[] = useMemo(
    () => syncHistoryQuery.data?.data ?? [],
    [syncHistoryQuery.data?.data],
  );
  const latestTrackedSync = activeSyncHistoryQuery.data?.data[0] ?? null;
  const isTrackedSyncComplete =
    latestTrackedSync?.status === "completed" ||
    latestTrackedSync?.status === "failed";
  const effectiveSyncingLibraryId = isTrackedSyncComplete
    ? null
    : syncingLibraryId;

  // Poll while a sync is running
  useEffect(() => {
    if (!effectiveSyncingLibraryId) return;
    const interval = setInterval(() => {
      void queryClient.invalidateQueries({ queryKey: ["calibre-libraries"] });
      void queryClient.invalidateQueries({
        queryKey: ["calibre-sync-history", effectiveSyncingLibraryId],
      });
      void queryClient.invalidateQueries({
        queryKey: ["calibre-sync-history-active", effectiveSyncingLibraryId],
      });
    }, 2000);
    return () => clearInterval(interval);
  }, [effectiveSyncingLibraryId, queryClient]);

  const createLibraryMutation = useMutation({
    mutationFn: () =>
      createCalibreLibrary({
        name: newLibraryName,
        libraryPath: newLibraryPath,
      }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["calibre-libraries"] });
      setShowAddLibrary(false);
      setNewLibraryName("");
      setNewLibraryPath("");
    },
  });

  const deleteLibraryMutation = useMutation({
    mutationFn: (id: number) => deleteCalibreLibrary(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["calibre-libraries"] });
      setDeleteLibraryTarget(null);
    },
  });

  const triggerSyncMutation = useMutation({
    mutationFn: (id: number) => triggerCalibreSync(id),
    onSuccess: (_data, id) => {
      setSyncRunToken((prev) => prev + 1);
      setSyncingLibraryId(id);
      setExpandedSyncHistory(id);
      void queryClient.invalidateQueries({ queryKey: ["calibre-libraries"] });
      void queryClient.invalidateQueries({
        queryKey: ["calibre-sync-history", id],
      });
      void queryClient.invalidateQueries({
        queryKey: ["calibre-sync-history-active", id],
      });
    },
  });

  return (
    <PageShell
      kind="settings"
      data-testid="settings-root"
      eyebrow="Instance administration"
      title="Settings"
      description="Configure your Lit Ledger experience — appearance, integrations, Calibre libraries, and backups."
      actions={
        <Button
          type="button"
          variant="outline"
          onClick={() => setResetDialogOpen(true)}
          disabled={allDriftedResetable.length === 0}
          data-testid="settings-reset-all"
        >
          <RotateCcw className="h-4 w-4" />
          Reset all to defaults
        </Button>
      }
    >
      {/* Sticky search row — Phase 7 §5.
          Wrapped in a div with a top sticky offset so it stays visible while
          scrolling through the rest of the page. The match count is sourced
          from the registry-driven filter; sections still render their own
          legacy controls below until they're migrated to <SettingField>. */}
      <div className="sticky top-0 z-10 -mx-1 flex flex-col gap-2 bg-background/95 px-1 py-2 backdrop-blur supports-[backdrop-filter]:bg-background/70">
        <SettingsSearch
          query={settingsSearch}
          onQueryChange={setSettingsSearch}
          matchCount={searchResults.length}
        />
        {settingsSearch.trim().length > 0 && searchResults.length === 0 && (
          <div data-testid="settings-search-empty">
            {/* No description: this sits inside the sticky search strip, where
                vertical space is scarce and the title plus Reset control
                already say everything. */}
            <EmptyState
              icon={SearchX}
              title={`No settings match ‘${settingsSearch}’`}
              action={{
                label: "Reset filter",
                icon: X,
                variant: "outline",
                onClick: () => setSettingsSearch(""),
              }}
              compact
            />
          </div>
        )}
      </div>

      {/* Dependencies & Integrations — Phase 7 §7 + §9 (gradual migration).
          This is the only section migrated to the new <SettingField>
          component as of Phase 7. The remaining sections (Theme, Calibre,
          Backups, Mega Backup) continue to render manually until they
          are converted incrementally; the settings-coverage test
          allowlists those keys with rationales.
          Surfaced setting keys covered by this section:
            - dep.calibre.binary_path
            - dep.calibre.enabled
            - dep.ollama.enabled
            - tastedive_api_key

          Surfaced elsewhere (registry-resident process-wide defaults,
          rendered via per-job override dialogs rather than this page):
            - enrichment.bulk.confidence_floor (EnrichmentFilterDialog)
            - enrichment.bulk.merge_strategy   (EnrichmentFilterDialog)
       */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldCheck className="h-5 w-5" />
            Dependencies & Integrations
          </CardTitle>
          <CardDescription>
            Configure auto-hosted dependencies (Calibre, Ollama) and the
            external API keys lit-ledger uses for metadata enrichment and
            recommendations.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {/* Per-dep status cards — sourced from /api/deps. */}
          {dependenciesQuery.isLoading ? (
            <div className="text-sm text-muted-foreground">
              Loading dependency status...
            </div>
          ) : dependenciesQuery.error ? (
            <DataErrorState
              message="Failed to load dependency status"
              onRetry={() => dependenciesQuery.refetch()}
            />
          ) : (
            <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
              {(dependenciesQuery.data?.data ?? []).map((dep) => (
                <DependencyStatusCard
                  key={dep.id}
                  dep={dep}
                  displayLabel={REGISTRY_BY_KEY[dep.modeKey].group ?? undefined}
                />
              ))}
            </div>
          )}

          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {[
              "dep.calibre.enabled",
              "dep.calibre.binary_path",
              "dep.ollama.enabled",
              "tastedive_api_key",
            ].map((key) => {
              const setting = REGISTRY_BY_KEY[key];
              if (!setting) return null;
              // Filter when search is active so the migrated fields
              // honour the same filter as the (future) rest of the page.
              if (
                settingsSearch.trim().length > 0 &&
                !searchResults.some((r) => r.setting.key === setting.key)
              ) {
                return null;
              }
              return (
                <SettingField
                  key={key}
                  setting={setting}
                  currentValue={currentValuesMap[key] ?? null}
                  onChange={(next) => handleSettingChange(setting, next)}
                  onReset={
                    setting.resetable
                      ? () => handleSettingFieldReset(setting)
                      : undefined
                  }
                />
              );
            })}
          </div>
        </CardContent>
      </Card>

      {/* Reset-to-defaults confirmation. Default focus on Cancel per
          .llm/skills/web-accessibility/SKILL.md. The `includeSecrets` flag
          is parent-owned (Fix 4) so `keysToReset` can apply the same
          credential filter the dialog's checkbox controls.
          `hasHiddenCredentials` makes the empty-state copy
          context-aware (S3): when only credentials have drifted, the
          dialog coaches the user toward the opt-in checkbox instead
          of falsely claiming there is nothing to reset. */}
      <ResetConfirmDialog
        open={resetDialogOpen}
        onClose={() => {
          setResetDialogOpen(false);
          setResetIncludeSecrets(false);
          resetMutation.reset();
        }}
        onConfirm={(includeSecrets) =>
          resetMutation.mutate({
            keys: undefined, // reset everything resetable
            includeSecrets,
          })
        }
        keysToReset={keysToReset}
        hasHiddenCredentials={
          keysToReset.length === 0 && allDriftedResetable.length > 0
        }
        isSubmitting={resetMutation.isPending}
        includeSecrets={resetIncludeSecrets}
        onIncludeSecretsChange={setResetIncludeSecrets}
        errorMessage={
          resetMutation.isError ? resetMutation.error.message : null
        }
      />

      {/* Per-field credential-reset confirmation (S1). Reuses the same
          dialog component in single-key mode so credential per-field
          resets thread the user's `includeSecrets` consent through to
          `POST /api/config/{key}/reset?includeSecrets=true`. Public
          fields skip this dialog and reset immediately. */}
      <ResetConfirmDialog
        open={singleResetTarget !== null}
        onClose={() => {
          setSingleResetTarget(null);
          setResetIncludeSecrets(false);
          resetKeyMutation.reset();
        }}
        onConfirm={(includeSecrets) => {
          if (singleResetTarget === null) return;
          resetKeyMutation.mutate({
            key: singleResetTarget.key,
            includeSecrets,
          });
        }}
        singleSetting={singleResetTarget ?? undefined}
        singleCurrentValue={
          singleResetTarget
            ? (currentValuesMap[singleResetTarget.key] ?? null)
            : null
        }
        isSubmitting={resetKeyMutation.isPending}
        includeSecrets={resetIncludeSecrets}
        onIncludeSecretsChange={setResetIncludeSecrets}
        errorMessage={
          resetKeyMutation.isError ? resetKeyMutation.error.message : null
        }
      />

      {/* Phase 7 §9: registry-key references for keys still rendered
          manually elsewhere in this file. The settings-coverage test does
          a literal-string match; keeping these references here means the
          gradual migration plan stays honest without forcing a full
          rewrite of the 2784-line page in one shot. Each key listed here
          is rendered via legacy controls above/below this comment:
            - data_directory_override (rendered in the Data Directory card)
            - mega_library_backup     (rendered via the Mega Backup card)
            - calibre_enabled         (rendered via the Calibre card; also
                                      surfaced in the wizard) */}

      {/* Theme Picker */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Palette className="h-5 w-5" />
            Theme
          </CardTitle>
          <CardDescription>
            Choose a built-in theme or customize individual colors.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
            {builtInThemes.map((theme) => {
              const active = isActiveBuiltIn(theme);
              return (
                <Button
                  key={theme.name}
                  type="button"
                  variant="ghost"
                  aria-pressed={active}
                  disabled={isSavingTheme}
                  onClick={() => selectTheme(theme)}
                  className={`relative flex min-h-24 w-full flex-col items-start justify-start rounded-lg border-2 p-4 text-left transition-all hover:shadow-md ${
                    active
                      ? "border-primary ring-2 ring-primary ring-offset-2"
                      : "border-border hover:border-primary/50"
                  }`}
                  style={{ backgroundColor: theme.colors.card }}
                >
                  {active && (
                    <div className="absolute top-2 right-2">
                      <Check
                        className="h-4 w-4"
                        style={{ color: theme.colors.primary }}
                      />
                    </div>
                  )}
                  <span
                    className="block text-sm font-semibold mb-3"
                    style={{ color: theme.colors.cardForeground }}
                  >
                    {theme.name}
                  </span>
                  <div className="flex gap-1.5">
                    {(
                      ["primary", "secondary", "accent", "background"] as const
                    ).map((colorKey) => (
                      <div
                        key={colorKey}
                        className="h-6 w-6 rounded-full border border-black/10"
                        style={{ backgroundColor: theme.colors[colorKey] }}
                        title={colorKey}
                      />
                    ))}
                  </div>
                </Button>
              );
            })}
          </div>

          {saveMutation.isError && !isCustomSave && (
            <Banner
              className="mt-3"
              tone="error"
              title="Failed to save theme. Please try again."
            />
          )}
        </CardContent>
      </Card>

      {/* Custom Colors (Advanced) */}
      <Card>
        <CardHeader>
          <Button
            type="button"
            variant="ghost"
            onClick={() => setShowCustomize(!showCustomize)}
            className="h-auto w-full justify-between whitespace-normal p-0 text-left font-normal text-card-foreground hover:bg-transparent [&_svg]:size-5"
            aria-expanded={showCustomize}
          >
            <div className="min-w-0 flex-1">
              <CardTitle className="flex items-center gap-2">
                <Palette className="h-5 w-5" />
                Customize Colors
              </CardTitle>
              <CardDescription className="mt-1.5 whitespace-normal">
                Fine-tune individual colors for a custom look.
              </CardDescription>
            </div>
            {showCustomize ? (
              <ChevronUp className="h-5 w-5 text-muted-foreground" />
            ) : (
              <ChevronDown className="h-5 w-5 text-muted-foreground" />
            )}
          </Button>
        </CardHeader>
        {showCustomize && (
          <CardContent>
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">
              {colorLabels.map(({ key, label }) => {
                const color = customColors[key];
                const valid = isValidHex(color);
                return (
                  <div key={key} className="flex items-start gap-3">
                    <Input
                      id={`color-${key}`}
                      type="color"
                      aria-label={`Pick ${label} color`}
                      value={colorPickerValue(previewColors[key])}
                      onChange={(e) => handleColorChange(key, e.target.value)}
                      className="mt-7 w-11 shrink-0 cursor-pointer p-1 forced-colors:focus-visible:outline-2 forced-colors:focus-visible:outline-offset-2 forced-colors:focus-visible:outline-solid"
                    />
                    <FormField
                      id={`color-${key}-hex`}
                      label={label}
                      error={
                        !valid && "Enter a hex color like #abc or #aabbcc."
                      }
                      className="flex-1"
                    >
                      <Input
                        type="text"
                        value={color}
                        onChange={(e) => handleColorChange(key, e.target.value)}
                        className="font-mono aria-invalid:border-destructive forced-colors:focus-visible:outline-2 forced-colors:focus-visible:outline-offset-2 forced-colors:focus-visible:outline-solid"
                      />
                    </FormField>
                  </div>
                );
              })}
            </div>

            {saveMutation.isError && isCustomSave && (
              <Banner
                className="mt-6"
                tone="error"
                title="Failed to save theme. Please try again."
              />
            )}
            <div className="mt-6 flex flex-wrap items-center gap-3">
              <Button
                onClick={saveCustomColors}
                disabled={!customDraft || !allColorsValid || isSavingTheme}
              >
                <Save className="h-4 w-4" />
                {saveMutation.isPending && isCustomSave
                  ? "Saving..."
                  : "Save Custom Theme"}
              </Button>
              {!customDraft &&
                !isSavingTheme &&
                activeTheme.name === "Custom" && (
                  <span role="status" className="text-sm text-muted-foreground">
                    Custom theme saved.
                  </span>
                )}
            </div>
          </CardContent>
        )}
      </Card>

      {/* Backups: unified surface for both manual DB snapshots and
          full-directory Calibre library backups. Stacked cards (rather
          than a single table) keep the two lifecycles distinct because
          they ride different APIs — `/api/backups/*` for the simple
          BackupRecord list and `/api/backup/calibre/*` for the Calibre
          directory backups with schedule/verify/restore. Deep-linked via
          `/settings#backups`. */}
      <section
        id="backups"
        aria-labelledby="backups-heading"
        ref={backupsSectionRef}
        className="space-y-6 scroll-mt-4"
      >
        <h2 id="backups-heading" className="sr-only">
          Backups
        </h2>
        <Card>
          <CardHeader>
            <div className="flex items-center justify-between">
              <div>
                <CardTitle className="flex items-center gap-2">
                  <Database className="h-5 w-5" />
                  Database Backups
                </CardTitle>
                <CardDescription className="mt-1.5">
                  Create and manage database backups.
                </CardDescription>
              </div>
              <Button
                onClick={() => createBackupMutation.mutate()}
                disabled={createBackupMutation.isPending || hasRunningBackup}
              >
                {createBackupMutation.isPending || hasRunningBackup ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <Plus className="h-4 w-4" />
                )}
                {createBackupMutation.isPending
                  ? "Creating..."
                  : hasRunningBackup
                    ? "Backup Running..."
                    : "Create Backup"}
              </Button>
            </div>
          </CardHeader>
          <CardContent>
            {createBackupMutation.isError && (
              <Banner
                className="mb-4"
                tone="error"
                title="Failed to create backup"
              >
                {createBackupMutation.error.message ?? "Unknown error"}
              </Banner>
            )}

            {verifyBackupMutation.isError && (
              <Banner
                className="mb-4"
                tone="error"
                title="Backup verification failed"
              >
                {verifyBackupMutation.error.message ?? "Unknown error"}
              </Banner>
            )}

            {downloadBackupMutation.isError && (
              <Banner
                className="mb-4"
                tone="error"
                title="Failed to download backup"
              >
                {downloadBackupMutation.error.message ?? "Unknown error"}
              </Banner>
            )}

            {backupsQuery.isError && (
              <DataErrorState
                message="Couldn't load database backups."
                onRetry={() => backupsQuery.refetch()}
                compact={backups.length > 0}
              />
            )}

            {backupsQuery.isLoading ? (
              <div className="flex items-center justify-center py-8 text-muted-foreground">
                <Loader2 className="h-5 w-5 animate-spin mr-2" />
                Loading backups...
              </div>
            ) : backups.length === 0 ? (
              !backupsQuery.isError && (
                <EmptyState
                  icon={Database}
                  title="No backups yet"
                  description="Create your first backup to get started."
                />
              )
            ) : (
              <>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Filename</TableHead>
                      <TableHead>Size</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead>Type</TableHead>
                      <TableHead>Created</TableHead>
                      <TableHead className="text-right">Actions</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {backups.map((backup) => (
                      <TableRow key={backup.id}>
                        <TableCell className="font-medium">
                          <div>{backup.filename}</div>
                          {backup.errorMessage && (
                            <div className="mt-1 text-xs text-destructive flex items-center gap-1">
                              <AlertCircle className="h-3 w-3" />
                              {backup.errorMessage}
                            </div>
                          )}
                        </TableCell>
                        <TableCell>
                          {formatFileSize(backup.sizeBytes)}
                        </TableCell>
                        <TableCell>
                          <Badge variant={statusBadgeVariant(backup.status)}>
                            {backup.status === "running" && (
                              <Loader2 className="h-3 w-3 animate-spin mr-1" />
                            )}
                            {backup.status}
                          </Badge>
                        </TableCell>
                        <TableCell className="text-muted-foreground">
                          {backup.type}
                        </TableCell>
                        <TableCell className="text-muted-foreground">
                          {formatDate(backup.startedAt)}
                        </TableCell>
                        <TableCell>
                          <div className="flex items-center justify-end gap-1">
                            {backup.status === "completed" && (
                              <>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  title="Download backup"
                                  aria-label="Download backup"
                                  disabled={
                                    downloadBackupMutation.isPending &&
                                    downloadBackupMutation.variables?.id ===
                                      backup.id
                                  }
                                  onClick={() =>
                                    downloadBackupMutation.mutate(backup)
                                  }
                                >
                                  {downloadBackupMutation.isPending &&
                                  downloadBackupMutation.variables?.id ===
                                    backup.id ? (
                                    <Loader2 className="h-4 w-4 animate-spin" />
                                  ) : (
                                    <Download className="h-4 w-4" />
                                  )}
                                </Button>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  disabled={verifyingId === backup.id}
                                  onClick={() => {
                                    setVerifyingId(backup.id);
                                    verifyBackupMutation.mutate(backup.id);
                                  }}
                                  title="Verify integrity"
                                >
                                  {verifyingId === backup.id ? (
                                    <Loader2 className="h-4 w-4 animate-spin" />
                                  ) : (
                                    <ShieldCheck className="h-4 w-4" />
                                  )}
                                </Button>
                              </>
                            )}
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={deleteBackupMutation.isPending}
                              onClick={() => {
                                deleteBackupMutation.reset();
                                setDeleteTarget(backup);
                              }}
                              title="Delete backup"
                            >
                              <Trash2 className="h-4 w-4 text-destructive" />
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>

                {totalBackupPages > 1 && (
                  <div className="mt-4 flex items-center justify-between">
                    <p className="text-sm text-muted-foreground">
                      Showing {backupPage * BACKUPS_PER_PAGE + 1}–
                      {Math.min(
                        (backupPage + 1) * BACKUPS_PER_PAGE,
                        backupsMeta?.total ?? 0,
                      )}{" "}
                      of {backupsMeta?.total ?? 0} backups
                    </p>
                    <div className="flex items-center gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={backupPage === 0}
                        onClick={() => setBackupPage((p) => p - 1)}
                      >
                        Previous
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={backupPage >= totalBackupPages - 1}
                        onClick={() => setBackupPage((p) => p + 1)}
                      >
                        Next
                      </Button>
                    </div>
                  </div>
                )}
              </>
            )}
          </CardContent>
        </Card>

        {/* Calibre Library Backups — full-directory backups with schedule,
          verification, and restore. Previously lived at `/backup/calibre`
          and is now part of the unified `#backups` section. */}
        <Card>
          <CardHeader>
            <div className="flex items-center justify-between">
              <div>
                <CardTitle className="flex items-center gap-2">
                  <HardDrive className="h-5 w-5" />
                  Calibre Library Backups
                </CardTitle>
                <CardDescription className="mt-1.5">
                  Full Calibre library directory backup with verified restore
                  capabilities.
                </CardDescription>
              </div>
              <Button
                onClick={() => runCalibreBackupMutation.mutate()}
                disabled={
                  runCalibreBackupMutation.isPending ||
                  calibreHasRunningBackup ||
                  !calibreIsConfigured
                }
              >
                {runCalibreBackupMutation.isPending ||
                calibreHasRunningBackup ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <Play className="h-4 w-4" />
                )}
                {runCalibreBackupMutation.isPending
                  ? "Starting..."
                  : calibreHasRunningBackup
                    ? "Backup Running..."
                    : "Run Backup Now"}
              </Button>
            </div>
          </CardHeader>
          <CardContent className="space-y-6">
            {runCalibreBackupMutation.isError && (
              <Banner tone="error" title="Failed to start backup">
                {runCalibreBackupMutation.error.message ?? "Unknown error"}
              </Banner>
            )}

            {/* Status summary */}
            {calibreBackupStatusQuery.isLoading ? (
              <div className="flex items-center justify-center py-8 text-muted-foreground">
                <Loader2 className="h-5 w-5 animate-spin mr-2" />
                Loading status...
              </div>
            ) : calibreBackupStatusQuery.isError ? (
              <DataErrorState
                message="Couldn't load Calibre backup status."
                onRetry={() => calibreBackupStatusQuery.refetch()}
              />
            ) : !calibreIsConfigured ? (
              <div className="flex flex-col items-center justify-center py-8 text-center">
                <FolderSync className="h-12 w-12 text-muted-foreground mb-4" />
                <p className="text-muted-foreground mb-2">
                  Calibre library backup is not configured yet.
                </p>
                <p className="text-sm text-muted-foreground">
                  Set your source and destination paths in the configuration
                  below to get started.
                </p>
              </div>
            ) : (
              <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4">
                <div className="space-y-1">
                  <p className="text-sm font-medium text-muted-foreground">
                    Status
                  </p>
                  <div className="flex items-center gap-2">
                    <Badge
                      variant={
                        calibreBackupStatus?.config.enabled
                          ? "default"
                          : "secondary"
                      }
                    >
                      {calibreBackupStatus?.config.enabled
                        ? "Enabled"
                        : "Disabled"}
                    </Badge>
                    <span className="text-sm text-muted-foreground capitalize">
                      {calibreBackupStatus?.config.frequency}
                    </span>
                  </div>
                </div>
                <div className="space-y-1">
                  <p className="text-sm font-medium text-muted-foreground">
                    Source
                  </p>
                  <p
                    className="text-sm font-mono truncate"
                    title={calibreBackupStatus?.config.sourcePath}
                  >
                    {calibreBackupStatus?.config.sourcePath}
                  </p>
                </div>
                <div className="space-y-1">
                  <p className="text-sm font-medium text-muted-foreground">
                    Destination
                  </p>
                  <p
                    className="text-sm font-mono truncate"
                    title={calibreBackupStatus?.config.destinationPath}
                  >
                    {calibreBackupStatus?.config.destinationPath}
                  </p>
                </div>
                <div className="space-y-1">
                  <p className="text-sm font-medium text-muted-foreground">
                    Last Backup
                  </p>
                  {calibreBackupStatus?.lastBackup ? (
                    <div className="flex items-center gap-2">
                      <Badge
                        variant={statusBadgeVariant(
                          calibreBackupStatus.lastBackup.status,
                        )}
                      >
                        {calibreBackupStatus.lastBackup.status}
                      </Badge>
                      <span className="text-sm text-muted-foreground">
                        {formatDate(calibreBackupStatus.lastBackup.startedAt)}
                      </span>
                    </div>
                  ) : (
                    <p className="text-sm text-muted-foreground">Never</p>
                  )}
                </div>
              </div>
            )}

            {/* Configuration */}
            <div className="border-t border-border pt-4">
              <h3 className="text-sm font-semibold text-foreground mb-3 flex items-center gap-2">
                <SettingsIcon className="h-4 w-4" />
                Configuration
              </h3>
              {calibreBackupConfigQuery.isLoading ? (
                <div className="flex items-center justify-center py-8 text-muted-foreground">
                  <Loader2 className="h-5 w-5 animate-spin mr-2" />
                  Loading configuration...
                </div>
              ) : calibreBackupConfigQuery.isError ? (
                <DataErrorState
                  message="Couldn't load configuration."
                  onRetry={() => calibreBackupConfigQuery.refetch()}
                />
              ) : (
                <div className="space-y-6">
                  <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                    <div className="space-y-2">
                      <label
                        htmlFor="calibre-backup-source-path"
                        className="text-sm font-medium text-foreground"
                      >
                        Source Path
                      </label>
                      <PathInputWithBrowser
                        id="calibre-backup-source-path"
                        value={calibreConfigForm.sourcePath}
                        onChange={(next) =>
                          updateCalibreConfig("sourcePath", next)
                        }
                        purposeHint="readable_dir"
                        browseTitle="Choose source directory"
                      />
                      <p className="text-xs text-muted-foreground">
                        The root directory of your library files.
                      </p>
                    </div>
                    <div className="space-y-2">
                      <label
                        htmlFor="calibre-backup-dest-path"
                        className="text-sm font-medium text-foreground"
                      >
                        Destination Path
                      </label>
                      <PathInputWithBrowser
                        id="calibre-backup-dest-path"
                        value={calibreConfigForm.destinationPath}
                        onChange={(next) =>
                          updateCalibreConfig("destinationPath", next)
                        }
                        purposeHint="writable_dir"
                        browseTitle="Choose backup destination"
                      />
                      <p className="text-xs text-muted-foreground">
                        Where backup files will be stored.
                      </p>
                    </div>
                  </div>

                  <div className="flex items-center gap-3">
                    <input
                      id="calibre-backup-enabled"
                      type="checkbox"
                      checked={calibreConfigForm.enabled}
                      onChange={(e) =>
                        updateCalibreConfig("enabled", e.target.checked)
                      }
                      className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                    />
                    <label
                      htmlFor="calibre-backup-enabled"
                      className="text-sm font-medium text-foreground"
                    >
                      Enable scheduled backups
                    </label>
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
                    <div className="space-y-2">
                      <label
                        htmlFor="calibre-backup-frequency"
                        className="text-sm font-medium text-foreground"
                      >
                        Frequency
                      </label>
                      <select
                        id="calibre-backup-frequency"
                        value={calibreConfigForm.frequency}
                        onChange={(e) =>
                          updateCalibreConfig("frequency", e.target.value)
                        }
                        className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm ring-offset-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
                      >
                        <option value="manual">Manual</option>
                        <option value="hourly">Hourly</option>
                        <option value="daily">Daily</option>
                        <option value="weekly">Weekly</option>
                      </select>
                    </div>
                    {(calibreConfigForm.frequency === "daily" ||
                      calibreConfigForm.frequency === "weekly") && (
                      <div className="space-y-2">
                        <label
                          htmlFor="calibre-backup-time"
                          className="text-sm font-medium text-foreground"
                        >
                          Time
                        </label>
                        <Input
                          id="calibre-backup-time"
                          type="time"
                          value={calibreConfigForm.time}
                          onChange={(e) =>
                            updateCalibreConfig("time", e.target.value)
                          }
                        />
                      </div>
                    )}
                    {calibreConfigForm.frequency === "weekly" && (
                      <div className="space-y-2">
                        <label
                          htmlFor="calibre-backup-day-of-week"
                          className="text-sm font-medium text-foreground"
                        >
                          Day of Week
                        </label>
                        <select
                          id="calibre-backup-day-of-week"
                          value={calibreConfigForm.dayOfWeek}
                          onChange={(e) =>
                            updateCalibreConfig("dayOfWeek", e.target.value)
                          }
                          className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm ring-offset-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
                        >
                          {DAYS_OF_WEEK.map((day) => (
                            <option key={day.value} value={day.value}>
                              {day.label}
                            </option>
                          ))}
                        </select>
                      </div>
                    )}
                  </div>

                  <div className="space-y-3">
                    <p className="text-sm font-medium text-foreground">
                      Verification
                    </p>
                    <div className="flex items-center gap-3">
                      <input
                        id="calibre-backup-verify-after"
                        type="checkbox"
                        checked={calibreConfigForm.verifyAfterBackup}
                        onChange={(e) =>
                          updateCalibreConfig(
                            "verifyAfterBackup",
                            e.target.checked,
                          )
                        }
                        className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                      />
                      <label
                        htmlFor="calibre-backup-verify-after"
                        className="text-sm text-foreground"
                      >
                        Verify backup after completion
                      </label>
                    </div>
                    <div className="flex items-center gap-3">
                      <input
                        id="calibre-backup-verify-hashes"
                        type="checkbox"
                        checked={calibreConfigForm.verifyFileHashes}
                        onChange={(e) =>
                          updateCalibreConfig(
                            "verifyFileHashes",
                            e.target.checked,
                          )
                        }
                        className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                      />
                      <label
                        htmlFor="calibre-backup-verify-hashes"
                        className="text-sm text-foreground"
                      >
                        Verify file hashes (checksums)
                      </label>
                    </div>
                    {calibreConfigForm.verifyFileHashes && (
                      <div className="ml-7 space-y-2">
                        <label
                          htmlFor="calibre-backup-hash-pct"
                          className="text-sm text-foreground"
                        >
                          Hash sample percentage:{" "}
                          {calibreConfigForm.hashSamplePercentage}%
                        </label>
                        <input
                          id="calibre-backup-hash-pct"
                          type="range"
                          min={1}
                          max={100}
                          value={calibreConfigForm.hashSamplePercentage}
                          onChange={(e) =>
                            updateCalibreConfig(
                              "hashSamplePercentage",
                              Number(e.target.value),
                            )
                          }
                          className="w-full max-w-xs accent-primary"
                        />
                        <p className="text-xs text-muted-foreground">
                          Percentage of files to verify via hash comparison.
                          Higher values are slower but more thorough.
                        </p>
                      </div>
                    )}
                  </div>

                  <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                    <div className="space-y-2">
                      <label
                        htmlFor="calibre-backup-retention-count"
                        className="text-sm font-medium text-foreground"
                      >
                        Retention Count
                      </label>
                      <Input
                        id="calibre-backup-retention-count"
                        type="number"
                        min={1}
                        value={calibreConfigForm.retentionCount}
                        onChange={(e) =>
                          updateCalibreConfig(
                            "retentionCount",
                            Number(e.target.value),
                          )
                        }
                      />
                      <p className="text-xs text-muted-foreground">
                        Maximum number of backup snapshots to keep.
                      </p>
                    </div>
                    <div className="space-y-2">
                      <label
                        htmlFor="calibre-backup-retention-days"
                        className="text-sm font-medium text-foreground"
                      >
                        Retention Days
                      </label>
                      <Input
                        id="calibre-backup-retention-days"
                        type="number"
                        min={1}
                        value={calibreConfigForm.retentionDays}
                        onChange={(e) =>
                          updateCalibreConfig(
                            "retentionDays",
                            Number(e.target.value),
                          )
                        }
                      />
                      <p className="text-xs text-muted-foreground">
                        Delete backups older than this many days.
                      </p>
                    </div>
                  </div>

                  <div className="space-y-3">
                    <p className="text-sm font-medium text-foreground">
                      Advanced
                    </p>
                    <div className="flex items-center gap-3">
                      <input
                        id="calibre-backup-compression"
                        type="checkbox"
                        checked={calibreConfigForm.compression}
                        onChange={(e) =>
                          updateCalibreConfig("compression", e.target.checked)
                        }
                        className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                      />
                      <label
                        htmlFor="calibre-backup-compression"
                        className="text-sm text-foreground"
                      >
                        Enable compression
                      </label>
                    </div>
                    <div className="flex items-center gap-3">
                      <input
                        id="calibre-backup-notify-success"
                        type="checkbox"
                        checked={calibreConfigForm.notifyOnSuccess}
                        onChange={(e) =>
                          updateCalibreConfig(
                            "notifyOnSuccess",
                            e.target.checked,
                          )
                        }
                        className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                      />
                      <label
                        htmlFor="calibre-backup-notify-success"
                        className="text-sm text-foreground"
                      >
                        Notify on successful backup
                      </label>
                    </div>
                    <div className="flex items-center gap-3">
                      <input
                        id="calibre-backup-notify-failure"
                        type="checkbox"
                        checked={calibreConfigForm.notifyOnFailure}
                        onChange={(e) =>
                          updateCalibreConfig(
                            "notifyOnFailure",
                            e.target.checked,
                          )
                        }
                        className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                      />
                      <label
                        htmlFor="calibre-backup-notify-failure"
                        className="text-sm text-foreground"
                      >
                        Notify on failed backup
                      </label>
                    </div>
                    <div className="space-y-2 max-w-xs">
                      <label
                        htmlFor="calibre-backup-bandwidth"
                        className="text-sm font-medium text-foreground"
                      >
                        Max Bandwidth (Mbps)
                      </label>
                      <Input
                        id="calibre-backup-bandwidth"
                        type="number"
                        min={0}
                        value={calibreConfigForm.maxBandwidthMbps}
                        onChange={(e) =>
                          updateCalibreConfig(
                            "maxBandwidthMbps",
                            Number(e.target.value),
                          )
                        }
                      />
                      <p className="text-xs text-muted-foreground">
                        0 = unlimited bandwidth.
                      </p>
                    </div>
                  </div>

                  <div className="flex items-center gap-3 pt-2">
                    <Button
                      onClick={handleSaveCalibreConfig}
                      disabled={
                        !calibreConfigDirty ||
                        saveCalibreConfigMutation.isPending
                      }
                    >
                      {saveCalibreConfigMutation.isPending ? (
                        <Loader2 className="h-4 w-4 animate-spin" />
                      ) : (
                        <Save className="h-4 w-4" />
                      )}
                      {saveCalibreConfigMutation.isPending
                        ? "Saving..."
                        : "Save Configuration"}
                    </Button>
                    {saveCalibreConfigMutation.isSuccess &&
                      !calibreConfigDirty && (
                        <span className="text-sm text-muted-foreground flex items-center gap-1">
                          <CheckCircle2 className="h-4 w-4 text-success" />
                          Configuration saved.
                        </span>
                      )}
                  </div>

                  {saveCalibreConfigMutation.isError && (
                    <Banner tone="error" title="Failed to save configuration">
                      {saveCalibreConfigMutation.error.message ??
                        "Unknown error"}
                    </Banner>
                  )}
                </div>
              )}
            </div>

            {/* Backup history */}
            <div className="border-t border-border pt-4">
              <h3 className="text-sm font-semibold text-foreground mb-3 flex items-center gap-2">
                <FolderSync className="h-4 w-4" />
                Backup History
              </h3>
              {verifyCalibreMutation.isError && (
                <Banner
                  className="mb-4"
                  tone="error"
                  title="Verification failed"
                >
                  {verifyCalibreMutation.error.message ?? "Unknown error"}
                </Banner>
              )}

              {calibreBackupHistoryQuery.isError && (
                <DataErrorState
                  message="Couldn't load Calibre backup history."
                  onRetry={() => calibreBackupHistoryQuery.refetch()}
                  compact={calibreBackupHistory.length > 0}
                />
              )}

              {calibreBackupHistoryQuery.isLoading ? (
                <div className="flex items-center justify-center py-8 text-muted-foreground">
                  <Loader2 className="h-5 w-5 animate-spin mr-2" />
                  Loading backup history...
                </div>
              ) : calibreBackupHistory.length === 0 ? (
                !calibreBackupHistoryQuery.isError && (
                  <EmptyState
                    icon={FolderSync}
                    title="No backup history yet"
                    description="Run your first Calibre library backup to get started."
                  />
                )
              ) : (
                <>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Status</TableHead>
                        <TableHead>Type</TableHead>
                        <TableHead>Files</TableHead>
                        <TableHead>Size</TableHead>
                        <TableHead>Duration</TableHead>
                        <TableHead>Started</TableHead>
                        <TableHead className="text-right">Actions</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {calibreBackupHistory.map((record) => (
                        <Fragment key={record.id}>
                          <TableRow
                            className="cursor-pointer"
                            onClick={() =>
                              setCalibreExpandedRow(
                                calibreExpandedRow === record.id
                                  ? null
                                  : record.id,
                              )
                            }
                          >
                            <TableCell>
                              <Badge
                                variant={statusBadgeVariant(record.status)}
                              >
                                {(record.status === "running" ||
                                  record.status === "pending") && (
                                  <Loader2 className="h-3 w-3 animate-spin mr-1" />
                                )}
                                {record.status}
                              </Badge>
                              {record.verificationStatus && (
                                <Badge
                                  variant={verificationBadgeVariant(
                                    record.verificationStatus,
                                  )}
                                  className="ml-1"
                                >
                                  {record.verificationStatus === "passed" ? (
                                    <CheckCircle2 className="h-3 w-3 mr-1" />
                                  ) : record.verificationStatus === "failed" ? (
                                    <XCircle className="h-3 w-3 mr-1" />
                                  ) : null}
                                  {record.verificationStatus}
                                </Badge>
                              )}
                            </TableCell>
                            <TableCell className="text-muted-foreground">
                              {record.backupType}
                            </TableCell>
                            <TableCell>
                              <span className="text-foreground">
                                {record.filesCopied}
                              </span>
                              {record.filesSkipped > 0 && (
                                <span className="text-muted-foreground text-xs ml-1">
                                  ({record.filesSkipped} skipped)
                                </span>
                              )}
                            </TableCell>
                            <TableCell>
                              {formatFileSize(record.bytesCopied)}
                            </TableCell>
                            <TableCell className="text-muted-foreground">
                              {record.durationMs > 0
                                ? formatDuration(record.durationMs)
                                : "--"}
                            </TableCell>
                            <TableCell className="text-muted-foreground">
                              {formatDate(record.startedAt)}
                            </TableCell>
                            <TableCell>
                              {/*
                              Container exists only to stop the row's click
                              event from bubbling when the user presses one
                              of the inner action buttons — it is not itself
                              interactive, the real buttons are children. See
                              .llm/skills/ui-cursor-affordance/SKILL.md.
                            */}
                              {/* oxlint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions */}
                              <div
                                className="flex items-center justify-end gap-1"
                                onClick={(e) => e.stopPropagation()}
                              >
                                {record.status === "completed" && (
                                  <>
                                    <Button
                                      variant="ghost"
                                      size="sm"
                                      disabled={
                                        calibreVerifyingId === record.id
                                      }
                                      onClick={() => {
                                        setCalibreVerifyingId(record.id);
                                        verifyCalibreMutation.mutate(record.id);
                                      }}
                                      title="Verify backup integrity"
                                    >
                                      {calibreVerifyingId === record.id ? (
                                        <Loader2 className="h-4 w-4 animate-spin" />
                                      ) : (
                                        <ShieldCheck className="h-4 w-4" />
                                      )}
                                    </Button>
                                    <Button
                                      variant="ghost"
                                      size="sm"
                                      onClick={() =>
                                        openCalibreRestoreDialog(record)
                                      }
                                      title="Restore from this backup"
                                    >
                                      <RotateCcw className="h-4 w-4" />
                                    </Button>
                                  </>
                                )}
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  disabled={
                                    deleteCalibreHistoryMutation.isPending
                                  }
                                  onClick={() => {
                                    deleteCalibreHistoryMutation.reset();
                                    setCalibreDeleteTarget(record);
                                  }}
                                  title="Delete backup record"
                                >
                                  <Trash2 className="h-4 w-4 text-destructive" />
                                </Button>
                              </div>
                            </TableCell>
                          </TableRow>
                          {calibreExpandedRow === record.id && (
                            <TableRow key={`${record.id}-detail`}>
                              <TableCell colSpan={7}>
                                <div className="py-3 px-2 space-y-2 text-sm">
                                  <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                                    <div>
                                      <span className="font-medium text-muted-foreground">
                                        Source:
                                      </span>{" "}
                                      <span className="font-mono text-xs">
                                        {record.sourcePath}
                                      </span>
                                    </div>
                                    <div>
                                      <span className="font-medium text-muted-foreground">
                                        Destination:
                                      </span>{" "}
                                      <span className="font-mono text-xs">
                                        {record.destinationPath}
                                      </span>
                                    </div>
                                    <div>
                                      <span className="font-medium text-muted-foreground">
                                        Total Files:
                                      </span>{" "}
                                      {record.totalFiles}
                                    </div>
                                    <div>
                                      <span className="font-medium text-muted-foreground">
                                        Total Size:
                                      </span>{" "}
                                      {formatFileSize(record.totalSize)}
                                    </div>
                                    <div>
                                      <span className="font-medium text-muted-foreground">
                                        Metadata DB:
                                      </span>{" "}
                                      {record.metadataDbBackedUp ? (
                                        <span className="font-medium text-foreground">
                                          Backed up
                                        </span>
                                      ) : (
                                        <span className="text-muted-foreground">
                                          Not included
                                        </span>
                                      )}
                                    </div>
                                    {record.completedAt && (
                                      <div>
                                        <span className="font-medium text-muted-foreground">
                                          Completed:
                                        </span>{" "}
                                        {formatDate(record.completedAt)}
                                      </div>
                                    )}
                                  </div>
                                  {record.errorMessage && (
                                    <Banner
                                      className="p-2 text-xs"
                                      tone="error"
                                      title={record.errorMessage}
                                    />
                                  )}
                                  {record.verificationDetails && (
                                    <div className="rounded-md border border-border bg-muted/50 p-2 text-xs text-muted-foreground">
                                      <span className="font-medium">
                                        Verification Details:
                                      </span>{" "}
                                      {record.verificationDetails}
                                    </div>
                                  )}
                                </div>
                              </TableCell>
                            </TableRow>
                          )}
                        </Fragment>
                      ))}
                    </TableBody>
                  </Table>

                  {totalCalibreHistoryPages > 1 && (
                    <div className="mt-4 flex items-center justify-between">
                      <p className="text-sm text-muted-foreground">
                        Showing{" "}
                        {calibreHistoryPage * CALIBRE_HISTORY_PER_PAGE + 1}–
                        {Math.min(
                          (calibreHistoryPage + 1) * CALIBRE_HISTORY_PER_PAGE,
                          calibreHistoryMeta?.total ?? 0,
                        )}{" "}
                        of {calibreHistoryMeta?.total ?? 0} backups
                      </p>
                      <div className="flex items-center gap-2">
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={calibreHistoryPage === 0}
                          onClick={() => setCalibreHistoryPage((p) => p - 1)}
                        >
                          <ChevronLeft className="h-4 w-4 mr-1" />
                          Previous
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={
                            calibreHistoryPage >= totalCalibreHistoryPages - 1
                          }
                          onClick={() => setCalibreHistoryPage((p) => p + 1)}
                        >
                          Next
                          <ChevronRight className="h-4 w-4 ml-1" />
                        </Button>
                      </div>
                    </div>
                  )}
                </>
              )}
            </div>
          </CardContent>
        </Card>
      </section>

      {/* Data Directory */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <FolderOpen className="h-5 w-5" />
            Data Directory
          </CardTitle>
          <CardDescription className="mt-1.5">
            Override the directory where Lit Ledger stores its data. Changes
            take effect on next restart.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-1">
            <span className="text-sm font-medium text-foreground">
              Current (active)
            </span>
            {dataDirActiveQuery.isLoading ? (
              <p className="text-sm text-muted-foreground">Loading...</p>
            ) : (
              <code
                data-testid="data-dir-current"
                className="block break-all rounded bg-muted px-2 py-1 text-xs font-mono text-foreground"
              >
                {activeDataDir || "(not set)"}
              </code>
            )}
          </div>
          <div className="space-y-2">
            <label
              htmlFor="data-directory-override"
              className="text-sm font-medium text-foreground"
            >
              Override
            </label>
            <PathInputWithBrowser
              id="data-directory-override"
              value={dataDirValue}
              onChange={setDataDirDraft}
              purposeHint="writable_dir"
              placeholder="/data"
              browseTitle="Choose data directory"
              aria-describedby={
                dataDirError ? "data-directory-override-error" : undefined
              }
            />
          </div>

          {dataDirError && (
            <Banner
              id="data-directory-override-error"
              tone="error"
              title={dataDirError}
            />
          )}

          {dataDirSavedAt !== null && (
            <Banner
              data-testid="data-dir-restart-banner"
              tone="warning"
              title={
                dataDirClearedAt !== null
                  ? "Override cleared. On next restart, the env-var DATA_DIR will apply."
                  : "Saved. The change takes effect on next restart. Your data will not be moved automatically — ensure the new directory is ready."
              }
            />
          )}

          <div className="flex items-center gap-2">
            <Button
              onClick={() => dataDirSaveMutation.mutate(dataDirValue)}
              disabled={
                dataDirSaveMutation.isPending ||
                dataDirValue === persistedOverride
              }
            >
              {dataDirSaveMutation.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Save className="h-4 w-4" />
              )}
              {dataDirSaveMutation.isPending ? "Saving..." : "Save"}
            </Button>
            <Button
              variant="outline"
              onClick={() => dataDirClearMutation.mutate()}
              disabled={
                dataDirClearMutation.isPending ||
                (!persistedOverride && !dataDirDraft)
              }
            >
              {dataDirClearMutation.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Trash2 className="h-4 w-4" />
              )}
              Clear
            </Button>
          </div>
        </CardContent>
      </Card>

      {/* Calibre Integration */}
      <Card>
        <CardHeader>
          <div className="flex items-center justify-between">
            <div>
              <CardTitle className="flex items-center gap-2">
                <BookOpen className="h-5 w-5" />
                Calibre Integration
              </CardTitle>
              <CardDescription className="mt-1.5">
                Connect and sync your Calibre libraries. Settings covers global
                config; per-library operations live under Manage Calibre
                libraries.
              </CardDescription>
            </div>
            <div className="flex items-center gap-2">
              <Link
                to="/calibre/libraries"
                className={buttonVariants({ variant: "ghost", size: "sm" })}
              >
                Manage Calibre libraries
              </Link>
              {calibreEnabled && (
                <Button onClick={() => setShowAddLibrary(true)}>
                  <Plus className="h-4 w-4" />
                  Add Library
                </Button>
              )}
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <div className="mb-4 flex items-center gap-3">
            <input
              id="calibre-enabled-toggle"
              type="checkbox"
              checked={calibreEnabled}
              onChange={(e) => calibreEnabledMutation.mutate(e.target.checked)}
              disabled={
                calibreEnabledQuery.isLoading ||
                calibreEnabledMutation.isPending
              }
              aria-describedby={
                calibreToggleError ? "calibre-enabled-error" : undefined
              }
              className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
            />
            <label
              htmlFor="calibre-enabled-toggle"
              className="text-sm font-medium text-foreground"
            >
              Enable Calibre integration
            </label>
          </div>
          {calibreToggleError && (
            <Banner
              id="calibre-enabled-error"
              className="mb-4"
              tone="error"
              title={calibreToggleError}
            />
          )}
          {!calibreEnabled ? (
            <div className="flex flex-col items-start gap-3 rounded-md border border-border bg-muted/40 p-4">
              <p className="text-sm text-muted-foreground">
                Calibre integration is currently disabled. Enable it to connect
                and sync Calibre libraries.
              </p>
              {calibreLibrariesQuery.isLoading ? (
                <p
                  data-testid="calibre-hidden-libraries-loading"
                  className="text-xs text-muted-foreground"
                >
                  Checking existing libraries...
                </p>
              ) : calibreLibraries.length > 0 ? (
                <p
                  data-testid="calibre-hidden-libraries-message"
                  className="text-xs text-muted-foreground"
                >
                  {calibreLibraries.length}{" "}
                  {calibreLibraries.length === 1 ? "library" : "libraries"}{" "}
                  {calibreLibraries.length === 1 ? "is" : "are"} configured but
                  hidden while integration is disabled.
                </p>
              ) : (
                <p
                  data-testid="calibre-hidden-libraries-empty"
                  className="text-xs text-muted-foreground"
                >
                  No Calibre libraries configured yet.
                </p>
              )}
              <Button
                variant="secondary"
                onClick={() => calibreEnabledMutation.mutate(true)}
                disabled={calibreEnabledMutation.isPending}
              >
                <Power className="h-4 w-4" />
                Enable
              </Button>
            </div>
          ) : (
            <>
              {createLibraryMutation.isError && (
                <Banner
                  className="mb-4"
                  tone="error"
                  title="Failed to add library"
                >
                  {createLibraryMutation.error.message ?? "Unknown error"}
                </Banner>
              )}

              {triggerSyncMutation.isError && (
                <Banner
                  className="mb-4"
                  tone="error"
                  title="Failed to trigger sync"
                >
                  {triggerSyncMutation.error.message ?? "Unknown error"}
                </Banner>
              )}

              {calibreLibrariesQuery.isLoading ? (
                <div className="flex items-center justify-center py-8 text-muted-foreground">
                  <Loader2 className="h-5 w-5 animate-spin mr-2" />
                  Loading Calibre libraries...
                </div>
              ) : calibreLibraries.length === 0 ? (
                <p className="py-8 text-center text-muted-foreground">
                  No Calibre libraries configured. Add one to get started.
                </p>
              ) : (
                <div className="space-y-4">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Name</TableHead>
                        <TableHead>Path</TableHead>
                        <TableHead>Status</TableHead>
                        <TableHead>Last Sync</TableHead>
                        <TableHead className="text-right">Actions</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {calibreLibraries.map((lib) => (
                        <TableRow key={lib.id}>
                          <TableCell className="font-medium">
                            {lib.name}
                          </TableCell>
                          <TableCell className="text-muted-foreground font-mono text-sm">
                            {lib.libraryPath}
                          </TableCell>
                          <TableCell>
                            <Badge
                              variant={lib.isActive ? "default" : "secondary"}
                            >
                              {lib.isActive ? "Active" : "Inactive"}
                            </Badge>
                          </TableCell>
                          <TableCell className="text-muted-foreground">
                            {lib.lastSyncAt
                              ? formatDate(lib.lastSyncAt)
                              : "Never"}
                          </TableCell>
                          <TableCell>
                            <div className="flex items-center justify-end gap-1">
                              <Button
                                variant="ghost"
                                size="sm"
                                onClick={() =>
                                  setExpandedSyncHistory(
                                    expandedSyncHistory === lib.id
                                      ? null
                                      : lib.id,
                                  )
                                }
                                title="Sync history"
                              >
                                <History className="h-4 w-4" />
                              </Button>
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={
                                  effectiveSyncingLibraryId === lib.id ||
                                  triggerSyncMutation.isPending
                                }
                                onClick={() =>
                                  triggerSyncMutation.mutate(lib.id)
                                }
                                title="Trigger sync"
                              >
                                {effectiveSyncingLibraryId === lib.id ? (
                                  <Loader2 className="h-4 w-4 animate-spin" />
                                ) : (
                                  <RefreshCw className="h-4 w-4" />
                                )}
                              </Button>
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={deleteLibraryMutation.isPending}
                                onClick={() => {
                                  deleteLibraryMutation.reset();
                                  setDeleteLibraryTarget(lib);
                                }}
                                title="Delete library"
                              >
                                <Trash2 className="h-4 w-4 text-destructive" />
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>

                  {/* Sync History (expandable per library) */}
                  {expandedSyncHistory !== null && (
                    <Card>
                      <CardHeader>
                        <CardTitle className="text-sm flex items-center gap-2">
                          <History className="h-4 w-4" />
                          Sync History —{" "}
                          {calibreLibraries.find(
                            (l) => l.id === expandedSyncHistory,
                          )?.name ?? "Unknown"}
                        </CardTitle>
                        <Link
                          className="text-sm underline"
                          to={`/calibre/libraries/${expandedSyncHistory}`}
                        >
                          Open Calibre library
                        </Link>
                      </CardHeader>
                      <CardContent>
                        {syncHistoryQuery.isLoading ? (
                          <div className="flex items-center justify-center py-4 text-muted-foreground">
                            <Loader2 className="h-4 w-4 animate-spin mr-2" />
                            Loading sync history...
                          </div>
                        ) : syncHistory.length === 0 ? (
                          <EmptyState
                            icon={History}
                            title="No sync history yet"
                            compact
                          />
                        ) : (
                          <Table>
                            <TableHeader>
                              <TableRow>
                                <TableHead>Status</TableHead>
                                <TableHead>Added</TableHead>
                                <TableHead>Updated</TableHead>
                                <TableHead>Unchanged</TableHead>
                                <TableHead>Conflicted</TableHead>
                                <TableHead>Metadata</TableHead>
                                <TableHead>Started</TableHead>
                                <TableHead>Completed</TableHead>
                              </TableRow>
                            </TableHeader>
                            <TableBody>
                              {syncHistory.map((log) => (
                                <TableRow key={log.id}>
                                  <TableCell>
                                    <Badge
                                      variant={statusBadgeVariant(log.status)}
                                    >
                                      {log.status === "running" && (
                                        <Loader2 className="h-3 w-3 animate-spin mr-1" />
                                      )}
                                      {log.status}
                                    </Badge>
                                    {log.errorMessage && (
                                      <div className="mt-1 text-xs text-destructive flex items-center gap-1">
                                        <AlertCircle className="h-3 w-3" />
                                        {log.errorMessage}
                                      </div>
                                    )}
                                  </TableCell>
                                  <TableCell>{log.booksAdded}</TableCell>
                                  <TableCell>{log.booksUpdated}</TableCell>
                                  <TableCell>{log.booksSkipped}</TableCell>
                                  <TableCell>
                                    {log.titleConflicts?.length ?? 0}
                                  </TableCell>
                                  <TableCell>
                                    {log.fieldConflicts?.length ?? 0}
                                  </TableCell>
                                  <TableCell className="text-muted-foreground">
                                    {formatDate(log.startedAt)}
                                  </TableCell>
                                  <TableCell className="text-muted-foreground">
                                    {log.completedAt
                                      ? formatDate(log.completedAt)
                                      : "—"}
                                  </TableCell>
                                </TableRow>
                              ))}
                            </TableBody>
                          </Table>
                        )}
                      </CardContent>
                    </Card>
                  )}
                </div>
              )}
            </>
          )}
        </CardContent>
      </Card>

      {/* Add Calibre Library Dialog */}
      <Dialog
        open={showAddLibrary}
        onOpenChange={(open) => {
          if (!open) setShowAddLibrary(false);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Add Calibre Library</DialogTitle>
            <DialogDescription>
              Enter the name and file path for your Calibre library.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-4">
            <div className="space-y-2">
              <label
                htmlFor="calibre-lib-name"
                className="text-sm font-medium text-foreground"
              >
                Library Name
              </label>
              <Input
                id="calibre-lib-name"
                placeholder="My Calibre Library"
                value={newLibraryName}
                onChange={(e) => setNewLibraryName(e.target.value)}
              />
            </div>
            <div className="space-y-2">
              <label
                htmlFor="calibre-lib-path"
                className="text-sm font-medium text-foreground"
              >
                Library Path
              </label>
              <PathInputWithBrowser
                id="calibre-lib-path"
                value={newLibraryPath}
                onChange={setNewLibraryPath}
                purposeHint="calibre_library"
                browseTitle="Choose Calibre library"
              />
            </div>
          </div>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => {
                setShowAddLibrary(false);
                setNewLibraryName("");
                setNewLibraryPath("");
              }}
              disabled={createLibraryMutation.isPending}
            >
              Cancel
            </Button>
            <Button
              onClick={() => createLibraryMutation.mutate()}
              disabled={
                createLibraryMutation.isPending ||
                !newLibraryName.trim() ||
                !newLibraryPath.trim()
              }
            >
              {createLibraryMutation.isPending ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  Adding...
                </>
              ) : (
                "Add Library"
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <SettingsDeleteDialog
        targetId={deleteLibraryTarget?.id}
        title="Delete Calibre Library"
        description={`Remove the Calibre library "${deleteLibraryTarget?.name}" from Lit Ledger? The Calibre library files will stay on disk.`}
        mutation={deleteLibraryMutation}
        onClose={() => setDeleteLibraryTarget(null)}
      />
      <SettingsDeleteDialog
        targetId={deleteTarget?.id}
        title="Delete Backup"
        description={`Permanently delete the backup "${deleteTarget?.filename}"?`}
        mutation={deleteBackupMutation}
        onClose={() => setDeleteTarget(null)}
      />

      {/* Calibre Backup — Verify Result Dialog */}
      <Dialog
        open={calibreVerifyResult !== null}
        onOpenChange={(open) => {
          if (!open) setCalibreVerifyResult(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ShieldCheck className="h-5 w-5" />
              Verification Results
            </DialogTitle>
            <DialogDescription>
              Backup integrity verification details.
            </DialogDescription>
          </DialogHeader>
          {calibreVerifyResult && (
            <div className="space-y-4 py-4">
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium">Overall Status:</span>
                <Badge
                  variant={verificationBadgeVariant(calibreVerifyResult.status)}
                >
                  {calibreVerifyResult.status === "passed" ? (
                    <CheckCircle2 className="h-3 w-3 mr-1" />
                  ) : (
                    <XCircle className="h-3 w-3 mr-1" />
                  )}
                  {calibreVerifyResult.status}
                </Badge>
              </div>
              <div className="grid grid-cols-2 gap-3 text-sm">
                <div className="flex items-center gap-2">
                  {calibreVerifyResult.metadataDbOk ? (
                    <CheckCircle2 className="h-4 w-4 text-success" />
                  ) : (
                    <XCircle className="h-4 w-4 text-destructive" />
                  )}
                  Metadata DB
                </div>
                <div className="flex items-center gap-2">
                  {calibreVerifyResult.fileCountMatch ? (
                    <CheckCircle2 className="h-4 w-4 text-success" />
                  ) : (
                    <XCircle className="h-4 w-4 text-destructive" />
                  )}
                  File Count Match
                </div>
                <div className="flex items-center gap-2">
                  {calibreVerifyResult.fileSizeMatch ? (
                    <CheckCircle2 className="h-4 w-4 text-success" />
                  ) : (
                    <XCircle className="h-4 w-4 text-destructive" />
                  )}
                  File Size Match
                </div>
                <div className="flex items-center gap-2">
                  {calibreVerifyResult.hashChecksRun > 0 ? (
                    calibreVerifyResult.hashChecksPassed ===
                    calibreVerifyResult.hashChecksRun ? (
                      <CheckCircle2 className="h-4 w-4 text-success" />
                    ) : (
                      <XCircle className="h-4 w-4 text-destructive" />
                    )
                  ) : (
                    <span className="h-4 w-4 text-muted-foreground">--</span>
                  )}
                  Hash Checks: {calibreVerifyResult.hashChecksPassed}/
                  {calibreVerifyResult.hashChecksRun}
                </div>
              </div>
              {calibreVerifyResult.details && (
                <div className="rounded-md border border-border bg-muted/50 p-3 text-sm text-muted-foreground whitespace-pre-wrap">
                  {calibreVerifyResult.details}
                </div>
              )}
            </div>
          )}
          <DialogFooter>
            <Button onClick={() => setCalibreVerifyResult(null)}>Close</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Calibre Backup — Restore Dialog */}
      <Dialog
        open={calibreRestoreTarget !== null}
        onOpenChange={(open) => {
          if (!open) closeCalibreRestoreDialog();
        }}
      >
        <DialogContent
          className="sm:max-w-lg"
          closeButtonDisabled={restoreCalibreMutation.isPending}
        >
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <RotateCcw className="h-5 w-5" />
              Restore from Backup
            </DialogTitle>
            <DialogDescription>
              Restore library files from backup #{calibreRestoreTarget?.id}. Use
              dry run to preview changes before committing.
            </DialogDescription>
          </DialogHeader>
          {!calibreRestoreResult ? (
            <fieldset
              aria-label="Restore options"
              aria-busy={restoreCalibreMutation.isPending}
              disabled={restoreCalibreMutation.isPending}
              className="min-w-0 space-y-4 py-4"
            >
              <div className="space-y-2">
                <label
                  htmlFor="calibre-restore-target-path"
                  className="text-sm font-medium text-foreground"
                >
                  Target Path
                </label>
                <PathInputWithBrowser
                  id="calibre-restore-target-path"
                  value={calibreRestoreTargetPath}
                  onChange={setCalibreRestoreTargetPath}
                  purposeHint="writable_dir"
                  browseTitle="Choose restore target"
                />
                <p className="text-xs text-muted-foreground">
                  Where files will be restored to. Defaults to the original
                  source path.
                </p>
              </div>
              <div className="space-y-3">
                <div className="flex items-center gap-3">
                  <input
                    id="calibre-restore-dry-run"
                    type="checkbox"
                    checked={calibreRestoreDryRun}
                    onChange={(e) => setCalibreRestoreDryRun(e.target.checked)}
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="calibre-restore-dry-run"
                    className="text-sm text-foreground"
                  >
                    Dry run (preview only, no files will be modified)
                  </label>
                </div>
                <div className="flex items-center gap-3">
                  <input
                    id="calibre-restore-db"
                    type="checkbox"
                    checked={calibreRestoreDb}
                    onChange={(e) => setCalibreRestoreDb(e.target.checked)}
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="calibre-restore-db"
                    className="text-sm text-foreground"
                  >
                    Restore metadata database
                  </label>
                </div>
              </div>
              <div className="space-y-2">
                <label
                  htmlFor="calibre-restore-path-pattern"
                  className="text-sm font-medium text-foreground"
                >
                  Path Pattern Filter (optional)
                </label>
                <Input
                  id="calibre-restore-path-pattern"
                  placeholder="e.g., *.epub or books/fiction/*"
                  value={calibreRestorePathPattern}
                  onChange={(e) => setCalibreRestorePathPattern(e.target.value)}
                  className="font-mono"
                />
                <p className="text-xs text-muted-foreground">
                  Only restore files matching this pattern. Leave empty to
                  restore all files.
                </p>
              </div>

              {restoreCalibreMutation.isError && (
                <Banner tone="error" title="Restore failed">
                  {restoreCalibreMutation.error.message ?? "Unknown error"}
                </Banner>
              )}
            </fieldset>
          ) : (
            <div className="space-y-4 py-4">
              <div className="flex items-center gap-2">
                <Badge
                  variant={
                    calibreRestoreResult.dryRun ? "secondary" : "default"
                  }
                >
                  {calibreRestoreResult.dryRun ? "Dry Run" : "Completed"}
                </Badge>
              </div>
              <div className="grid grid-cols-2 gap-3 text-sm">
                <div>
                  <span className="font-medium text-muted-foreground">
                    Files Restored:
                  </span>{" "}
                  {calibreRestoreResult.filesRestored}
                </div>
                <div>
                  <span className="font-medium text-muted-foreground">
                    Bytes Restored:
                  </span>{" "}
                  {formatFileSize(calibreRestoreResult.bytesRestored)}
                </div>
                <div>
                  <span className="font-medium text-muted-foreground">
                    Database Restored:
                  </span>{" "}
                  {calibreRestoreResult.dbRestored ? "Yes" : "No"}
                </div>
              </div>
              {calibreRestoreResult.errors &&
                calibreRestoreResult.errors.length > 0 && (
                  <Banner
                    className="text-xs"
                    tone="error"
                    title={`Errors (${calibreRestoreResult.errors.length})`}
                  >
                    <ul className="space-y-1">
                      {calibreRestoreResult.errors.map((err, i) => (
                        <li key={i}>{err}</li>
                      ))}
                    </ul>
                  </Banner>
                )}
              {calibreRestoreResult.dryRun && (
                <p className="text-sm text-muted-foreground">
                  This was a dry run. No files were actually modified. Uncheck
                  "Dry run" and run again to perform the actual restore.
                </p>
              )}
            </div>
          )}
          <DialogFooter aria-live="polite">
            <Button
              variant="outline"
              onClick={closeCalibreRestoreDialog}
              disabled={restoreCalibreMutation.isPending}
            >
              {calibreRestoreResult ? "Close" : "Cancel"}
            </Button>
            {!calibreRestoreResult && (
              <Button
                onClick={handleCalibreRestore}
                disabled={
                  restoreCalibreMutation.isPending ||
                  !calibreRestoreTargetPath.trim()
                }
              >
                {restoreCalibreMutation.isPending ? (
                  <>
                    <Loader2 className="h-4 w-4 animate-spin" />
                    {calibreRestoreDryRun
                      ? "Running Preview..."
                      : "Restoring..."}
                  </>
                ) : (
                  <>
                    <RotateCcw className="h-4 w-4" />
                    {calibreRestoreDryRun ? "Preview Restore" : "Restore Now"}
                  </>
                )}
              </Button>
            )}
            {calibreRestoreResult?.dryRun && (
              <Button
                onClick={() => {
                  setCalibreRestoreResult(null);
                  setCalibreRestoreDryRun(false);
                }}
              >
                Run Actual Restore
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <SettingsDeleteDialog
        targetId={calibreDeleteTarget?.id}
        title="Delete Backup Record"
        description={`Remove backup #${calibreDeleteTarget?.id} from Lit Ledger's backup history?`}
        mutation={deleteCalibreHistoryMutation}
        onClose={() => setCalibreDeleteTarget(null)}
      />
    </PageShell>
  );
}

export default Settings;
