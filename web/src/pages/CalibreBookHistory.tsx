import { useParams, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, History, Hash, Trash2, BookOpen } from "lucide-react";

import {
  getBook,
  getCalibreBookPresence,
  getCalibreBookVersions,
  getCalibreLibraries,
} from "@/lib/api";
import type {
  CalibreBookPresence,
  CalibreBookTombstone,
  CalibreLibrary,
} from "@/lib/types";
import { formatDate, formatRelativeTime } from "@/lib/format";
import { cn } from "@/lib/utils";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";

type TimelineEntry =
  | { kind: "observation"; at: string; data: CalibreBookPresence }
  | { kind: "tombstone"; at: string; data: CalibreBookTombstone };

function buildTimeline(
  observations: CalibreBookPresence[],
  tombstones: CalibreBookTombstone[],
): TimelineEntry[] {
  const entries: TimelineEntry[] = [];
  for (const obs of observations) {
    entries.push({ kind: "observation", at: obs.observedAt, data: obs });
  }
  for (const tomb of tombstones) {
    if (tomb.removedAt) {
      entries.push({ kind: "tombstone", at: tomb.removedAt, data: tomb });
    } else {
      entries.push({ kind: "tombstone", at: tomb.lastSeenAt, data: tomb });
    }
  }
  return entries.sort(
    (a, b) => new Date(b.at).getTime() - new Date(a.at).getTime(),
  );
}

function libraryName(
  libraries: CalibreLibrary[] | undefined,
  id: number,
): string {
  const lib = libraries?.find((l) => l.id === id);
  return lib?.name ?? `Library #${id}`;
}

function shortHash(hash: string | null | undefined): string {
  if (!hash) return "(no hash)";
  return `${hash.slice(0, 8)}...${hash.slice(-4)}`;
}

