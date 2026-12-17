import { useMutation, useQuery } from "@tanstack/react-query";
import { ApiError } from "@lit-ledger/api-client";
import type { CalibreCopySplitProposal } from "@lit-ledger/domain";

import DataErrorState from "@/components/DataErrorState";
import { Button } from "@/components/ui/button";
import { applyCalibreCopySplit, inspectCalibreCopyRepair } from "@/lib/api";

export default function CalibreCopySplitPanel({
  bookId,
  scopeId,
  mappingId,
  calibreBookId,
  authorizationSignal,
  evidenceRevision,
  canConfirm,
  onCancel,
  onSplit,
}: {
  bookId: number;
  scopeId: number;
  mappingId: number;
  calibreBookId: number;
  authorizationSignal: AbortSignal;
  evidenceRevision: number;
  canConfirm: boolean;
  onCancel: () => void;
  onSplit: (newBookId: number) => void;
}) {
  const query = useQuery({
    queryKey: [
      "calibre-copy-split",
      scopeId,
      bookId,
      mappingId,
      evidenceRevision,
    ],
    queryFn: async ({ signal }) => {
      const response = await inspectCalibreCopyRepair(
        bookId,
        AbortSignal.any([signal, authorizationSignal]),
        mappingId,
      );
      if (!response.data.proposal)
        throw new Error("The source needs manual review.");
      return response.data.proposal;
    },
    staleTime: 0,
    refetchOnMount: "always",
    retry: false,
  });
  const split = useMutation({
    mutationFn: (proposal: CalibreCopySplitProposal) =>
      applyCalibreCopySplit(
        bookId,
        mappingId,
        proposal.token,
        authorizationSignal,
      ),
    onSuccess: ({ data }) => {
      if (!authorizationSignal.aborted) onSplit(data.bookId);
    },
  });
  const proposal = query.data;
  const changed = split.error instanceof ApiError && split.error.status === 409;
  return (
    <div className="mt-4 space-y-3 rounded-md border p-3 text-sm">
      <p className="font-medium">Split Calibre source {calibreBookId}</p>
      {query.fetchStatus === "paused" ? (
        <DataErrorState message="Reconnect to preview the split." />
      ) : query.isPending || query.isFetching ? (
        <p role="status">Checking affected editions and downloads…</p>
      ) : query.isError || !proposal ? (
        <DataErrorState
          message={
            query.error instanceof ApiError && query.error.status === 409
              ? query.error.message
              : "The split preview is unavailable. Check the source and try again."
          }
          onRetry={() => void query.refetch()}
        />
      ) : (
        <>
          <ul aria-label="Affected editions" className="space-y-2">
            {proposal.editions.map((edition) => (
              <li key={edition.editionId}>
                <p className="font-medium">Edition {edition.editionId}</p>
                <p>
                  Calibre downloads to move{" "}
                  {formatDownloads(edition.movedFormats)}
                </p>
                <p>
                  Calibre downloads to keep{" "}
                  {formatDownloads(edition.retainedFormats)}
                </p>
              </li>
            ))}
          </ul>
          <p>
            Reading history, curator edits, and published uploads will stay on
            the original book.
          </p>
          <Button
            type="button"
            size="sm"
            disabled={!canConfirm || split.isPending || split.isError}
            onClick={() => split.mutate(proposal)}
          >
            {split.isPending ? "Splitting…" : "Confirm split"}
          </Button>
        </>
      )}
      {split.isError && (
        <DataErrorState
          message={
            changed
              ? split.error.message
              : "The split could not be confirmed. You can retry the same split."
          }
          onRetry={() => {
            if (changed) {
              split.reset();
              void query.refetch();
            } else if (split.variables) {
              split.mutate(split.variables);
            }
          }}
        />
      )}
      <Button
        type="button"
        size="sm"
        variant="ghost"
        disabled={split.isPending}
        onClick={onCancel}
      >
        Cancel
      </Button>
    </div>
  );
}

function formatDownloads(formats: string[]) {
  return formats.length > 0
    ? formats.map((format) => format.toUpperCase()).join(", ")
    : "None";
}
