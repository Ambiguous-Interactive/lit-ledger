import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router-dom";
import type { CalibreCopyEvidence } from "@lit-ledger/domain";
import { inspectCalibreCopyRepair } from "@/lib/api";
import CalibreCopySplitPanel from "@/components/CalibreCopySplitPanel";
import DataErrorState from "@/components/DataErrorState";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";

function evidenceLabel(copy: CalibreCopyEvidence) {
  if (copy.evidenceStatus === "changed")
    return "Source changed. Review manually";
  if (copy.evidenceStatus === "missing")
    return "Source unavailable. Review manually";
  switch (copy.editionEvidence) {
    case "distinct":
      return "Distinct edition evidence";
    case "sameEdition":
      return "Matching edition evidence";
    case "single":
      return "Single source";
    case "ambiguous":
      return "Ambiguous edition. Review manually";
  }
}

export default function CalibreCopyEvidenceCard({
  bookId,
  scopeId,
  authorizationSignal,
  onOpenSeparateBook,
}: {
  bookId: number;
  scopeId: number;
  authorizationSignal: AbortSignal;
  onOpenSeparateBook: () => void;
}) {
  const queryClient = useQueryClient();
  const [selection, setSelection] = useState<{
    bookId: number;
    mappingId: number;
    calibreBookId: number;
  }>();
  const [created, setCreated] = useState<{
    originalId: number;
    newId: number;
  }>();
  const selectedCopy = selection?.bookId === bookId ? selection : undefined;
  const newBookId = created?.originalId === bookId ? created.newId : undefined;
  const query = useQuery({
    queryKey: ["calibre-copy-evidence", scopeId, bookId],
    queryFn: ({ signal }) =>
      inspectCalibreCopyRepair(
        bookId,
        AbortSignal.any([signal, authorizationSignal]),
      ),
    retry: false,
    staleTime: 0,
    refetchOnMount: "always",
  });
  const copies = query.data?.data.copies ?? [];
  const paused = query.fetchStatus === "paused";
  const checking = !paused && (query.isPending || query.isFetching);
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-lg">Calibre copies</CardTitle>
      </CardHeader>
      <CardContent aria-busy={checking}>
        {newBookId != null && (
          <div role="status" className="mb-4 flex flex-wrap items-center gap-2">
            <span>The Calibre copy now has its own book.</span>
            <Button asChild variant="outline" size="sm">
              <Link to={`/books/${newBookId}`} onClick={onOpenSeparateBook}>
                Open separate book
              </Link>
            </Button>
          </div>
        )}
        {paused ? (
          <DataErrorState message="Reconnect to check Calibre copies." />
        ) : checking ? (
          <Skeleton className="h-24 w-full" />
        ) : query.isError ? (
          <DataErrorState
            message="Couldn't load Calibre copies."
            onRetry={() => void query.refetch()}
          />
        ) : copies.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            No Calibre copies are linked to this book.
          </p>
        ) : (
          <ul className="divide-y">
            {copies.map((copy) => (
              <li
                key={copy.mappingId}
                className="space-y-3 py-3 first:pt-0 last:pb-0"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <p className="text-sm font-medium">
                    {copy.title || copy.libraryName}
                  </p>
                  <Badge variant="outline">{evidenceLabel(copy)}</Badge>
                </div>
                <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
                  <dt className="text-muted-foreground">Calibre library</dt>
                  <dd>{copy.libraryName}</dd>
                  <dt className="text-muted-foreground">Source ID</dt>
                  <dd>{copy.calibreBookId}</dd>
                  <dt className="text-muted-foreground">Source UUID</dt>
                  <dd className="break-all">{copy.sourceUuid || "Unknown"}</dd>
                  <dt className="text-muted-foreground">Publication date</dt>
                  <dd>{copy.publicationDate || "Unknown"}</dd>
                  <dt className="text-muted-foreground">ISBN</dt>
                  <dd>{copy.isbns.join(", ") || "Unknown"}</dd>
                  <dt className="text-muted-foreground">Available formats</dt>
                  <dd>
                    {copy.formats
                      .map((format) => format.toUpperCase())
                      .join(", ") ||
                      (copy.evidenceStatus === "verified" ? "None" : "Unknown")}
                  </dd>
                </dl>
                {copy.editionEvidence === "distinct" && !selectedCopy ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    aria-label={`Preview split for Calibre source ${copy.calibreBookId}`}
                    onClick={() =>
                      setSelection({
                        bookId,
                        mappingId: copy.mappingId,
                        calibreBookId: copy.calibreBookId,
                      })
                    }
                  >
                    Preview split
                  </Button>
                ) : null}
              </li>
            ))}
          </ul>
        )}
        {selectedCopy && (
          <CalibreCopySplitPanel
            key={selectedCopy.mappingId}
            bookId={bookId}
            scopeId={scopeId}
            mappingId={selectedCopy.mappingId}
            calibreBookId={selectedCopy.calibreBookId}
            authorizationSignal={authorizationSignal}
            evidenceRevision={query.dataUpdatedAt}
            canConfirm={
              !paused &&
              !checking &&
              !query.isError &&
              copies.some(
                (copy) =>
                  copy.mappingId === selectedCopy.mappingId &&
                  copy.editionEvidence === "distinct",
              )
            }
            onCancel={() => setSelection(undefined)}
            onSplit={(newId) => {
              setCreated({ originalId: bookId, newId });
              setSelection(undefined);
              void queryClient.invalidateQueries({ queryKey: ["books"] });
              void queryClient.invalidateQueries({
                queryKey: ["calibre-copy-evidence", scopeId, bookId],
              });
            }}
          />
        )}
      </CardContent>
    </Card>
  );
}
