import { useState } from "react";
import {
  useQuery,
  useMutation,
  useQueryClient,
  type Query,
} from "@tanstack/react-query";

import {
  cancelEnrichmentJob,
  getActiveEnrichmentJob,
  getEnrichmentJob,
  listEnrichmentJobs,
  type EnrichmentJobDetail,
} from "@/lib/api";
import type { EnrichmentJob, ItemResponse } from "@/lib/types";
import { formatRelativeTime } from "@/lib/format";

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
import JobProgress from "@/components/JobProgress";

function EnrichmentJobs() {
  const queryClient = useQueryClient();
  const [selectedJobID, setSelectedJobID] = useState<number | null>(null);

  // Conditional polling: when no active job exists, the active-job query
  // pauses entirely. When a job IS active, we poll every 2s while it's
  // queued/running and stop the moment it transitions to a terminal
  // status. The recent-jobs list still polls so newly-completed jobs
  // surface promptly, but slows from 5s to 15s when nothing is active.
  const activeJobQuery = useQuery({
    queryKey: ["enrichment-jobs", "active"],
    queryFn: getActiveEnrichmentJob,
    refetchInterval: (q: Query<ItemResponse<EnrichmentJob | null>>) => {
      const data = q.state.data?.data;
      if (!data) return false;
      if (
        data.status === "completed" ||
        data.status === "failed" ||
        data.status === "cancelled"
      ) {
        return false;
      }
      return 2000;
    },
  });

  const hasActiveJob = activeJobQuery.data?.data != null;
  const recentJobsQuery = useQuery({
    queryKey: ["enrichment-jobs", "list"],
    queryFn: () => listEnrichmentJobs({ limit: 20, offset: 0 }),
    // Poll the history aggressively while a job is in flight so the
    // newly-finished row shows up promptly; otherwise back off so an idle
    // tab doesn't burn 12 hits/min on a stable page.
    refetchInterval: hasActiveJob ? 5000 : 15000,
  });

  const detailJobID = selectedJobID ?? activeJobQuery.data?.data?.id ?? null;
  const detailQuery = useQuery({
    queryKey: ["enrichment-jobs", "detail", detailJobID],
    queryFn: () =>
      detailJobID === null
        ? Promise.reject(new Error("no job selected"))
        : getEnrichmentJob(detailJobID, { limit: 50, offset: 0 }),
    enabled: detailJobID !== null,
    // Stop polling once the SELECTED job is terminal — viewing a completed
    // job in the history view should not hit /api/enrichment/jobs/:id every
    // 2s indefinitely.
    refetchInterval: (q: Query<ItemResponse<EnrichmentJobDetail>>) => {
      if (detailJobID === null) return false;
      const job = q.state.data?.data?.job;
      if (!job) return 2000;
      if (
        job.status === "completed" ||
        job.status === "failed" ||
        job.status === "cancelled"
      ) {
        return false;
      }
      return 2000;
    },
  });

  const cancelMutation = useMutation({
    mutationFn: (id: number) => cancelEnrichmentJob(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["enrichment-jobs"] });
    },
  });

  const renderJobRow = (job: EnrichmentJob) => (
    <TableRow
      key={job.id}
      className="cursor-pointer"
      onClick={() => setSelectedJobID(job.id)}
    >
      <TableCell>#{job.id}</TableCell>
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

      <Card className="p-4">
        <h2 className="mb-3 text-xl font-semibold">Active job</h2>
        {detailQuery.isLoading ? (
          <p className="text-sm text-muted-foreground">Loading…</p>
        ) : !detailQuery.data ? (
          <p className="text-sm text-muted-foreground">
            No active or selected job.
          </p>
        ) : (
          <div className="flex flex-col gap-3">
            <JobProgress
              job={detailQuery.data.data.job}
              books={detailQuery.data.data.books.data}
            />
            {(detailQuery.data.data.job.status === "queued" ||
              detailQuery.data.data.job.status === "running") && (
              <div>
                <Button
                  variant="destructive"
                  size="sm"
                  disabled={cancelMutation.isPending}
                  onClick={() =>
                    cancelMutation.mutate(detailQuery.data.data.job.id)
                  }
                >
                  Cancel job
                </Button>
              </div>
            )}
          </div>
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
