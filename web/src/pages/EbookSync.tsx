import { useState, useCallback, useMemo } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  RefreshCw,
  Plus,
  Trash2,
  Play,
  Square,
  Copy,
  CheckCircle2,
  AlertCircle,
  Loader2,
  FolderOpen,
  Webhook,
  Rss,
  History,
} from "lucide-react";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { PathInputWithBrowser } from "@/components/filesystem";
import { Select } from "@/components/ui/select";
import DataErrorState from "@/components/DataErrorState";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import {
  getSyncConfigs,
  createSyncConfig,
  deleteSyncConfig,
  startSyncWatcher,
  stopSyncWatcher,
  getSyncEvents,
} from "@/lib/api";
import { formatDate } from "@/lib/format";
import type { EbookSyncConfig, CreateSyncConfigRequest } from "@/lib/types";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";
import { useAuth } from "@/lib/auth-context";
import { adminLibraryTargets } from "@/lib/library-targets";
import type { EbookSyncEvent } from "@/lib/types";

function generateSecret(): string {
  const array = new Uint8Array(32);
  crypto.getRandomValues(array);
  return Array.from(array, (b) => b.toString(16).padStart(2, "0")).join("");
}

function statusBadgeVariant(
  status: string,
): "default" | "secondary" | "destructive" | "outline" {
  switch (status) {
    case "completed":
      return "default";
    case "processing":
      return "secondary";
    case "failed":
      return "destructive";
    default:
      return "outline";
  }
}

function statusColor(status: string): string {
  switch (status) {
    case "completed":
      return "bg-success-bg text-foreground hover:bg-success-bg";
    case "processing":
      return "bg-warning-bg text-foreground hover:bg-warning-bg";
    case "failed":
      return "bg-destructive/10 text-foreground hover:bg-destructive/10";
    default:
      return "";
  }
}

function syncEventStatusLabel(evt: EbookSyncEvent): string {
  return `Sync event ${evt.fileName} status ${evt.status} (event ${evt.id})`;
}

function syncConfigActionLabel(
  action: "Start" | "Stop" | "Delete",
  config: EbookSyncConfig,
): string {
  const suffix = action === "Delete" ? " sync config" : "";
  return `${action} ${config.name}${suffix} (config ${config.id})`;
}

function syncConfigWebhookCopyLabel(config: EbookSyncConfig): string {
  return `Copy ${config.name} webhook URL (config ${config.id})`;
}

function syncConfigStatusText(config: EbookSyncConfig): string {
  return config.isActive ? "Active" : "Inactive";
}

function syncConfigMethodText(config: EbookSyncConfig): string {
  return config.method.replace("_", " ");
}

function syncConfigStatusBadgeLabel(config: EbookSyncConfig): string {
  return `Sync config ${config.name} status ${syncConfigStatusText(config)} (config ${config.id})`;
}

function syncConfigMethodBadgeLabel(config: EbookSyncConfig): string {
  return `Sync config ${config.name} method ${syncConfigMethodText(config)} (config ${config.id})`;
}

function syncConfigRunningBadgeLabel(config: EbookSyncConfig): string {
  return `Sync config ${config.name} watcher status Running (config ${config.id})`;
}

// ---- Create Config Dialog ----

