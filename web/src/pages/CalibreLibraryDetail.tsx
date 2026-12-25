import { useState } from "react";
import { useParams, Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  ChevronLeft,
  RefreshCw,
  Loader2,
  Trash2,
  Save,
  HardDrive,
} from "lucide-react";

import {
  getCalibreLibrary,
  triggerCalibreSync,
  getCalibreSyncHistory,
  listCalibreSchedules,
  createCalibreSchedule,
  updateCalibreSchedule,
  deleteCalibreSchedule,
} from "@/lib/api";
import type {
  CalibreLibrary,
  CalibreSchedule,
  CreateCalibreScheduleRequest,
  ScheduleKind,
  CalibreSyncLog,
} from "@/lib/types";
import { formatDate, formatRelativeTime } from "@/lib/format";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

import { Banner } from "@/components/ui/banner";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import DataErrorState from "@/components/DataErrorState";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

type TabId = "overview" | "books" | "schedule" | "backup" | "history";

const TABS: { id: TabId; label: string }[] = [
  { id: "overview", label: "Overview" },
  { id: "books", label: "Books" },
  { id: "schedule", label: "Schedule" },
  { id: "backup", label: "Backup" },
  { id: "history", label: "History" },
];

function calibreLibraryStatusText(lib: CalibreLibrary): string {
  return lib.isActive ? "Active" : "Inactive";
}

function calibreLibraryStatusLabel(lib: CalibreLibrary): string {
  return `Calibre library ${lib.name} status ${calibreLibraryStatusText(lib)} (library ${lib.id})`;
}

function calibreLibrarySyncActionLabel(
  lib: CalibreLibrary | undefined,
  libraryId: number,
): string {
  if (lib) return `Sync ${lib.name} now (library ${lib.id})`;
  return `Sync library ${libraryId} now`;
}

function calibreSyncStatusLabel(row: CalibreSyncLog): string {
  return `Calibre sync run ${row.id} status ${row.status} (library ${row.libraryId})`;
}

function scheduleModeButtonLabel(
  kind: ScheduleKind,
  mode: "interval" | "cron",
): string {
  return `Use ${mode} mode for ${kind} schedule`;
}

function scheduleSaveButtonLabel(
  kind: ScheduleKind,
  existing: CalibreSchedule | undefined,
): string {
  return `${existing ? "Update" : "Create"} ${kind} schedule`;
}

function scheduleDeleteButtonLabel(kind: ScheduleKind): string {
  return `Delete ${kind} schedule`;
}

function scheduleCancelDeleteButtonLabel(kind: ScheduleKind): string {
  return `Cancel delete ${kind} schedule`;
}

function scheduleConfirmDeleteButtonLabel(kind: ScheduleKind): string {
  return `Confirm delete ${kind} schedule`;
}

function scheduleKindLabel(kind: ScheduleKind): string {
  return kind === "sync" ? "Sync" : "Backup";
}

function scheduleStatusText(existing: CalibreSchedule | undefined): string {
  if (!existing) return "Not configured";
  return existing.enabled ? "Enabled" : "Paused";
}

function scheduleStatusBadgeLabel(
  kind: ScheduleKind,
  libraryId: number,
  existing: CalibreSchedule | undefined,
): string {
  return `${scheduleKindLabel(kind)} schedule status ${scheduleStatusText(existing)} (library ${libraryId})`;
}

// ---------------------------------------------------------------------------
// Overview tab
// ---------------------------------------------------------------------------

