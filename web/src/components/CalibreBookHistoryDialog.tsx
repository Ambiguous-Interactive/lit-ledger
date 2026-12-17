import { useQuery } from "@tanstack/react-query";
import { History, Hash, Trash2, BookOpen } from "lucide-react";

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

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { useAuth } from "@/lib/auth-context";
import CalibreCopyEvidenceCard from "@/components/CalibreCopyEvidenceCard";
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
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog";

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

export interface CalibreBookHistoryDialogProps {
  bookId: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

export function CalibreBookHistoryDialog({
  bookId,
  open,
  onOpenChange,
}: CalibreBookHistoryDialogProps) {
  const enabled = open && Number.isFinite(bookId);
  const { principal, authorizationScope } = useAuth();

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
    enabled,
  });

  const book = bookQuery.data?.data;
  const canReviewCopies =
    book &&
    authorizationScope &&
    !authorizationScope.signal.aborted &&
    (principal?.instanceAdmin ||
      principal?.libraryRoles[String(book.libraryId)] === "library_admin");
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
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[85vh] max-w-3xl overflow-y-auto"
        data-testid="calibre-book-history-dialog"
      >
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <History className="h-5 w-5" />
            Book history
          </DialogTitle>
          <DialogDescription>
            Calibre presence observations, version hashes, and tombstones for
            this book.
          </DialogDescription>
        </DialogHeader>

        {!Number.isFinite(bookId) ? (
          <p role="alert" className="text-sm text-destructive">
            Invalid book id.
          </p>
        ) : (
          <div className="flex flex-col gap-6">
            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2 text-lg">
                  <BookOpen className="h-5 w-5" />
                  {bookQuery.isLoading ? (
                    <Skeleton className="h-6 w-48" />
                  ) : (
                    (book?.title ?? `Book #${bookId}`)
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

            {enabled && canReviewCopies && (
              <CalibreCopyEvidenceCard
                key={`${authorizationScope.id}:${bookId}`}
                bookId={bookId}
                scopeId={authorizationScope.id}
                authorizationSignal={authorizationScope.signal}
                onOpenSeparateBook={() => onOpenChange(false)}
              />
            )}

            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2 text-lg">
                  <Hash className="h-5 w-5" />
                  Versions
                </CardTitle>
              </CardHeader>
              <CardContent
                aria-busy={versionsQuery.isLoading ? "true" : undefined}
              >
                {versionsQuery.isLoading ? (
                  <Skeleton className="h-24 w-full" />
                ) : versionsQuery.isError ? (
                  <DataErrorState
                    message="Couldn't load versions."
                    onRetry={() => versionsQuery.refetch()}
                  />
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
                            <span title={version.hash}>
                              {shortHash(version.hash)}
                            </span>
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
              <CardContent
                aria-busy={presenceQuery.isLoading ? "true" : undefined}
              >
                {presenceQuery.isLoading ? (
                  <Skeleton className="h-48 w-full" />
                ) : presenceQuery.isError ? (
                  <DataErrorState
                    message="Couldn't load history."
                    onRetry={() => presenceQuery.refetch()}
                  />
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
                                    -- last hash{" "}
                                    {shortHash(entry.data.lastHash)}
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
        )}
      </DialogContent>
    </Dialog>
  );
}

export default CalibreBookHistoryDialog;
