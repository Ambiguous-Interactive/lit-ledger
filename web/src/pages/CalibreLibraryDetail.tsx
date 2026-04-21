import { useRef, useState } from "react";
import { useParams, useNavigate, Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  ChevronLeft,
  RefreshCw,
  Loader2,
  AlertCircle,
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
  CalibreSchedule,
  CreateCalibreScheduleRequest,
  ScheduleKind,
  CalibreSyncLog,
} from "@/lib/types";
import { formatDate, formatRelativeTime } from "@/lib/format";
import { cn } from "@/lib/utils";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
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

type TabId = "overview" | "books" | "schedule" | "backup" | "history";

const TABS: { id: TabId; label: string }[] = [
  { id: "overview", label: "Overview" },
  { id: "books", label: "Books" },
  { id: "schedule", label: "Schedule" },
  { id: "backup", label: "Backup" },
  { id: "history", label: "History" },
];

// ---------------------------------------------------------------------------
// Overview tab
// ---------------------------------------------------------------------------

function OverviewTab({ libraryId }: { libraryId: number }) {
  const { data: library } = useQuery({
    queryKey: ["calibre-library", libraryId],
    queryFn: () => getCalibreLibrary(libraryId),
    retry: false,
  });
  const { data: history, isLoading } = useQuery({
    queryKey: ["calibre-sync-history", libraryId, { limit: 5 }],
    queryFn: () => getCalibreSyncHistory(libraryId, { limit: 5 }),
    retry: false,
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
                  <Badge variant="default">Active</Badge>
                ) : (
                  <Badge variant="outline">Inactive</Badge>
                )}
              </div>
              <div>
                <span className="text-muted-foreground">Added: </span>
                {formatDate(lib.createdAt)}
              </div>
              <div>
                <span className="text-muted-foreground">Last sync: </span>
                {lib.lastSyncAt
                  ? formatRelativeTime(lib.lastSyncAt)
                  : "Never"}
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

function SyncHistoryTable({ rows }: { rows: CalibreSyncLog[] }) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Started</TableHead>
          <TableHead>Status</TableHead>
          <TableHead className="text-right">Added</TableHead>
          <TableHead className="text-right">Updated</TableHead>
          <TableHead className="text-right">Skipped</TableHead>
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
              >
                {row.status}
              </Badge>
            </TableCell>
            <TableCell className="text-right">{row.booksAdded}</TableCell>
            <TableCell className="text-right">{row.booksUpdated}</TableCell>
            <TableCell className="text-right">{row.booksSkipped}</TableCell>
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
      invalidate();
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
            <Badge variant={existing.enabled ? "default" : "outline"}>
              {existing.enabled ? "Enabled" : "Paused"}
            </Badge>
          ) : (
            <Badge variant="secondary">Not configured</Badge>
          )}
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex gap-2">
          <Button
            type="button"
            size="sm"
            variant={state.mode === "interval" ? "secondary" : "outline"}
            onClick={() => setState({ ...state, mode: "interval" })}
          >
            Interval
          </Button>
          <Button
            type="button"
            size="sm"
            variant={state.mode === "cron" ? "secondary" : "outline"}
            onClick={() => setState({ ...state, mode: "cron" })}
          >
            Cron
          </Button>
        </div>

        {state.mode === "interval" ? (
          <div className="space-y-2">
            <label
              className="text-sm font-medium"
              htmlFor={`${kind}-interval`}
            >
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
            onChange={(e) =>
              setState({ ...state, enabled: e.target.checked })
            }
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

        {error && (
          <div
            role="alert"
            className="flex items-start gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        <div className="flex gap-2">
          <Button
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
                onClick={() => setConfirmDelete(false)}
              >
                Cancel
              </Button>
              <Button
                variant="destructive"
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

function ScheduleTab({ libraryId }: { libraryId: number }) {
  const query = useQuery({
    queryKey: ["calibre-schedules", libraryId],
    queryFn: () => listCalibreSchedules(libraryId),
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
      <div role="alert" className="flex items-center gap-3 text-sm text-destructive">
        <span>Failed to load schedules.</span>
        <Button size="sm" variant="outline" onClick={() => query.refetch()}>
          Retry
        </Button>
      </div>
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
          Full-library backups are configured under the dedicated Calibre
          Backup page. It supports verification, restore, retention policies,
          and manual runs across all registered libraries.
        </p>
        <Button asChild>
          <Link to="/backup/calibre">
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

function HistoryTab({ libraryId }: { libraryId: number }) {
  const query = useQuery({
    queryKey: ["calibre-sync-history", libraryId, { limit: 50 }],
    queryFn: () => getCalibreSyncHistory(libraryId, { limit: 50 }),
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
          <div
            role="alert"
            className="flex items-center gap-3 text-sm text-destructive"
          >
            <span>Failed to load sync history.</span>
            <Button
              size="sm"
              variant="outline"
              onClick={() => query.refetch()}
            >
              Retry
            </Button>
          </div>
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
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const libraryId = Number(id);
  const [activeTab, setActiveTab] = useState<TabId>("overview");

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

  const tabRefs = useRef<Record<TabId, HTMLButtonElement | null>>({
    overview: null,
    books: null,
    schedule: null,
    backup: null,
    history: null,
  });

  const tabId = (t: TabId) => `calibre-tab-${t}`;
  const panelId = (t: TabId) => `calibre-tabpanel-${t}`;

  const onTabKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const currentIdx = TABS.findIndex((t) => t.id === activeTab);
    if (currentIdx < 0) return;
    let nextIdx: number | null = null;
    if (e.key === "ArrowRight") {
      nextIdx = (currentIdx + 1) % TABS.length;
    } else if (e.key === "ArrowLeft") {
      nextIdx = (currentIdx - 1 + TABS.length) % TABS.length;
    } else if (e.key === "Home") {
      nextIdx = 0;
    } else if (e.key === "End") {
      nextIdx = TABS.length - 1;
    }
    if (nextIdx !== null) {
      e.preventDefault();
      const next = TABS[nextIdx];
      if (next) {
        setActiveTab(next.id);
        tabRefs.current[next.id]?.focus();
      }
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
        <Button
          variant="ghost"
          size="sm"
          onClick={() => navigate("/calibre/libraries")}
        >
          <ChevronLeft className="mr-1 h-4 w-4" />
          Back
        </Button>
        <h1 className="text-2xl font-bold text-foreground">
          {library?.data?.name ?? (isLoading ? "Loading..." : "Library")}
        </h1>
        <Button
          size="sm"
          variant="outline"
          className="ml-auto"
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
        <div
          role="alert"
          className="flex items-center gap-3 text-sm text-destructive"
        >
          <span>Failed to load library.</span>
          <Button
            size="sm"
            variant="outline"
            onClick={() => libraryQuery.refetch()}
          >
            Retry
          </Button>
        </div>
      )}

      <div
        className="flex gap-1 border-b border-border"
        role="tablist"
        aria-label="Library sections"
        onKeyDown={onTabKeyDown}
      >
        {TABS.map((tab) => {
          const active = activeTab === tab.id;
          return (
            <button
              key={tab.id}
              ref={(el) => {
                tabRefs.current[tab.id] = el;
              }}
              type="button"
              role="tab"
              id={tabId(tab.id)}
              aria-controls={panelId(tab.id)}
              aria-selected={active}
              tabIndex={active ? 0 : -1}
              onClick={() => setActiveTab(tab.id)}
              className={cn(
                "px-4 py-2 text-sm font-medium transition-colors",
                active
                  ? "border-b-2 border-primary text-foreground"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {tab.label}
            </button>
          );
        })}
      </div>

      <div
        role="tabpanel"
        id={panelId(activeTab)}
        aria-labelledby={tabId(activeTab)}
      >
        {activeTab === "overview" && <OverviewTab libraryId={libraryId} />}
        {activeTab === "books" && <BooksTab />}
        {activeTab === "schedule" && <ScheduleTab libraryId={libraryId} />}
        {activeTab === "backup" && <BackupTab />}
        {activeTab === "history" && <HistoryTab libraryId={libraryId} />}
      </div>
    </div>
  );
}

export default CalibreLibraryDetail;
