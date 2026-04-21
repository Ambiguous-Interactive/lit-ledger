import { useState, useEffect, Fragment } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { PathInputWithBrowser } from "@/components/filesystem";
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
import {
  HardDrive,
  Play,
  ShieldCheck,
  Trash2,
  Loader2,
  AlertCircle,
  RotateCcw,
  Save,
  Settings,
  ChevronLeft,
  ChevronRight,
  CheckCircle2,
  XCircle,
  FolderSync,
} from "lucide-react";
import {
  getCalibreBackupStatus,
  getCalibreBackupConfig,
  saveCalibreBackupConfig,
  runCalibreBackup,
  getCalibreBackupHistory,
  deleteCalibreBackupHistory,
  verifyCalibreBackup,
  restoreCalibreBackup,
} from "@/lib/api";
import { formatDate } from "@/lib/format";
import type {
  MegaBackupConfig,
  MegaBackupRecord,
  MegaBackupVerifyResult,
  MegaBackupRestoreResult,
} from "@/lib/types";

const HISTORY_PER_PAGE = 10;

const DAYS_OF_WEEK = [
  { value: "sunday", label: "Sunday" },
  { value: "monday", label: "Monday" },
  { value: "tuesday", label: "Tuesday" },
  { value: "wednesday", label: "Wednesday" },
  { value: "thursday", label: "Thursday" },
  { value: "friday", label: "Friday" },
  { value: "saturday", label: "Saturday" },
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
    case "failed":
      return "destructive";
    case "pending":
      return "outline";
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

const defaultConfig: MegaBackupConfig = {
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

function CalibreLibraryBackup() {
  const queryClient = useQueryClient();

  // Local config form state
  const [configDraft, setConfigDraft] = useState<MegaBackupConfig | null>(null);

  // History pagination
  const [historyPage, setHistoryPage] = useState(0);

  // Dialog state
  const [deleteTarget, setDeleteTarget] = useState<MegaBackupRecord | null>(
    null,
  );
  const [verifyingId, setVerifyingId] = useState<number | null>(null);
  const [verifyResult, setVerifyResult] =
    useState<MegaBackupVerifyResult | null>(null);
  const [restoreTarget, setRestoreTarget] = useState<MegaBackupRecord | null>(
    null,
  );
  const [restoreTargetPath, setRestoreTargetPath] = useState("");
  const [restoreDryRun, setRestoreDryRun] = useState(true);
  const [restoreDb, setRestoreDb] = useState(true);
  const [restorePathPattern, setRestorePathPattern] = useState("");
  const [restoreResult, setRestoreResult] =
    useState<MegaBackupRestoreResult | null>(null);
  const [expandedRow, setExpandedRow] = useState<number | null>(null);

  // Queries
  const statusQuery = useQuery({
    queryKey: ["calibre-backup-status"],
    queryFn: getCalibreBackupStatus,
  });

  const configQuery = useQuery({
    queryKey: ["calibre-backup-config"],
    queryFn: getCalibreBackupConfig,
  });

  const historyQuery = useQuery({
    queryKey: ["calibre-backup-history", historyPage],
    queryFn: () =>
      getCalibreBackupHistory({
        limit: HISTORY_PER_PAGE,
        offset: historyPage * HISTORY_PER_PAGE,
      }),
  });

  // Poll while a backup is running
  const hasRunningBackup =
    historyQuery.data?.data?.some(
      (b) => b.status === "running" || b.status === "pending",
    ) ?? false;

  useEffect(() => {
    if (!hasRunningBackup) return;
    const interval = setInterval(() => {
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-history"] });
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-status"] });
    }, 2000);
    return () => clearInterval(interval);
  }, [hasRunningBackup, queryClient]);

  // Mutations
  const saveConfigMutation = useMutation({
    mutationFn: (config: MegaBackupConfig) => saveCalibreBackupConfig(config),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-config"] });
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-status"] });
      setConfigDraft(null);
    },
  });

  const runBackupMutation = useMutation({
    mutationFn: runCalibreBackup,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-history"] });
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-status"] });
    },
  });

  const deleteHistoryMutation = useMutation({
    mutationFn: (id: number) => deleteCalibreBackupHistory(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-history"] });
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-status"] });
      setDeleteTarget(null);
    },
  });

  const verifyMutation = useMutation({
    mutationFn: (id: number) => verifyCalibreBackup(id),
    onSuccess: (data) => {
      queryClient.invalidateQueries({ queryKey: ["calibre-backup-history"] });
      setVerifyingId(null);
      setVerifyResult(data.data);
    },
    onError: () => {
      setVerifyingId(null);
    },
  });

  const restoreMutation = useMutation({
    mutationFn: restoreCalibreBackup,
    onSuccess: (data) => {
      setRestoreResult(data.data);
    },
  });

  // Derived data
  const status = statusQuery.data?.data;
  const history = historyQuery.data?.data ?? [];
  const historyMeta = historyQuery.data?.meta;
  const totalHistoryPages = historyMeta
    ? Math.ceil(historyMeta.total / HISTORY_PER_PAGE)
    : 0;
  const loadedConfig = configQuery.data?.data;
  const configForm = configDraft ?? loadedConfig ?? defaultConfig;
  const configDirty = configDraft !== null;

  // Config form helpers
  const updateConfig = <K extends keyof MegaBackupConfig>(
    key: K,
    value: MegaBackupConfig[K],
  ) => {
    setConfigDraft((prev) => ({
      ...(prev ?? loadedConfig ?? defaultConfig),
      [key]: value,
    }));
  };

  const handleSaveConfig = () => {
    saveConfigMutation.mutate(configForm);
  };

  const handleRestore = () => {
    if (!restoreTarget) return;
    restoreMutation.mutate({
      backupId: restoreTarget.id,
      targetPath: restoreTargetPath,
      dryRun: restoreDryRun,
      restoreDb: restoreDb,
      pathPattern: restorePathPattern || undefined,
    });
  };

  const openRestoreDialog = (record: MegaBackupRecord) => {
    setRestoreTarget(record);
    setRestoreTargetPath(record.sourcePath);
    setRestoreDryRun(true);
    setRestoreDb(true);
    setRestorePathPattern("");
    setRestoreResult(null);
  };

  const closeRestoreDialog = () => {
    setRestoreTarget(null);
    setRestoreResult(null);
  };

  const isConfigured =
    status?.config?.sourcePath && status?.config?.destinationPath;

  return (
    <div className="space-y-6">
      <h1 className="text-3xl font-bold text-foreground">
        Calibre Library Backup
      </h1>

      {/* Section 1: Status Card */}
      <Card>
        <CardHeader>
          <div className="flex items-center justify-between">
            <div>
              <CardTitle className="flex items-center gap-2">
                <HardDrive className="h-5 w-5" />
                Backup Status
              </CardTitle>
              <CardDescription className="mt-1.5">
                {isConfigured
                  ? "Full Calibre library directory backup with verified restore capabilities."
                  : "Configure your Calibre library backup to protect your entire ebook directory."}
              </CardDescription>
            </div>
            <Button
              onClick={() => runBackupMutation.mutate()}
              disabled={
                runBackupMutation.isPending || hasRunningBackup || !isConfigured
              }
            >
              {runBackupMutation.isPending || hasRunningBackup ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Play className="h-4 w-4" />
              )}
              {runBackupMutation.isPending
                ? "Starting..."
                : hasRunningBackup
                  ? "Backup Running..."
                  : "Run Backup Now"}
            </Button>
          </div>
        </CardHeader>
        <CardContent>
          {runBackupMutation.isError && (
            <div className="mb-4 flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 flex-shrink-0" />
              Failed to start backup:{" "}
              {runBackupMutation.error?.message ?? "Unknown error"}
            </div>
          )}

          {statusQuery.isLoading ? (
            <div className="flex items-center justify-center py-8 text-muted-foreground">
              <Loader2 className="h-5 w-5 animate-spin mr-2" />
              Loading status...
            </div>
          ) : !isConfigured ? (
            <div className="flex flex-col items-center justify-center py-8 text-center">
              <FolderSync className="h-12 w-12 text-muted-foreground mb-4" />
              <p className="text-muted-foreground mb-2">
                Calibre library backup is not configured yet.
              </p>
              <p className="text-sm text-muted-foreground">
                Set your source and destination paths in the configuration below
                to get started.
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
                    variant={status?.config?.enabled ? "default" : "secondary"}
                  >
                    {status?.config?.enabled ? "Enabled" : "Disabled"}
                  </Badge>
                  <span className="text-sm text-muted-foreground capitalize">
                    {status?.config?.frequency}
                  </span>
                </div>
              </div>
              <div className="space-y-1">
                <p className="text-sm font-medium text-muted-foreground">
                  Source
                </p>
                <p
                  className="text-sm font-mono truncate"
                  title={status?.config?.sourcePath}
                >
                  {status?.config?.sourcePath}
                </p>
              </div>
              <div className="space-y-1">
                <p className="text-sm font-medium text-muted-foreground">
                  Destination
                </p>
                <p
                  className="text-sm font-mono truncate"
                  title={status?.config?.destinationPath}
                >
                  {status?.config?.destinationPath}
                </p>
              </div>
              <div className="space-y-1">
                <p className="text-sm font-medium text-muted-foreground">
                  Last Backup
                </p>
                {status?.lastBackup ? (
                  <div className="flex items-center gap-2">
                    <Badge
                      variant={statusBadgeVariant(status.lastBackup.status)}
                    >
                      {status.lastBackup.status}
                    </Badge>
                    <span className="text-sm text-muted-foreground">
                      {formatDate(status.lastBackup.startedAt)}
                    </span>
                  </div>
                ) : (
                  <p className="text-sm text-muted-foreground">Never</p>
                )}
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Section 2: Configuration Card */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Settings className="h-5 w-5" />
            Configuration
          </CardTitle>
          <CardDescription>
            Configure backup paths, schedule, and verification settings.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {configQuery.isLoading ? (
            <div className="flex items-center justify-center py-8 text-muted-foreground">
              <Loader2 className="h-5 w-5 animate-spin mr-2" />
              Loading configuration...
            </div>
          ) : configQuery.isError ? (
            <div className="flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 flex-shrink-0" />
              Failed to load configuration. Using defaults.
            </div>
          ) : (
            <div className="space-y-6">
              {/* Paths */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div className="space-y-2">
                  <label
                    htmlFor="mega-source-path"
                    className="text-sm font-medium text-foreground"
                  >
                    Source Path
                  </label>
                  <PathInputWithBrowser
                    id="mega-source-path"
                    value={configForm.sourcePath}
                    onChange={(next) => updateConfig("sourcePath", next)}
                    purposeHint="readable_dir"
                    browseTitle="Choose source directory"
                  />
                  <p className="text-xs text-muted-foreground">
                    The root directory of your library files.
                  </p>
                </div>
                <div className="space-y-2">
                  <label
                    htmlFor="mega-dest-path"
                    className="text-sm font-medium text-foreground"
                  >
                    Destination Path
                  </label>
                  <PathInputWithBrowser
                    id="mega-dest-path"
                    value={configForm.destinationPath}
                    onChange={(next) => updateConfig("destinationPath", next)}
                    purposeHint="writable_dir"
                    browseTitle="Choose backup destination"
                  />
                  <p className="text-xs text-muted-foreground">
                    Where backup files will be stored.
                  </p>
                </div>
              </div>

              {/* Enabled Toggle */}
              <div className="flex items-center gap-3">
                <input
                  id="mega-enabled"
                  type="checkbox"
                  checked={configForm.enabled}
                  onChange={(e) => updateConfig("enabled", e.target.checked)}
                  className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                />
                <label
                  htmlFor="mega-enabled"
                  className="text-sm font-medium text-foreground"
                >
                  Enable scheduled backups
                </label>
              </div>

              {/* Schedule */}
              <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
                <div className="space-y-2">
                  <label
                    htmlFor="mega-frequency"
                    className="text-sm font-medium text-foreground"
                  >
                    Frequency
                  </label>
                  <select
                    id="mega-frequency"
                    value={configForm.frequency}
                    onChange={(e) => updateConfig("frequency", e.target.value)}
                    className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm ring-offset-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
                  >
                    <option value="manual">Manual</option>
                    <option value="hourly">Hourly</option>
                    <option value="daily">Daily</option>
                    <option value="weekly">Weekly</option>
                  </select>
                </div>
                {(configForm.frequency === "daily" ||
                  configForm.frequency === "weekly") && (
                  <div className="space-y-2">
                    <label
                      htmlFor="mega-time"
                      className="text-sm font-medium text-foreground"
                    >
                      Time
                    </label>
                    <Input
                      id="mega-time"
                      type="time"
                      value={configForm.time}
                      onChange={(e) => updateConfig("time", e.target.value)}
                    />
                  </div>
                )}
                {configForm.frequency === "weekly" && (
                  <div className="space-y-2">
                    <label
                      htmlFor="mega-day-of-week"
                      className="text-sm font-medium text-foreground"
                    >
                      Day of Week
                    </label>
                    <select
                      id="mega-day-of-week"
                      value={configForm.dayOfWeek}
                      onChange={(e) =>
                        updateConfig("dayOfWeek", e.target.value)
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

              {/* Verification Settings */}
              <div className="space-y-3">
                <p className="text-sm font-medium text-foreground">
                  Verification
                </p>
                <div className="flex items-center gap-3">
                  <input
                    id="mega-verify-after"
                    type="checkbox"
                    checked={configForm.verifyAfterBackup}
                    onChange={(e) =>
                      updateConfig("verifyAfterBackup", e.target.checked)
                    }
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="mega-verify-after"
                    className="text-sm text-foreground"
                  >
                    Verify backup after completion
                  </label>
                </div>
                <div className="flex items-center gap-3">
                  <input
                    id="mega-verify-hashes"
                    type="checkbox"
                    checked={configForm.verifyFileHashes}
                    onChange={(e) =>
                      updateConfig("verifyFileHashes", e.target.checked)
                    }
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="mega-verify-hashes"
                    className="text-sm text-foreground"
                  >
                    Verify file hashes (checksums)
                  </label>
                </div>
                {configForm.verifyFileHashes && (
                  <div className="ml-7 space-y-2">
                    <label
                      htmlFor="mega-hash-pct"
                      className="text-sm text-foreground"
                    >
                      Hash sample percentage: {configForm.hashSamplePercentage}%
                    </label>
                    <input
                      id="mega-hash-pct"
                      type="range"
                      min={1}
                      max={100}
                      value={configForm.hashSamplePercentage}
                      onChange={(e) =>
                        updateConfig(
                          "hashSamplePercentage",
                          Number(e.target.value),
                        )
                      }
                      className="w-full max-w-xs accent-primary"
                    />
                    <p className="text-xs text-muted-foreground">
                      Percentage of files to verify via hash comparison. Higher
                      values are slower but more thorough.
                    </p>
                  </div>
                )}
              </div>

              {/* Retention */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div className="space-y-2">
                  <label
                    htmlFor="mega-retention-count"
                    className="text-sm font-medium text-foreground"
                  >
                    Retention Count
                  </label>
                  <Input
                    id="mega-retention-count"
                    type="number"
                    min={1}
                    value={configForm.retentionCount}
                    onChange={(e) =>
                      updateConfig("retentionCount", Number(e.target.value))
                    }
                  />
                  <p className="text-xs text-muted-foreground">
                    Maximum number of backup snapshots to keep.
                  </p>
                </div>
                <div className="space-y-2">
                  <label
                    htmlFor="mega-retention-days"
                    className="text-sm font-medium text-foreground"
                  >
                    Retention Days
                  </label>
                  <Input
                    id="mega-retention-days"
                    type="number"
                    min={1}
                    value={configForm.retentionDays}
                    onChange={(e) =>
                      updateConfig("retentionDays", Number(e.target.value))
                    }
                  />
                  <p className="text-xs text-muted-foreground">
                    Delete backups older than this many days.
                  </p>
                </div>
              </div>

              {/* Advanced Options */}
              <div className="space-y-3">
                <p className="text-sm font-medium text-foreground">Advanced</p>
                <div className="flex items-center gap-3">
                  <input
                    id="mega-compression"
                    type="checkbox"
                    checked={configForm.compression}
                    onChange={(e) =>
                      updateConfig("compression", e.target.checked)
                    }
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="mega-compression"
                    className="text-sm text-foreground"
                  >
                    Enable compression
                  </label>
                </div>
                <div className="flex items-center gap-3">
                  <input
                    id="mega-notify-success"
                    type="checkbox"
                    checked={configForm.notifyOnSuccess}
                    onChange={(e) =>
                      updateConfig("notifyOnSuccess", e.target.checked)
                    }
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="mega-notify-success"
                    className="text-sm text-foreground"
                  >
                    Notify on successful backup
                  </label>
                </div>
                <div className="flex items-center gap-3">
                  <input
                    id="mega-notify-failure"
                    type="checkbox"
                    checked={configForm.notifyOnFailure}
                    onChange={(e) =>
                      updateConfig("notifyOnFailure", e.target.checked)
                    }
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="mega-notify-failure"
                    className="text-sm text-foreground"
                  >
                    Notify on failed backup
                  </label>
                </div>
                <div className="space-y-2 max-w-xs">
                  <label
                    htmlFor="mega-bandwidth"
                    className="text-sm font-medium text-foreground"
                  >
                    Max Bandwidth (Mbps)
                  </label>
                  <Input
                    id="mega-bandwidth"
                    type="number"
                    min={0}
                    value={configForm.maxBandwidthMbps}
                    onChange={(e) =>
                      updateConfig("maxBandwidthMbps", Number(e.target.value))
                    }
                  />
                  <p className="text-xs text-muted-foreground">
                    0 = unlimited bandwidth.
                  </p>
                </div>
              </div>

              {/* Save Button */}
              <div className="flex items-center gap-3 pt-2">
                <Button
                  onClick={handleSaveConfig}
                  disabled={!configDirty || saveConfigMutation.isPending}
                >
                  {saveConfigMutation.isPending ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <Save className="h-4 w-4" />
                  )}
                  {saveConfigMutation.isPending
                    ? "Saving..."
                    : "Save Configuration"}
                </Button>
                {saveConfigMutation.isSuccess && !configDirty && (
                  <span className="text-sm text-muted-foreground flex items-center gap-1">
                    <CheckCircle2 className="h-4 w-4 text-green-600" />
                    Configuration saved.
                  </span>
                )}
              </div>

              {saveConfigMutation.isError && (
                <div className="flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
                  <AlertCircle className="h-4 w-4 flex-shrink-0" />
                  Failed to save configuration:{" "}
                  {saveConfigMutation.error?.message ?? "Unknown error"}
                </div>
              )}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Section 3: Backup History Table */}
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <FolderSync className="h-5 w-5" />
            Backup History
          </CardTitle>
          <CardDescription>
            View past backups, verify integrity, or restore from a backup.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {verifyMutation.isError && (
            <div className="mb-4 flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 flex-shrink-0" />
              Verification failed:{" "}
              {verifyMutation.error?.message ?? "Unknown error"}
            </div>
          )}

          {historyQuery.isLoading ? (
            <div className="flex items-center justify-center py-8 text-muted-foreground">
              <Loader2 className="h-5 w-5 animate-spin mr-2" />
              Loading backup history...
            </div>
          ) : history.length === 0 ? (
            <p className="py-8 text-center text-muted-foreground">
              No backup history yet. Run your first Calibre library backup to
              get started.
            </p>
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
                  {history.map((record) => (
                    <Fragment key={record.id}>
                      <TableRow
                        className="cursor-pointer"
                        onClick={() =>
                          setExpandedRow(
                            expandedRow === record.id ? null : record.id,
                          )
                        }
                      >
                        <TableCell>
                          <Badge variant={statusBadgeVariant(record.status)}>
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
                            .llm/skills/ui-cursor-affordance.md.
                          */}
                          {/* eslint-disable-next-line jsx-a11y/click-events-have-key-events */}
                          <div
                            className="flex items-center justify-end gap-1"
                            onClick={(e) => e.stopPropagation()}
                          >
                            {record.status === "completed" && (
                              <>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  disabled={verifyingId === record.id}
                                  onClick={() => {
                                    setVerifyingId(record.id);
                                    verifyMutation.mutate(record.id);
                                  }}
                                  title="Verify backup integrity"
                                >
                                  {verifyingId === record.id ? (
                                    <Loader2 className="h-4 w-4 animate-spin" />
                                  ) : (
                                    <ShieldCheck className="h-4 w-4" />
                                  )}
                                </Button>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => openRestoreDialog(record)}
                                  title="Restore from this backup"
                                >
                                  <RotateCcw className="h-4 w-4" />
                                </Button>
                              </>
                            )}
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() => setDeleteTarget(record)}
                              title="Delete backup record"
                            >
                              <Trash2 className="h-4 w-4 text-destructive" />
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                      {expandedRow === record.id && (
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
                                    <span className="text-green-600">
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
                                <div className="flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-2 text-xs text-destructive">
                                  <AlertCircle className="h-3 w-3 flex-shrink-0" />
                                  {record.errorMessage}
                                </div>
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

              {totalHistoryPages > 1 && (
                <div className="mt-4 flex items-center justify-between">
                  <p className="text-sm text-muted-foreground">
                    Showing {historyPage * HISTORY_PER_PAGE + 1}--
                    {Math.min(
                      (historyPage + 1) * HISTORY_PER_PAGE,
                      historyMeta?.total ?? 0,
                    )}{" "}
                    of {historyMeta?.total ?? 0} backups
                  </p>
                  <div className="flex items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={historyPage === 0}
                      onClick={() => setHistoryPage((p) => p - 1)}
                    >
                      <ChevronLeft className="h-4 w-4 mr-1" />
                      Previous
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={historyPage >= totalHistoryPages - 1}
                      onClick={() => setHistoryPage((p) => p + 1)}
                    >
                      Next
                      <ChevronRight className="h-4 w-4 ml-1" />
                    </Button>
                  </div>
                </div>
              )}
            </>
          )}
        </CardContent>
      </Card>

      {/* Verify Result Dialog */}
      <Dialog
        open={verifyResult !== null}
        onOpenChange={(open) => {
          if (!open) setVerifyResult(null);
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
          {verifyResult && (
            <div className="space-y-4 py-4">
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium">Overall Status:</span>
                <Badge variant={verificationBadgeVariant(verifyResult.status)}>
                  {verifyResult.status === "passed" ? (
                    <CheckCircle2 className="h-3 w-3 mr-1" />
                  ) : (
                    <XCircle className="h-3 w-3 mr-1" />
                  )}
                  {verifyResult.status}
                </Badge>
              </div>
              <div className="grid grid-cols-2 gap-3 text-sm">
                <div className="flex items-center gap-2">
                  {verifyResult.metadataDbOk ? (
                    <CheckCircle2 className="h-4 w-4 text-green-600" />
                  ) : (
                    <XCircle className="h-4 w-4 text-destructive" />
                  )}
                  Metadata DB
                </div>
                <div className="flex items-center gap-2">
                  {verifyResult.fileCountMatch ? (
                    <CheckCircle2 className="h-4 w-4 text-green-600" />
                  ) : (
                    <XCircle className="h-4 w-4 text-destructive" />
                  )}
                  File Count Match
                </div>
                <div className="flex items-center gap-2">
                  {verifyResult.fileSizeMatch ? (
                    <CheckCircle2 className="h-4 w-4 text-green-600" />
                  ) : (
                    <XCircle className="h-4 w-4 text-destructive" />
                  )}
                  File Size Match
                </div>
                <div className="flex items-center gap-2">
                  {verifyResult.hashChecksRun > 0 ? (
                    verifyResult.hashChecksPassed ===
                    verifyResult.hashChecksRun ? (
                      <CheckCircle2 className="h-4 w-4 text-green-600" />
                    ) : (
                      <XCircle className="h-4 w-4 text-destructive" />
                    )
                  ) : (
                    <span className="h-4 w-4 text-muted-foreground">--</span>
                  )}
                  Hash Checks: {verifyResult.hashChecksPassed}/
                  {verifyResult.hashChecksRun}
                </div>
              </div>
              {verifyResult.details && (
                <div className="rounded-md border border-border bg-muted/50 p-3 text-sm text-muted-foreground whitespace-pre-wrap">
                  {verifyResult.details}
                </div>
              )}
            </div>
          )}
          <DialogFooter>
            <Button onClick={() => setVerifyResult(null)}>Close</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Restore Dialog */}
      <Dialog
        open={restoreTarget !== null}
        onOpenChange={(open) => {
          if (!open) closeRestoreDialog();
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <RotateCcw className="h-5 w-5" />
              Restore from Backup
            </DialogTitle>
            <DialogDescription>
              Restore library files from backup #{restoreTarget?.id}. Use dry
              run to preview changes before committing.
            </DialogDescription>
          </DialogHeader>
          {!restoreResult ? (
            <div className="space-y-4 py-4">
              <div className="space-y-2">
                <label
                  htmlFor="restore-target-path"
                  className="text-sm font-medium text-foreground"
                >
                  Target Path
                </label>
                <PathInputWithBrowser
                  id="restore-target-path"
                  value={restoreTargetPath}
                  onChange={setRestoreTargetPath}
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
                    id="restore-dry-run"
                    type="checkbox"
                    checked={restoreDryRun}
                    onChange={(e) => setRestoreDryRun(e.target.checked)}
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="restore-dry-run"
                    className="text-sm text-foreground"
                  >
                    Dry run (preview only, no files will be modified)
                  </label>
                </div>
                <div className="flex items-center gap-3">
                  <input
                    id="restore-db"
                    type="checkbox"
                    checked={restoreDb}
                    onChange={(e) => setRestoreDb(e.target.checked)}
                    className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
                  />
                  <label
                    htmlFor="restore-db"
                    className="text-sm text-foreground"
                  >
                    Restore metadata database
                  </label>
                </div>
              </div>
              <div className="space-y-2">
                <label
                  htmlFor="restore-path-pattern"
                  className="text-sm font-medium text-foreground"
                >
                  Path Pattern Filter (optional)
                </label>
                <Input
                  id="restore-path-pattern"
                  placeholder="e.g., *.epub or books/fiction/*"
                  value={restorePathPattern}
                  onChange={(e) => setRestorePathPattern(e.target.value)}
                  className="font-mono"
                />
                <p className="text-xs text-muted-foreground">
                  Only restore files matching this pattern. Leave empty to
                  restore all files.
                </p>
              </div>

              {restoreMutation.isError && (
                <div className="flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
                  <AlertCircle className="h-4 w-4 flex-shrink-0" />
                  Restore failed:{" "}
                  {restoreMutation.error?.message ?? "Unknown error"}
                </div>
              )}
            </div>
          ) : (
            <div className="space-y-4 py-4">
              <div className="flex items-center gap-2">
                <Badge variant={restoreResult.dryRun ? "secondary" : "default"}>
                  {restoreResult.dryRun ? "Dry Run" : "Completed"}
                </Badge>
              </div>
              <div className="grid grid-cols-2 gap-3 text-sm">
                <div>
                  <span className="font-medium text-muted-foreground">
                    Files Restored:
                  </span>{" "}
                  {restoreResult.filesRestored}
                </div>
                <div>
                  <span className="font-medium text-muted-foreground">
                    Bytes Restored:
                  </span>{" "}
                  {formatFileSize(restoreResult.bytesRestored)}
                </div>
                <div>
                  <span className="font-medium text-muted-foreground">
                    Database Restored:
                  </span>{" "}
                  {restoreResult.dbRestored ? "Yes" : "No"}
                </div>
              </div>
              {restoreResult.errors && restoreResult.errors.length > 0 && (
                <div className="space-y-1">
                  <p className="text-sm font-medium text-destructive">
                    Errors:
                  </p>
                  <div className="rounded-md border border-destructive/50 bg-destructive/10 p-3 text-xs text-destructive space-y-1">
                    {restoreResult.errors.map((err, i) => (
                      <div key={i} className="flex items-start gap-1">
                        <AlertCircle className="h-3 w-3 flex-shrink-0 mt-0.5" />
                        {err}
                      </div>
                    ))}
                  </div>
                </div>
              )}
              {restoreResult.dryRun && (
                <p className="text-sm text-muted-foreground">
                  This was a dry run. No files were actually modified. Uncheck
                  "Dry run" and run again to perform the actual restore.
                </p>
              )}
            </div>
          )}
          <DialogFooter>
            <Button
              variant="outline"
              onClick={closeRestoreDialog}
              disabled={restoreMutation.isPending}
            >
              {restoreResult ? "Close" : "Cancel"}
            </Button>
            {!restoreResult && (
              <Button
                onClick={handleRestore}
                disabled={
                  restoreMutation.isPending || !restoreTargetPath.trim()
                }
              >
                {restoreMutation.isPending ? (
                  <>
                    <Loader2 className="h-4 w-4 animate-spin" />
                    {restoreDryRun ? "Running Preview..." : "Restoring..."}
                  </>
                ) : (
                  <>
                    <RotateCcw className="h-4 w-4" />
                    {restoreDryRun ? "Preview Restore" : "Restore Now"}
                  </>
                )}
              </Button>
            )}
            {restoreResult?.dryRun && (
              <Button
                onClick={() => {
                  setRestoreResult(null);
                  setRestoreDryRun(false);
                }}
              >
                Run Actual Restore
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <Dialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete Backup Record</DialogTitle>
            <DialogDescription>
              Are you sure you want to delete this backup record (#
              {deleteTarget?.id})? This action cannot be undone and the backup
              files will be removed.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setDeleteTarget(null)}
              disabled={deleteHistoryMutation.isPending}
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                if (deleteTarget) deleteHistoryMutation.mutate(deleteTarget.id);
              }}
              disabled={deleteHistoryMutation.isPending}
            >
              {deleteHistoryMutation.isPending ? (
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
    </div>
  );
}

export default CalibreLibraryBackup;