function CalibreBookHistory() {
  const { bookId: bookIdParam } = useParams<{ bookId: string }>();
  const navigate = useNavigate();
  const bookId = Number(bookIdParam);

  const enabled = Number.isFinite(bookId);

  const bookQuery = useQuery({
    queryKey: ["book", bookId],
    queryFn: () => getBook(bookId),
    retry: false,
    enabled,
  });
  const presenceQuery = useQuery({
    queryKey: ["calibre-book-presence", bookId],
    queryFn: () => getCalibreBookPresence(bookId),
    retry: false,
    enabled,
  });
  const versionsQuery = useQuery({
    queryKey: ["calibre-book-versions", bookId],
    queryFn: () => getCalibreBookVersions(bookId),
    retry: false,
    enabled,
  });
  const librariesQuery = useQuery({
    queryKey: ["calibre-libraries"],
    queryFn: getCalibreLibraries,
  });

  if (!enabled) {
    return (
      <p role="alert" className="text-sm text-destructive">
        Invalid book id.
      </p>
    );
  }

  const book = bookQuery.data?.data;
  const observations = presenceQuery.data?.observations ?? [];
  const tombstones = presenceQuery.data?.tombstones ?? [];
  const versions = versionsQuery.data ?? [];
  const libraries = librariesQuery.data?.data;
  const timeline = buildTimeline(observations, tombstones);
  const empty =
    !presenceQuery.isLoading &&
    observations.length === 0 &&
    tombstones.length === 0;

  return (
    <div className="flex flex-col gap-6">
      <div className="flex items-center gap-3">
        <Button
          variant="ghost"
          size="sm"
          onClick={() => navigate("/calibre/overlap")}
        >
          <ChevronLeft className="mr-1 h-4 w-4" />
          Back
        </Button>
        <h1 className="flex items-center gap-2 text-2xl font-bold text-foreground">
          <History className="h-6 w-6" />
          Book history
        </h1>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-lg">
            <BookOpen className="h-5 w-5" />
            {bookQuery.isLoading ? (
              <Skeleton className="h-6 w-48" />
            ) : (
              book?.title ?? `Book #${bookId}`
            )}
          </CardTitle>
        </CardHeader>
        <CardContent className="text-sm">
          {book?.subtitle && (
            <p className="text-muted-foreground">{book.subtitle}</p>
          )}
          <p className="text-muted-foreground">
            ID: <span className="font-mono">{bookId}</span>
          </p>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-lg">
            <Hash className="h-5 w-5" />
            Versions
          </CardTitle>
        </CardHeader>
        <CardContent aria-busy={versionsQuery.isLoading ? "true" : undefined}>
          {versionsQuery.isLoading ? (
            <Skeleton className="h-24 w-full" />
          ) : versionsQuery.isError ? (
            <div
              role="alert"
              className="flex items-center gap-3 text-sm text-destructive"
            >
              <span>Failed to load versions.</span>
              <Button
                size="sm"
                variant="outline"
                onClick={() => versionsQuery.refetch()}
              >
                Retry
              </Button>
            </div>
          ) : versions.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              No versions tracked yet.
            </p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Hash</TableHead>
                  <TableHead>First seen</TableHead>
                  <TableHead>Last seen</TableHead>
                  <TableHead>Libraries</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {versions.map((version) => (
                  <TableRow key={version.hash}>
                    <TableCell className="font-mono text-xs">
                      <span title={version.hash}>{shortHash(version.hash)}</span>
                    </TableCell>
                    <TableCell className="text-sm">
                      {formatDate(version.firstSeenAt)}
                    </TableCell>
                    <TableCell className="text-sm">
                      {formatRelativeTime(version.lastSeenAt)}
                    </TableCell>
                    <TableCell>
                      <div className="flex flex-wrap gap-1">
                        {version.libraryIds.map((id) => (
                          <Badge key={id} variant="outline">
                            {libraryName(libraries, id)}
                          </Badge>
                        ))}
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="text-lg">Timeline</CardTitle>
        </CardHeader>
        <CardContent aria-busy={presenceQuery.isLoading ? "true" : undefined}>
          {presenceQuery.isLoading ? (
            <Skeleton className="h-48 w-full" />
          ) : presenceQuery.isError ? (
            <div
              role="alert"
              className="flex items-center gap-3 text-sm text-destructive"
            >
              <span>Failed to load history.</span>
              <Button
                size="sm"
                variant="outline"
                onClick={() => presenceQuery.refetch()}
              >
                Retry
              </Button>
            </div>
          ) : empty ? (
            <p className="text-sm text-muted-foreground">
              No history recorded yet for this book.
            </p>
          ) : (
            <ol className="relative border-l border-border pl-6">
              {timeline.map((entry, idx) => {
                const isTomb = entry.kind === "tombstone";
                return (
                  <li
                    key={`${entry.kind}-${idx}`}
                    className="mb-6 last:mb-0"
                  >
                    <span
                      className={cn(
                        "absolute -left-1.5 flex h-3 w-3 items-center justify-center rounded-full border-2 border-background",
                        isTomb ? "bg-destructive" : "bg-primary",
                      )}
                      aria-hidden="true"
                    />
                    <div className="flex items-center gap-2">
                      {isTomb ? (
                        <>
                          <Trash2 className="h-4 w-4 text-destructive" />
                          <Badge variant="destructive">Tombstone</Badge>
                        </>
                      ) : (
                        <Badge variant="default">Observed</Badge>
                      )}
                      <span className="text-xs text-muted-foreground">
                        {formatRelativeTime(entry.at)} --{" "}
                        {formatDate(entry.at)}
                      </span>
                    </div>
                    <div className="mt-1 text-sm">
                      {entry.kind === "observation" ? (
                        <>
                          Present in{" "}
                          <span className="font-medium">
                            {libraryName(libraries, entry.data.libraryId)}
                          </span>
                          {entry.data.fileHash && (
                            <span className="text-muted-foreground">
                              {" "}
                              -- {shortHash(entry.data.fileHash)}
                            </span>
                          )}
                        </>
                      ) : (
                        <>
                          Removed from{" "}
                          <span className="font-medium">
                            {libraryName(libraries, entry.data.libraryId)}
                          </span>
                          {entry.data.lastHash && (
                            <span className="text-muted-foreground">
                              {" "}
                              -- last hash {shortHash(entry.data.lastHash)}
                            </span>
                          )}
                        </>
                      )}
                    </div>
                  </li>
                );
              })}
            </ol>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

export default CalibreBookHistory;