function CreateConfigSection() {
  const queryClient = useQueryClient();
  const { principal, status: authStatus } = useAuth();
  const libraryTargets = useMemo(
    () => adminLibraryTargets(principal),
    [principal],
  );
  const [showForm, setShowForm] = useState(false);
  const [libraryId, setLibraryId] = useState<number | undefined>();
  const [name, setName] = useState("");
  const [method, setMethod] = useState("folder_watch");
  const [folderPath, setFolderPath] = useState("");
  const [webhookSecret, setWebhookSecret] = useState("");

  const mutation = useMutation({
    mutationFn: (data: CreateSyncConfigRequest) => createSyncConfig(data),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["syncConfigs"] });
      setShowForm(false);
      setName("");
      setMethod("folder_watch");
      setFolderPath("");
      setWebhookSecret("");
    },
  });

  const selectedLibraryId =
    libraryId !== undefined &&
    libraryTargets.some((target) => target.id === libraryId)
      ? libraryId
      : libraryTargets[0]?.id;
  const targetLibraryId =
    principal?.instanceAdmin === true ? undefined : selectedLibraryId;
  const noLibraryAdminTargets =
    authStatus === "authenticated" &&
    principal?.instanceAdmin !== true &&
    libraryTargets.length === 0;
  const targetReady =
    authStatus === "authenticated" &&
    (principal?.instanceAdmin === true || targetLibraryId !== undefined);

  const handleSubmit = useCallback(() => {
    if (!targetReady) {
      return;
    }
    const data: CreateSyncConfigRequest = {
      name,
      method,
    };
    if (targetLibraryId !== undefined) {
      data.libraryId = targetLibraryId;
    }
    if (method === "folder_watch") {
      data.folderPath = folderPath;
    }
    if (method === "webhook") {
      data.webhookSecret = webhookSecret || generateSecret();
    }
    mutation.mutate(data);
  }, [
    name,
    method,
    folderPath,
    webhookSecret,
    targetLibraryId,
    targetReady,
    mutation,
  ]);

  if (!showForm) {
    return (
      <Button onClick={() => setShowForm(true)}>
        <Plus className="mr-2 h-4 w-4" />
        Add Sync Config
      </Button>
    );
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>New Sync Configuration</CardTitle>
        <CardDescription>Set up a new ebook sync source.</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="space-y-2">
          <label className="text-sm font-medium" htmlFor="ebook-sync-name">
            Name
          </label>
          <Input
            id="ebook-sync-name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="My ebook folder"
          />
        </div>

        {libraryTargets.length > 0 && (
          <div className="space-y-2">
            <label className="text-sm font-medium" htmlFor="ebook-sync-library">
              Library
            </label>
            <Select
              id="ebook-sync-library"
              value={String(selectedLibraryId)}
              onChange={(e) => setLibraryId(Number(e.target.value))}
            >
              {libraryTargets.map((target) => (
                <option key={target.id} value={target.id}>
                  {target.label}
                </option>
              ))}
            </Select>
          </div>
        )}

        <div className="space-y-2">
          <label className="text-sm font-medium" htmlFor="ebook-sync-method">
            Method
          </label>
          <Select
            id="ebook-sync-method"
            value={method}
            onChange={(e) => setMethod(e.target.value)}
          >
            <option value="folder_watch">Folder Watch</option>
            <option value="webhook">Webhook</option>
          </Select>
        </div>

        {method === "folder_watch" && (
          <div className="space-y-2">
            <label className="text-sm font-medium" htmlFor="ebook-sync-folder">
              Folder Path
            </label>
            <PathInputWithBrowser
              id="ebook-sync-folder"
              value={folderPath}
              onChange={setFolderPath}
              purposeHint="writable_dir"
              browseTitle="Choose ebook folder"
            />
          </div>
        )}

        {method === "webhook" && (
          <div className="space-y-2">
            <label
              className="text-sm font-medium"
              htmlFor="ebook-sync-webhook-secret"
            >
              Webhook Secret
            </label>
            <div className="flex gap-2">
              <Input
                id="ebook-sync-webhook-secret"
                value={webhookSecret}
                onChange={(e) => setWebhookSecret(e.target.value)}
                placeholder="Auto-generated if empty"
                className="flex-1"
              />
              <Button
                variant="outline"
                onClick={() => setWebhookSecret(generateSecret())}
              >
                Generate
              </Button>
            </div>
          </div>
        )}

        {mutation.isError && (
          <div className="flex items-start gap-2 rounded-lg border border-destructive/50 bg-destructive/10 p-3 text-sm text-destructive">
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{(mutation.error as Error).message}</span>
          </div>
        )}

        {noLibraryAdminTargets && (
          <div
            className="flex items-start gap-2 rounded-lg border border-warning/50 bg-warning/10 p-3 text-sm text-warning-foreground"
            role="status"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>
              Library admin access is required to create sync configs.
            </span>
          </div>
        )}

        <div className="flex gap-2">
          <Button
            onClick={handleSubmit}
            disabled={!name || !targetReady || mutation.isPending}
          >
            {mutation.isPending ? (
              <>
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                Creating...
              </>
            ) : (
              "Create"
            )}
          </Button>
          <Button variant="outline" onClick={() => setShowForm(false)}>
            Cancel
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

// ---- Config Card ----

function ConfigCard({ config }: { config: EbookSyncConfig }) {
  const queryClient = useQueryClient();
  const [copied, setCopied] = useState<string | null>(null);

  const deleteMut = useMutation({
    mutationFn: () => deleteSyncConfig(config.id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["syncConfigs"] });
    },
  });

  const startMut = useMutation({
    mutationFn: () => startSyncWatcher(config.id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["syncConfigs"] });
    },
  });

  const stopMut = useMutation({
    mutationFn: () => stopSyncWatcher(config.id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["syncConfigs"] });
    },
  });

  const copyToClipboard = useCallback((text: string, label: string) => {
    navigator.clipboard
      .writeText(text)
      .then(() => {
        setCopied(label);
        setTimeout(() => setCopied(null), 2000);
      })
      .catch(() => {
        setCopied(null);
      });
  }, []);

  const webhookUrl = `${window.location.origin}/api/webhooks/ebook-ready`;
  const webhookCopyKey = `webhook-${config.id}`;

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            {config.method === "folder_watch" ? (
              <FolderOpen className="h-5 w-5 text-primary" />
            ) : (
              <Webhook className="h-5 w-5 text-primary" />
            )}
            <CardTitle className="text-base">{config.name}</CardTitle>
          </div>
          <div className="flex items-center gap-2">
            <Badge
              variant={config.isActive ? "default" : "secondary"}
              aria-label={syncConfigStatusBadgeLabel(config)}
            >
              {syncConfigStatusText(config)}
            </Badge>
            <Badge
              variant="outline"
              aria-label={syncConfigMethodBadgeLabel(config)}
            >
              {syncConfigMethodText(config)}
            </Badge>
            {config.method === "folder_watch" && config.isRunning && (
              <Badge
                className="bg-success-bg text-foreground hover:bg-success-bg"
                aria-label={syncConfigRunningBadgeLabel(config)}
              >
                Running
              </Badge>
            )}
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        {config.method === "folder_watch" && config.folderPath && (
          <div className="text-sm">
            <span className="font-medium">Folder:</span>{" "}
            <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
              {config.folderPath}
            </code>
          </div>
        )}

        <div className="text-sm">
          <span className="font-medium">Patterns:</span>{" "}
          <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
            {config.filePatterns}
          </code>
        </div>

        {config.method === "webhook" && (
          <div className="space-y-2">
            <div className="flex items-center gap-2">
              <span className="text-sm font-medium">Webhook URL:</span>
              <Button
                variant="ghost"
                size="icon"
                className="h-6 w-6"
                aria-label={syncConfigWebhookCopyLabel(config)}
                onClick={() => copyToClipboard(webhookUrl, webhookCopyKey)}
              >
                {copied === webhookCopyKey ? (
                  <CheckCircle2 className="h-3.5 w-3.5 text-success" />
                ) : (
                  <Copy className="h-3.5 w-3.5" />
                )}
              </Button>
            </div>
            <code className="block rounded bg-muted px-2 py-1 text-xs break-all">
              {webhookUrl}
            </code>

            {(config.webhookSecretConfigured || config.webhookSecret) && (
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium">Secret:</span>
                <span className="rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">
                  Configured (write-only)
                </span>
              </div>
            )}
          </div>
        )}

        <div className="text-xs text-muted-foreground">
          Created {formatDate(config.createdAt)}
        </div>

        <div className="flex gap-2 pt-2">
          {config.method === "folder_watch" && !config.isRunning && (
            <Button
              size="sm"
              variant="outline"
              aria-label={syncConfigActionLabel("Start", config)}
              onClick={() => startMut.mutate()}
              disabled={startMut.isPending}
            >
              <Play className="mr-1 h-3 w-3" />
              Start
            </Button>
          )}
          {config.method === "folder_watch" && config.isRunning && (
            <Button
              size="sm"
              variant="outline"
              aria-label={syncConfigActionLabel("Stop", config)}
              onClick={() => stopMut.mutate()}
              disabled={stopMut.isPending}
            >
              <Square className="mr-1 h-3 w-3" />
              Stop
            </Button>
          )}
          <Button
            size="sm"
            variant="ghost"
            aria-label={syncConfigActionLabel("Delete", config)}
            onClick={() => {
              if (
                window.confirm(
                  "Are you sure you want to delete this sync configuration?",
                )
              ) {
                deleteMut.mutate();
              }
            }}
            disabled={deleteMut.isPending}
            className="text-destructive hover:text-destructive"
          >
            <Trash2 className="mr-1 h-3 w-3" />
            Delete
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

