import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";

import {
  cancelEnrichmentJob,
  getActiveEnrichmentJob,
  getEnrichmentJob,
  listEnrichmentJobs,
} from "@/lib/api";
import type { EnrichmentJob } from "@/lib/types";
import type { ActivityEntry } from "@/lib/activity-api";
import { formatRelativeTime } from "@/lib/format";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import DataErrorState from "@/components/DataErrorState";
import JobProgress from "@/components/JobProgress";
import JobsPanel from "@/components/JobsPanel";

/**
 * Project an [EnrichmentJob] into the [ActivityEntry] shape so the
 * shared [JobsPanel] renders the active card identically to the global
 * `/activity` feed. The page still owns the per-job detail view (with
 * per-book outcomes) and the history table — those are
 * enrichment-specific.
 */
function enrichmentToActivityEntry(job: EnrichmentJob): ActivityEntry {
  return {
    type: "enrichment_job",
    id: String(job.id),
    title: `Enrichment job #${job.id}`,
    status: job.status,
    progress: job.progress,
    startedAt: job.createdAt,
    detail: {
      jobId: job.id,
      totalBooks: job.totalBooks,
      processedBooks: job.processedBooks,
      succeededBooks: job.succeededBooks,
      failedBooks: job.failedBooks,
    },
  };
}

const bookPageSize = 50;
const pageButtonClassName =
  "aria-disabled:cursor-not-allowed aria-disabled:opacity-50 aria-disabled:hover:bg-card aria-disabled:active:translate-y-0";

function EnrichmentJobDetail({
  jobID,
  onBrowse,
}: {
  jobID: number;
  onBrowse: (jobID: number) => void;
}) {
  const queryClient = useQueryClient();
  const [selectedOffset, setSelectedOffset] = useState<number | null>(null);
  const offset = selectedOffset ?? 0;
  const detailQuery = useQuery({
    queryKey: ["enrichment-jobs", "detail", String(jobID), offset],
    queryFn: () => getEnrichmentJob(jobID, { limit: bookPageSize, offset }),
  });
  const cancelMutation = useMutation({
    mutationFn: () => cancelEnrichmentJob(jobID),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["enrichment-jobs"] });
    },
  });

  const detail = detailQuery.data?.data;
  const total = detail?.books.meta.total ?? 0;
  const previousOffset = offset - bookPageSize;
  const nextOffset = offset + bookPageSize;
  const canGoPrevious = previousOffset >= 0;
  const canGoNext = nextOffset < total;

  function changePage(pageOffset: number, canNavigate: boolean) {
    if (!canNavigate) return;
    onBrowse(jobID);
    setSelectedOffset(pageOffset);
  }

  return (
    <div className="flex flex-col gap-3">
      {detail && <JobProgress job={detail.job} books={detail.books.data} />}
      {detailQuery.isPending && (
        <p role="status" className="text-sm text-muted-foreground">
          Loading job detail…
        </p>
      )}
      {detailQuery.isError && (
        <DataErrorState
          message="Could not load job detail."
          onRetry={() => void detailQuery.refetch({ cancelRefetch: false })}
          compact
        />
      )}
      {(total > bookPageSize || selectedOffset !== null) && (
        <nav
          aria-label="Book outcome pages"
          className="flex flex-wrap items-center justify-end gap-2"
        >
          {detail && (
            <span role="status" className="text-sm text-muted-foreground">
              Books {offset + 1}–{offset + detail.books.data.length} of {total}
            </span>
          )}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className={pageButtonClassName}
            aria-disabled={!canGoPrevious}
            onClick={() => changePage(previousOffset, canGoPrevious)}
          >
            Previous
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className={pageButtonClassName}
            aria-disabled={!canGoNext}
            onClick={() => changePage(nextOffset, canGoNext)}
          >
            Next
          </Button>
        </nav>
      )}
      {(detail?.job.status === "queued" ||
        detail?.job.status === "running") && (
        <div>
          <Button
            variant="destructive"
            size="sm"
            disabled={cancelMutation.isPending}
            onClick={() => cancelMutation.mutate()}
          >
            Cancel job
          </Button>
        </div>
      )}
    </div>
  );
}

