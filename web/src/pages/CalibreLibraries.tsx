import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Plus,
  Grid3x3,
  List,
  Library as LibraryIcon,
  RefreshCw,
  ExternalLink,
  Loader2,
  AlertCircle,
  CheckCircle2,
  Clock,
} from "lucide-react";

import {
  getCalibreLibraries,
  createCalibreLibrary,
  triggerCalibreSync,
  listCalibreSchedules,
} from "@/lib/api";
import type { CalibreLibrary } from "@/lib/types";
import { formatRelativeTime, formatDate } from "@/lib/format";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { PathInputWithBrowser } from "@/components/filesystem";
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

type ViewMode = "grid" | "list";

function statusLabel(lib: CalibreLibrary): string {
  if (!lib.isActive) return "inactive";
  if (lib.lastSyncAt) return "synced";
  return "never synced";
}

function statusBadge(lib: CalibreLibrary) {
  const ariaLabel = `${lib.name} status ${statusLabel(lib)} (library ${lib.id})`;
  if (!lib.isActive) {
    return (
      <Badge variant="outline" aria-label={ariaLabel}>
        Inactive
      </Badge>
    );
  }
  if (lib.lastSyncAt) {
    return (
      <Badge variant="default" className="gap-1" aria-label={ariaLabel}>
        <CheckCircle2 className="h-3 w-3" />
        Synced
      </Badge>
    );
  }
  return (
    <Badge variant="secondary" className="gap-1" aria-label={ariaLabel}>
      <Clock className="h-3 w-3" />
      Never synced
    </Badge>
  );
}

function syncActionLabel(library: CalibreLibrary): string {
  return `Sync ${library.name} now (library ${library.id})`;
}

function NextScheduleLine({ libraryId }: { libraryId: number }) {
  const { data, isLoading, isError } = useQuery({
    queryKey: ["calibre-schedules", libraryId],
    queryFn: () => listCalibreSchedules(libraryId),
    retry: false,
  });

  if (isLoading) {
    return <Skeleton className="h-4 w-32" />;
  }
  if (isError || !data || data.length === 0) {
    return <span className="text-muted-foreground">No schedules</span>;
  }
  const enabled = data.filter((s) => s.enabled);
  if (enabled.length === 0) {
    return <span className="text-muted-foreground">All schedules paused</span>;
  }
  const parts = enabled.map((s) => {
    const when = s.nextRunAt ? formatRelativeTime(s.nextRunAt) : "pending";
    return `${s.kind}: ${when}`;
  });
  return <span>{parts.join(" / ")}</span>;
}

function AddLibraryDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated: () => void;
}) {
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [libraryPath, setLibraryPath] = useState("");
  const [error, setError] = useState<string | null>(null);

  const mutation = useMutation({
    mutationFn: () => createCalibreLibrary({ name, libraryPath }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["calibre-libraries"] });
      setName("");
      setLibraryPath("");
      setError(null);
      onCreated();
    },
    onError: (err: Error) => setError(err.message),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add Calibre library</DialogTitle>
          <DialogDescription>
            Register another Calibre library directory. The first sync runs on
            your next manual trigger or scheduled tick.
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          <div className="space-y-2">
            <label className="text-sm font-medium" htmlFor="new-library-name">
              Name
            </label>
            <Input
              id="new-library-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Home Library"
            />
          </div>
          <div className="space-y-2">
            <label className="text-sm font-medium" htmlFor="new-library-path">
              Path
            </label>
            <PathInputWithBrowser
              id="new-library-path"
              value={libraryPath}
              onChange={setLibraryPath}
              purposeHint="calibre_library"
              browseTitle="Choose Calibre library"
            />
          </div>
          {error && (
            <div className="flex items-start gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{error}</span>
            </div>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            onClick={() => mutation.mutate()}
            disabled={mutation.isPending || !name.trim() || !libraryPath.trim()}
          >
            {mutation.isPending ? (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            ) : (
              <Plus className="mr-2 h-4 w-4" />
            )}
            Add library
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function EmptyLibraries({ onAdd }: { onAdd: () => void }) {
  return (
    <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-dashed border-border py-20 text-center">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
        <LibraryIcon className="h-8 w-8 text-muted-foreground" />
      </div>
      <h2 className="text-xl font-semibold text-foreground">
        No Calibre libraries yet
      </h2>
      <p className="max-w-sm text-sm text-muted-foreground">
        Register a Calibre library to start syncing, scheduling, and tracking
        overlap across your fleet.
      </p>
      <Button onClick={onAdd}>
        <Plus className="mr-1 h-4 w-4" /> Add library
      </Button>
    </div>
  );
}

function LibraryCard({
  library,
  onSync,
  syncing,
}: {
  library: CalibreLibrary;
  onSync: (id: number) => void;
  syncing: boolean;
}) {
  const navigate = useNavigate();
  return (
    <Card className="flex flex-col">
      <CardHeader>
        <div className="flex items-start justify-between gap-2">
          <CardTitle className="text-lg">{library.name}</CardTitle>
          {statusBadge(library)}
        </div>
      </CardHeader>
      <CardContent className="flex flex-1 flex-col gap-3 text-sm">
        <code className="break-all rounded bg-muted px-2 py-1 text-xs text-foreground">
          {library.libraryPath}
        </code>
        <div className="space-y-1 text-muted-foreground">
          <div>
            Last sync:{" "}
            <span className="font-medium text-foreground">
              {library.lastSyncAt
                ? formatRelativeTime(library.lastSyncAt)
                : "Never"}
            </span>
          </div>
          <div className="flex items-center gap-1">
            Next:
            <NextScheduleLine libraryId={library.id} />
          </div>
          <div>
            Added:{" "}
            <span className="font-medium text-foreground">
              {formatDate(library.createdAt)}
            </span>
          </div>
        </div>
        <div className="mt-auto flex gap-2 pt-2">
          <Button
            size="sm"
            variant="outline"
            onClick={() => onSync(library.id)}
            disabled={syncing}
            aria-label={syncActionLabel(library)}
          >
            {syncing ? (
              <Loader2 className="mr-1 h-4 w-4 animate-spin" />
            ) : (
              <RefreshCw className="mr-1 h-4 w-4" />
            )}
            Sync now
          </Button>
          <Button
            size="sm"
            onClick={() => navigate(`/calibre/libraries/${library.id}`)}
          >
            View detail
            <ExternalLink className="ml-1 h-4 w-4" />
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

function CalibreLibraries() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  // Realtime invalidation: library state changes (created / inactive /
  // path edited) ride the `calibre_libraries` topic, while sync schedule
  // bookkeeping (next-run timestamp, paused/enabled flips) rides the
  // `schedules` topic. Both feed cards on this page; an event on either
  // refreshes the queries below without polling.
  useRealtimeInvalidate(["calibre_libraries", "schedules"]);
  const [viewMode, setViewMode] = useState<ViewMode>("grid");
  const [addOpen, setAddOpen] = useState(false);
  const [syncingId, setSyncingId] = useState<number | null>(null);

  const librariesQuery = useQuery({
    queryKey: ["calibre-libraries"],
    queryFn: getCalibreLibraries,
  });
  const { data, isLoading, isError } = librariesQuery;

  const syncMutation = useMutation({
    mutationFn: (id: number) => triggerCalibreSync(id),
    onMutate: (id) => setSyncingId(id),
    onSettled: async (_data, _err, id) => {
      setSyncingId(null);
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["calibre-libraries"] }),
        queryClient.invalidateQueries({
          queryKey: ["calibre-sync-history", id],
        }),
        queryClient.invalidateQueries({
          queryKey: ["calibre-library", id],
        }),
        queryClient.invalidateQueries({
          queryKey: ["calibre-schedules", id],
        }),
      ]);
    },
  });

  const libraries = data?.data ?? [];

  return (
    <div className="flex flex-col gap-6">
      <div className="flex items-center justify-between">
        <h1 className="text-3xl font-bold text-foreground">
          Calibre Libraries
        </h1>
        <div className="flex items-center gap-2">
          <Link
            to="/calibre/overlap"
            className={buttonVariants({ variant: "ghost", size: "sm" })}
          >
            Overlap analysis
          </Link>
          <Link
            to="/settings#backups"
            className={buttonVariants({ variant: "ghost", size: "sm" })}
          >
            Global backup config
          </Link>
          <Button onClick={() => setAddOpen(true)}>
            <Plus className="mr-1 h-4 w-4" /> Add library
          </Button>
        </div>
      </div>

      {libraries.length > 0 && (
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-1 rounded-md border border-border p-0.5">
            <Button
              variant={viewMode === "grid" ? "secondary" : "ghost"}
              size="sm"
              onClick={() => setViewMode("grid")}
              aria-label="Grid view"
            >
              <Grid3x3 className="h-4 w-4" />
            </Button>
            <Button
              variant={viewMode === "list" ? "secondary" : "ghost"}
              size="sm"
              onClick={() => setViewMode("list")}
              aria-label="List view"
            >
              <List className="h-4 w-4" />
            </Button>
          </div>
          <span className="text-sm text-muted-foreground">
            {libraries.length === 1
              ? "1 library"
              : `${libraries.length} libraries`}
          </span>
        </div>
      )}

      {isLoading ? (
        <div
          className="grid grid-cols-[repeat(auto-fill,minmax(260px,1fr))] gap-4"
          aria-busy="true"
        >
          {Array.from({ length: 3 }).map((_, i) => (
            <Skeleton key={i} className="h-48" />
          ))}
        </div>
      ) : isError ? (
        <DataErrorState
          message="Couldn't load Calibre libraries."
          onRetry={() => librariesQuery.refetch()}
        />
      ) : libraries.length === 0 ? (
        <EmptyLibraries onAdd={() => setAddOpen(true)} />
      ) : viewMode === "grid" ? (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(280px,1fr))] gap-4">
          {libraries.map((library) => (
            <LibraryCard
              key={library.id}
              library={library}
              onSync={(id) => syncMutation.mutate(id)}
              syncing={syncingId === library.id}
            />
          ))}
        </div>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Name</TableHead>
              <TableHead>Path</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Last sync</TableHead>
              <TableHead className="text-right">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {libraries.map((library) => (
              <TableRow key={library.id}>
                <TableCell className="font-medium">{library.name}</TableCell>
                <TableCell className="max-w-sm truncate font-mono text-xs">
                  {library.libraryPath}
                </TableCell>
                <TableCell>{statusBadge(library)}</TableCell>
                <TableCell className="text-muted-foreground">
                  {library.lastSyncAt
                    ? formatRelativeTime(library.lastSyncAt)
                    : "Never"}
                </TableCell>
                <TableCell className="text-right">
                  <div className="flex justify-end gap-2">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => syncMutation.mutate(library.id)}
                      disabled={syncingId === library.id}
                      aria-label={syncActionLabel(library)}
                    >
                      {syncingId === library.id ? (
                        <Loader2 className="h-4 w-4 animate-spin" />
                      ) : (
                        <RefreshCw className="h-4 w-4" />
                      )}
                    </Button>
                    <Button
                      size="sm"
                      onClick={() =>
                        navigate(`/calibre/libraries/${library.id}`)
                      }
                    >
                      Detail
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      <AddLibraryDialog
        open={addOpen}
        onOpenChange={setAddOpen}
        onCreated={() => setAddOpen(false)}
      />
    </div>
  );
}

export default CalibreLibraries;