// ---- Feed URL Section ----

function FeedSection() {
  const [copied, setCopied] = useState(false);
  const feedUrl = `${window.location.origin}/api/feeds/recent.xml`;

  const copyToClipboard = useCallback(() => {
    navigator.clipboard
      .writeText(feedUrl)
      .then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
      })
      .catch(() => {
        setCopied(false);
      });
  }, [feedUrl]);

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center gap-2">
          <Rss className="h-5 w-5 text-primary" />
          <CardTitle>Atom Feed</CardTitle>
        </div>
        <CardDescription>
          Subscribe to recently added books via an Atom feed reader.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        <div className="flex items-center gap-2">
          <code className="flex-1 rounded bg-muted px-2 py-1 text-xs break-all">
            {feedUrl}
          </code>
          <Button
            variant="outline"
            size="icon"
            aria-label="Copy Atom feed URL"
            onClick={copyToClipboard}
          >
            {copied ? (
              <CheckCircle2 className="h-4 w-4 text-success" />
            ) : (
              <Copy className="h-4 w-4" />
            )}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

// ---- Sync Events Section ----

const EVENTS_PER_PAGE = 10;

function SyncEventsSection() {
  const [page, setPage] = useState(0);

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ["syncEvents", page],
    queryFn: () =>
      getSyncEvents({ limit: EVENTS_PER_PAGE, offset: page * EVENTS_PER_PAGE }),
  });

  const events = data?.data ?? [];
  const total = data?.meta.total ?? 0;
  const totalPages = Math.ceil(total / EVENTS_PER_PAGE);

  return (
    <div className="space-y-4">
      <div className="flex items-center gap-2">
        <History className="h-5 w-5 text-primary" />
        <h2 className="text-lg font-semibold">Sync Events</h2>
      </div>

      <Card>
        <CardContent className="p-0">
          {isLoading ? (
            <div className="flex items-center justify-center py-12">
              <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
            </div>
          ) : isError ? (
            <div className="p-6">
              <DataErrorState
                message="Couldn't load sync events."
                onRetry={() => refetch()}
              />
            </div>
          ) : events.length === 0 ? (
            <div className="py-12 text-center text-sm text-muted-foreground">
              No sync events yet.
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Date</TableHead>
                  <TableHead>Source</TableHead>
                  <TableHead>File</TableHead>
                  <TableHead>Format</TableHead>
                  <TableHead>Status</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {events.map((evt) => (
                  <TableRow key={evt.id}>
                    <TableCell className="whitespace-nowrap">
                      {formatDate(evt.createdAt)}
                    </TableCell>
                    <TableCell className="capitalize">
                      {evt.source.replace("_", " ")}
                    </TableCell>
                    <TableCell
                      className="max-w-[200px] truncate"
                      title={evt.fileName}
                    >
                      {evt.fileName}
                    </TableCell>
                    <TableCell>
                      <Badge variant="outline">{evt.format}</Badge>
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant={statusBadgeVariant(evt.status)}
                        className={statusColor(evt.status)}
                        aria-label={syncEventStatusLabel(evt)}
                      >
                        {evt.status}
                      </Badge>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      {totalPages > 1 && (
        <div className="flex items-center justify-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => setPage((p) => Math.max(0, p - 1))}
            disabled={page === 0}
          >
            Previous
          </Button>
          <span className="text-sm text-muted-foreground">
            Page {page + 1} of {totalPages}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setPage((p) => Math.min(totalPages - 1, p + 1))}
            disabled={page >= totalPages - 1}
          >
            Next
          </Button>
        </div>
      )}
    </div>
  );
}

// ---- Main Page ----

function EbookSync() {
  // Realtime invalidation: sync watcher state transitions land on the
  // `ebook_sync` topic; in-flight ingestion progress (per-file rows)
  // arrives as `jobs` events. Both feed the configurations list, the
  // running indicator, and the events history.
  useRealtimeInvalidate(["jobs", "ebook_sync"]);

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ["syncConfigs"],
    queryFn: getSyncConfigs,
  });

  const configs = data?.data ?? [];

  return (
    <div className="space-y-8">
      <div className="flex items-center gap-3">
        <RefreshCw className="h-6 w-6 text-primary" />
        <h1 className="text-2xl font-bold">Ebook Sync</h1>
      </div>

      {/* Sync Configurations */}
      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="text-lg font-semibold">Sync Configurations</h2>
          <CreateConfigSection />
        </div>

        {isLoading ? (
          <div className="flex items-center justify-center py-12">
            <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
          </div>
        ) : isError ? (
          <DataErrorState
            message="Couldn't load configs."
            onRetry={() => refetch()}
          />
        ) : configs.length === 0 ? (
          <Card>
            <CardContent className="py-12 text-center text-sm text-muted-foreground">
              No sync configurations yet. Create one to get started.
            </CardContent>
          </Card>
        ) : (
          <div className="grid gap-4 md:grid-cols-2">
            {configs.map((cfg) => (
              <ConfigCard key={cfg.id} config={cfg} />
            ))}
          </div>
        )}
      </div>

      {/* Feed URL */}
      <FeedSection />

      {/* Sync Events */}
      <SyncEventsSection />
    </div>
  );
}

export default EbookSync;