function EnrichmentJobs() {
  // Realtime invalidation: every status / progress transition for an
  // enrichment job (queued → running → succeeded / failed / cancelled,
  // and per-row processedBooks tick) is published on the `jobs` topic.
  // The hook drives `queryClient.invalidateQueries(["enrichment-jobs",
  // ...])` so the active card, the detail panel, and the recent-jobs
  // list refresh on every event without polling.
  useRealtimeInvalidate(["jobs"]);
  const [selectedJobID, setSelectedJobID] = useState<number | null>(null);

  const activeJobQuery = useQuery({
    queryKey: ["enrichment-jobs", "active"],
    queryFn: getActiveEnrichmentJob,
  });

  const recentJobsQuery = useQuery({
    queryKey: ["enrichment-jobs", "list"],
    queryFn: () => listEnrichmentJobs({ limit: 20, offset: 0 }),
  });

  const detailJobID = selectedJobID ?? activeJobQuery.data?.data?.id ?? null;

  const renderJobRow = (job: EnrichmentJob) => (
    <TableRow
      key={job.id}
      className="cursor-pointer"
      onClick={() => setSelectedJobID(job.id)}
    >
      <TableCell>
        <Button
          type="button"
          size="sm"
          variant="link"
          className="h-auto p-0"
          aria-current={job.id === detailJobID}
        >
          #{job.id}
        </Button>
      </TableCell>
      <TableCell>{job.status}</TableCell>
      <TableCell>
        {job.processedBooks} / {job.totalBooks}
      </TableCell>
      <TableCell className="text-muted-foreground">
        {formatRelativeTime(job.createdAt)}
      </TableCell>
    </TableRow>
  );

  return (
    <div className="flex flex-col gap-6">
      <h1 className="text-3xl font-bold text-foreground">Enrichment Jobs</h1>

      {/* Active-job summary card uses the shared <JobsPanel> projection
          so the enrichment page renders the active card identically to
          the global /activity feed. The per-book detail JobProgress
          stays below — it carries the failure-row list which is
          enrichment-specific and not part of the global panel. */}
      <section
        aria-labelledby="enrichment-active-heading"
        className="flex flex-col gap-3"
      >
        <h2 id="enrichment-active-heading" className="text-xl font-semibold">
          Active job
        </h2>
        <JobsPanel
          entries={
            activeJobQuery.data?.data
              ? [enrichmentToActivityEntry(activeJobQuery.data.data)]
              : []
          }
          isLoading={activeJobQuery.isLoading}
          isError={activeJobQuery.isError}
        />
      </section>

      <Card className="p-4">
        <h2 className="mb-3 text-xl font-semibold">Job detail</h2>
        {detailJobID === null ? (
          <p className="text-sm text-muted-foreground">
            No active or selected job.
          </p>
        ) : (
          <EnrichmentJobDetail
            key={detailJobID}
            jobID={detailJobID}
            onBrowse={setSelectedJobID}
          />
        )}
      </Card>

      <Card className="p-4">
        <h2 className="mb-3 text-xl font-semibold">Recent jobs</h2>
        {recentJobsQuery.isLoading ? (
          <p className="text-sm text-muted-foreground">Loading…</p>
        ) : !recentJobsQuery.data || recentJobsQuery.data.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">No recent jobs.</p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>ID</TableHead>
                <TableHead>Status</TableHead>
                <TableHead>Processed</TableHead>
                <TableHead>Created</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>{recentJobsQuery.data.data.map(renderJobRow)}</TableBody>
          </Table>
        )}
      </Card>
    </div>
  );
}

export default EnrichmentJobs;