function OverviewTab({
  libraryId,
  active,
}: {
  libraryId: number;
  active: boolean;
}) {
  const { data: library } = useQuery({
    queryKey: ["calibre-library", libraryId],
    queryFn: () => getCalibreLibrary(libraryId),
    retry: false,
    enabled: active,
  });
  const { data: history, isLoading } = useQuery({
    queryKey: ["calibre-sync-history", libraryId, { limit: 5 }],
    queryFn: () => getCalibreSyncHistory(libraryId, { limit: 5 }),
    retry: false,
    enabled: active,
  });

  const lib = library?.data;

  return (
    <div className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle>Library metadata</CardTitle>
        </CardHeader>
        <CardContent className="space-y-2 text-sm">
          {lib ? (
            <>
              <div>
                <span className="text-muted-foreground">Name: </span>
                <span className="font-medium">{lib.name}</span>
              </div>
              <div>
                <span className="text-muted-foreground">Path: </span>
                <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
                  {lib.libraryPath}
                </code>
              </div>
              <div>
                <span className="text-muted-foreground">Status: </span>
                {lib.isActive ? (
                  <Badge
                    variant="default"
                    aria-label={calibreLibraryStatusLabel(lib)}
                  >
                    {calibreLibraryStatusText(lib)}
                  </Badge>
                ) : (
                  <Badge
                    variant="outline"
                    aria-label={calibreLibraryStatusLabel(lib)}
                  >
                    {calibreLibraryStatusText(lib)}
                  </Badge>
                )}
              </div>
              <div>
                <span className="text-muted-foreground">Added: </span>
                {formatDate(lib.createdAt)}
              </div>
              <div>
                <span className="text-muted-foreground">Last sync: </span>
                {lib.lastSyncAt ? formatRelativeTime(lib.lastSyncAt) : "Never"}
              </div>
            </>
          ) : (
            <Skeleton className="h-24 w-full" />
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Recent syncs</CardTitle>
        </CardHeader>
        <CardContent>
          {isLoading ? (
            <Skeleton className="h-24 w-full" />
          ) : !history || history.data.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              No sync history yet.
            </p>
          ) : (
            <SyncHistoryTable rows={history.data} />
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function TitleConflicts({
  conflicts,
}: {
  conflicts: NonNullable<CalibreLibrary["currentTitleConflicts"]>;
}) {
  return (
    <Card>
      <CardHeader>
        <h2 className="font-semibold">Title conflicts</h2>
      </CardHeader>
      <CardContent className="space-y-2">
        <p className="text-sm text-muted-foreground">
          Edit the title in Calibre or Lit Ledger so both match, then sync
          again.
        </p>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Calibre title</TableHead>
              <TableHead>Lit Ledger title</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {conflicts.map((conflict) => (
              <TableRow key={conflict.calibreBookId}>
                <TableCell className="whitespace-normal break-words">
                  {conflict.sourceTitle.trim()
                    ? conflict.sourceTitle
                    : "(empty)"}
                  {conflict.sourceIdentityChanged && (
                    <p className="text-sm text-muted-foreground">
                      Calibre book identity changed. Check the library path and
                      sync the original source.
                    </p>
                  )}
                </TableCell>
                <TableCell className="whitespace-normal break-words">
                  <Link
                    className="underline"
                    to={`/books/${conflict.bookId}/edit`}
                  >
                    {conflict.catalogTitle.trim()
                      ? conflict.catalogTitle
                      : "(empty)"}
                  </Link>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}

const calibreFieldLabels: Record<string, string> = {
  authors: "Authors",
  rating: "Rating",
  description: "Description",
  language: "Language",
  publisher: "Publisher",
  series: "Series",
  seriesPosition: "Series position",
  tags: "Tags",
};

function FieldConflicts({
  conflicts,
}: {
  conflicts: NonNullable<CalibreLibrary["currentFieldConflicts"]>;
}) {
  return (
    <Card>
      <CardHeader>
        <h2 className="font-semibold">Metadata conflicts</h2>
      </CardHeader>
      <CardContent className="space-y-2">
        <p className="text-sm text-muted-foreground">
          Calibre changed these fields after import while a curated edit exists
          here. Compare the two values, then edit the book in Lit Ledger or
          Calibre so both sides agree — a conflict stays listed until the next
          sync sees the same value on both sides.
        </p>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Field</TableHead>
              <TableHead>Calibre value</TableHead>
              <TableHead>Lit Ledger value</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {conflicts.map((conflict) => (
              <TableRow key={`${conflict.calibreBookId}-${conflict.field}`}>
                <TableCell className="whitespace-normal break-words">
                  {calibreFieldLabels[conflict.field] ?? conflict.field}
                </TableCell>
                <TableCell className="whitespace-normal break-words">
                  {conflict.sourceValue.trim()
                    ? conflict.sourceValue
                    : "(empty)"}
                </TableCell>
                <TableCell className="whitespace-normal break-words">
                  <Link
                    className="underline"
                    to={`/books/${conflict.bookId}/edit`}
                  >
                    {conflict.catalogValue.trim()
                      ? conflict.catalogValue
                      : "(empty)"}
                  </Link>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </CardContent>
    </Card>
  );
}

function SyncHistoryTable({ rows }: { rows: CalibreSyncLog[] }) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Started</TableHead>
          <TableHead>Status</TableHead>
          <TableHead className="text-right">Added</TableHead>
          <TableHead className="text-right">Updated</TableHead>
          <TableHead className="text-right">Unchanged</TableHead>
          <TableHead className="text-right">Conflicted</TableHead>
          <TableHead className="text-right">Metadata conflicts</TableHead>
          <TableHead>Error</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((row) => (
          <TableRow key={row.id}>
            <TableCell className="text-sm">
              {formatRelativeTime(row.startedAt)}
            </TableCell>
            <TableCell>
              <Badge
                variant={
                  row.status === "completed"
                    ? "default"
                    : row.status === "failed"
                      ? "destructive"
                      : "secondary"
                }
                aria-label={calibreSyncStatusLabel(row)}
              >
                {row.status}
              </Badge>
            </TableCell>
            <TableCell className="text-right">{row.booksAdded}</TableCell>
            <TableCell className="text-right">{row.booksUpdated}</TableCell>
            <TableCell className="text-right">{row.booksSkipped}</TableCell>
            <TableCell className="text-right">
              {row.titleConflicts?.length ?? 0}
            </TableCell>
            <TableCell className="text-right">
              {row.fieldConflicts?.length ?? 0}
            </TableCell>
            <TableCell className="max-w-xs truncate text-xs text-destructive">
              {row.errorMessage ?? ""}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

// ---------------------------------------------------------------------------
// Books tab
// ---------------------------------------------------------------------------

function BooksTab() {
  return (
    <Card>
      <CardContent className="space-y-3 p-6 text-sm">
        <p>
          Per-library book listings are not yet filterable in the shared
          catalogue. To browse all catalogued books, visit the main library
          page.
        </p>
        <Button asChild variant="outline">
          <Link to="/library">Open library catalogue</Link>
        </Button>
      </CardContent>
    </Card>
  );
}

// ---------------------------------------------------------------------------
// Schedule tab
// ---------------------------------------------------------------------------

interface ScheduleFormState {
  mode: "interval" | "cron";
  intervalMinutes: number;
  cron: string;
  enabled: boolean;
}

function toFormState(s: CalibreSchedule | undefined): ScheduleFormState {
  if (!s) {
    return { mode: "interval", intervalMinutes: 60, cron: "", enabled: true };
  }
  if (s.cron) {
    return {
      mode: "cron",
      intervalMinutes: 60,
      cron: s.cron,
      enabled: s.enabled,
    };
  }
  return {
    mode: "interval",
    intervalMinutes: Math.max(1, Math.round((s.intervalSeconds ?? 3600) / 60)),
    cron: "",
    enabled: s.enabled,
  };
}

function ScheduleEditor({
  libraryId,
  kind,
  existing,
}: {
  libraryId: number;
  kind: ScheduleKind;
  existing: CalibreSchedule | undefined;
}) {
  const queryClient = useQueryClient();
  const [state, setState] = useState<ScheduleFormState>(() =>
    toFormState(existing),
  );
  const [error, setError] = useState<string | null>(null);

  const invalidate = () =>
    queryClient.invalidateQueries({
      queryKey: ["calibre-schedules", libraryId],
    });

  function toPayload(): CreateCalibreScheduleRequest | null {
    if (state.mode === "interval") {
      const seconds = state.intervalMinutes * 60;
      if (
        !Number.isFinite(seconds) ||
        seconds < 60 ||
        !Number.isInteger(state.intervalMinutes)
      ) {
        setError("Interval must be at least 60 seconds (1 minute).");
        return null;
      }
      return {
        kind,
        intervalSeconds: seconds,
        cron: null,
        enabled: state.enabled,
      };
    }
    if (state.cron.trim() === "") {
      setError("Cron expression is required.");
      return null;
    }
    return {
      kind,
      cron: state.cron.trim(),
      intervalSeconds: null,
      enabled: state.enabled,
    };
  }

  const saveMutation = useMutation({
    mutationFn: async () => {
      const payload = toPayload();
      if (!payload) throw new Error("invalid");
      if (existing) {
        return updateCalibreSchedule(libraryId, kind, {
          cron: payload.cron,
          intervalSeconds: payload.intervalSeconds,
          enabled: payload.enabled,
        });
      }
      return createCalibreSchedule(libraryId, payload);
    },
    onSuccess: () => {
      setError(null);
      void invalidate();
    },
    onError: (err: Error) => {
      if (err.message !== "invalid") {
        setError(err.message);
      }
    },
  });

  const deleteMutation = useMutation({
    mutationFn: () =>
      existing
        ? deleteCalibreSchedule(libraryId, existing.id)
        : Promise.resolve(),
    onSuccess: () => invalidate(),
    onError: (err: Error) => setError(err.message),
  });

  const [confirmDelete, setConfirmDelete] = useState(false);

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle className="capitalize">{kind} schedule</CardTitle>
          {existing ? (
            <Badge
              variant={existing.enabled ? "default" : "outline"}
              aria-label={scheduleStatusBadgeLabel(kind, libraryId, existing)}
            >
              {scheduleStatusText(existing)}
            </Badge>
          ) : (
            <Badge
              variant="secondary"
              aria-label={scheduleStatusBadgeLabel(kind, libraryId, existing)}
            >
              {scheduleStatusText(existing)}
            </Badge>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex gap-2">
          <Button
            type="button"
            size="sm"
            variant={state.mode === "interval" ? "secondary" : "outline"}
            aria-label={scheduleModeButtonLabel(kind, "interval")}
            onClick={() => setState({ ...state, mode: "interval" })}
          >
            Interval
          </Button>
          <Button
            type="button"
            size="sm"
            variant={state.mode === "cron" ? "secondary" : "outline"}
            aria-label={scheduleModeButtonLabel(kind, "cron")}
            onClick={() => setState({ ...state, mode: "cron" })}
          >
            Cron
          </Button>
        </div>

        {state.mode === "interval" ? (
          <div className="space-y-2">
            <label className="text-sm font-medium" htmlFor={`${kind}-interval`}>
              Every (minutes)
            </label>
            <Input
              id={`${kind}-interval`}
              type="number"
              min={1}
              step={1}
              value={state.intervalMinutes}
              onChange={(e) =>
                setState({
                  ...state,
                  intervalMinutes: Number(e.target.value) || 0,
                })
              }
            />
            <p className="text-xs text-muted-foreground">
              Backend floor is 60 seconds; minimum 1 minute.
            </p>
          </div>
        ) : (
          <div className="space-y-2">
            <label className="text-sm font-medium" htmlFor={`${kind}-cron`}>
              Cron expression
            </label>
            <Input
              id={`${kind}-cron`}
              value={state.cron}
              onChange={(e) => setState({ ...state, cron: e.target.value })}
              placeholder="*/5 * * * *"
            />
          </div>
        )}

        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={state.enabled}
            onChange={(e) => setState({ ...state, enabled: e.target.checked })}
            className="h-4 w-4 rounded border-border"
          />
          Enabled
        </label>

        {existing && (
          <div className="rounded-md border border-border p-3 text-xs text-muted-foreground">
            <div>
              Last run:{" "}
              {existing.lastRunAt
                ? formatRelativeTime(existing.lastRunAt)
                : "Never"}
            </div>
            <div>
              Next run:{" "}
              {existing.nextRunAt
                ? formatRelativeTime(existing.nextRunAt)
                : "Pending"}
            </div>
            {existing.lastStatus && (
              <div>
                Last status:{" "}
                <span className="font-medium">{existing.lastStatus}</span>
              </div>
            )}
            {existing.lastError && (
              <div className="text-destructive">
                Error: {existing.lastError}
              </div>
            )}
          </div>
        )}

        {error && <Banner tone="error" title={error} />}

        <div className="flex gap-2">
          <Button
            aria-label={scheduleSaveButtonLabel(kind, existing)}
            onClick={() => saveMutation.mutate()}
            disabled={saveMutation.isPending}
          >
            {saveMutation.isPending ? (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            ) : (
              <Save className="mr-2 h-4 w-4" />
            )}
            {existing ? "Update" : "Create"}
          </Button>
          {existing && (
            <Button
              variant="destructive"
              aria-label={scheduleDeleteButtonLabel(kind)}
              onClick={() => setConfirmDelete(true)}
              disabled={deleteMutation.isPending}
            >
              <Trash2 className="mr-2 h-4 w-4" />
              Delete
            </Button>
          )}
        </div>

        <Dialog open={confirmDelete} onOpenChange={setConfirmDelete}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Delete {kind} schedule?</DialogTitle>
              <DialogDescription>
                The job will stop firing on its next reload. Tick history is
                preserved in sync logs.
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button
                variant="outline"
                aria-label={scheduleCancelDeleteButtonLabel(kind)}
                onClick={() => setConfirmDelete(false)}
              >
                Cancel
              </Button>
              <Button
                variant="destructive"
                aria-label={scheduleConfirmDeleteButtonLabel(kind)}
                onClick={() => {
                  deleteMutation.mutate();
                  setConfirmDelete(false);
                }}
              >
                Delete
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </CardContent>
    </Card>
  );
}

function ScheduleTab({
  libraryId,
  active,
}: {
  libraryId: number;
  active: boolean;
}) {
  const query = useQuery({
    queryKey: ["calibre-schedules", libraryId],
    queryFn: () => listCalibreSchedules(libraryId),
    enabled: active,
  });
  const { data, isLoading, isError } = query;

  if (isLoading)
    return (
      <div aria-busy="true">
        <Skeleton className="h-48 w-full" />
      </div>
    );
  if (isError)
    return (
      <DataErrorState
        message="Couldn't load schedules."
        onRetry={() => query.refetch()}
      />
    );

  const syncSchedule = data?.find((s) => s.kind === "sync");
  const backupSchedule = data?.find((s) => s.kind === "backup");

  return (
    <div className="space-y-6">
      <ScheduleEditor
        libraryId={libraryId}
        kind="sync"
        existing={syncSchedule}
      />
      <ScheduleEditor
        libraryId={libraryId}
        kind="backup"
        existing={backupSchedule}
      />
    </div>
  );
}

// ---------------------------------------------------------------------------
// Backup tab
// ---------------------------------------------------------------------------

function BackupTab() {
  return (
    <Card>
      <CardContent className="space-y-4 p-6 text-sm">
        <p>
          Full-library backups are configured under the global backup section in
          Settings. It supports verification, restore, retention policies, and
          manual runs across all registered libraries.
        </p>
        <Button asChild>
          <Link to="/settings#backups">
            <HardDrive className="mr-2 h-4 w-4" />
            Open Calibre Backup
          </Link>
        </Button>
      </CardContent>
    </Card>
  );
}

// ---------------------------------------------------------------------------
// History tab
// ---------------------------------------------------------------------------

function HistoryTab({
  libraryId,
  active,
}: {
  libraryId: number;
  active: boolean;
}) {
  const query = useQuery({
    queryKey: ["calibre-sync-history", libraryId, { limit: 50 }],
    queryFn: () => getCalibreSyncHistory(libraryId, { limit: 50 }),
    enabled: active,
  });
  const { data, isLoading, isError } = query;

  return (
    <Card>
      <CardHeader>
        <CardTitle>Sync history</CardTitle>
      </CardHeader>
      <CardContent aria-busy={isLoading ? "true" : undefined}>
        {isLoading ? (
          <Skeleton className="h-48 w-full" />
        ) : isError ? (
          <DataErrorState
            message="Couldn't load sync history."
            onRetry={() => query.refetch()}
          />
        ) : !data || data.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">No sync runs yet.</p>
        ) : (
          <SyncHistoryTable rows={data.data} />
        )}
      </CardContent>
    </Card>
  );
}

// ---------------------------------------------------------------------------
// Main
// ---------------------------------------------------------------------------

function CalibreLibraryDetail() {
  const { id } = useParams<{ id: string }>();
  const queryClient = useQueryClient();
  const libraryId = Number(id);
  const [activeTab, setActiveTab] = useState<TabId>("overview");
  useRealtimeInvalidate(["jobs"]);

  const libraryQuery = useQuery({
    queryKey: ["calibre-library", libraryId],
    queryFn: () => getCalibreLibrary(libraryId),
    retry: false,
    enabled: Number.isFinite(libraryId),
  });
  const { data: library, isLoading, isError } = libraryQuery;

  const syncMutation = useMutation({
    mutationFn: () => triggerCalibreSync(libraryId),
    onSettled: async () => {
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: ["calibre-sync-history", libraryId],
        }),
        queryClient.invalidateQueries({
          queryKey: ["calibre-library", libraryId],
        }),
        queryClient.invalidateQueries({ queryKey: ["calibre-libraries"] }),
        queryClient.invalidateQueries({
          queryKey: ["calibre-schedules", libraryId],
        }),
      ]);
    },
  });

  const renderTab = (tab: TabId) => {
    const active = activeTab === tab;
    switch (tab) {
      case "overview":
        return <OverviewTab libraryId={libraryId} active={active} />;
      case "books":
        return <BooksTab />;
      case "schedule":
        return <ScheduleTab libraryId={libraryId} active={active} />;
      case "backup":
        return <BackupTab />;
      case "history":
        return <HistoryTab libraryId={libraryId} active={active} />;
    }
  };

  if (!Number.isFinite(libraryId)) {
    return (
      <p role="alert" className="text-sm text-destructive">
        Invalid library id.
      </p>
    );
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex items-center gap-3">
        <Link
          to="/calibre/libraries"
          className={buttonVariants({ variant: "ghost", size: "sm" })}
        >
          <ChevronLeft className="mr-1 h-4 w-4" />
          Back to Calibre libraries
        </Link>
        <h1 className="text-2xl font-bold text-foreground">
          {library?.data.name ?? (isLoading ? "Loading..." : "Library")}
        </h1>
        <Button
          size="sm"
          variant="outline"
          className="ml-auto"
          aria-label={calibreLibrarySyncActionLabel(library?.data, libraryId)}
          onClick={() => syncMutation.mutate()}
          disabled={syncMutation.isPending}
        >
          {syncMutation.isPending ? (
            <Loader2 className="mr-1 h-4 w-4 animate-spin" />
          ) : (
            <RefreshCw className="mr-1 h-4 w-4" />
          )}
          Sync now
        </Button>
      </div>

      {isError && (
        <DataErrorState
          message="Couldn't load library."
          onRetry={() => libraryQuery.refetch()}
        />
      )}

      {!!library?.data.currentTitleConflicts?.length && (
        <TitleConflicts conflicts={library.data.currentTitleConflicts} />
      )}

      {!!library?.data.currentFieldConflicts?.length && (
        <FieldConflicts conflicts={library.data.currentFieldConflicts} />
      )}

      <Tabs
        value={activeTab}
        onValueChange={(next) => setActiveTab(next as TabId)}
      >
        <TabsList aria-label="Library sections">
          {TABS.map((tab) => (
            <TabsTrigger key={tab.id} value={tab.id}>
              {tab.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {TABS.map((tab) => (
          <TabsContent key={tab.id} value={tab.id}>
            {renderTab(tab.id)}
          </TabsContent>
        ))}
      </Tabs>
    </div>
  );
}

export default CalibreLibraryDetail;
