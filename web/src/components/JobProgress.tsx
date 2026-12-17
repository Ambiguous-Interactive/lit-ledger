import type { EnrichmentJob, EnrichmentJobBook } from "@/lib/types";

import { Badge } from "@/components/ui/badge";

/**
 * Visual progress bar + per-book outcome list for a bulk enrichment job.
 *
 * The component is intentionally presentational — polling, refetch, and
 * cancel-action wiring all live in the parent (Library page header,
 * EnrichmentJobs page). Keeping JobProgress dumb means it renders
 * predictably from a single in-flight or terminal job snapshot.
 */
export interface JobProgressProps {
  job: EnrichmentJob;
  books?: EnrichmentJobBook[];
}

function statusVariant(
  status: EnrichmentJobBook["status"],
): "default" | "secondary" | "destructive" {
  switch (status) {
    case "succeeded":
      return "default";
    case "failed":
      return "destructive";
    case "skipped":
    case "pending":
    default:
      return "secondary";
  }
}

function JobProgress({ job, books }: JobProgressProps) {
  const percent = Math.min(100, Math.round(job.progress * 100));
  let pendingLabel = "pending";
  if (job.status !== "queued" && job.status !== "running") {
    pendingLabel = job.startedAt ? "outcome unknown" : "not started";
  }
  return (
    <div className="flex flex-col gap-3" data-testid="job-progress">
      <div className="flex items-baseline justify-between">
        <span className="text-sm font-medium text-foreground">
          {job.processedBooks} / {job.totalBooks} books processed
        </span>
        <span
          className="text-xs text-muted-foreground"
          data-testid="job-progress-pct"
        >
          {percent}%
        </span>
      </div>
      <div
        className="h-2 w-full overflow-hidden rounded-full bg-muted"
        role="progressbar"
        aria-valuenow={job.processedBooks}
        aria-valuemin={0}
        aria-valuemax={job.totalBooks}
        aria-label="Bulk enrichment progress"
      >
        <div
          className="h-full bg-primary transition-all duration-300"
          style={{ width: `${percent}%` }}
        />
      </div>
      <div className="flex flex-wrap gap-2 text-xs text-muted-foreground">
        <Badge variant="default">{job.succeededBooks} succeeded</Badge>
        <Badge variant="destructive">{job.failedBooks} failed</Badge>
        <Badge variant="secondary">status: {job.status}</Badge>
        {job.lastError && (
          <span className="text-destructive">Error: {job.lastError}</span>
        )}
      </div>
      {books && books.length > 0 && (
        <ul
          className="mt-2 max-h-64 overflow-y-auto rounded-md border border-border bg-card p-2 text-xs"
          data-testid="job-progress-books"
        >
          {books.map((book) => (
            <li
              key={`${book.jobId}-${book.bookId}`}
              className="flex items-center justify-between border-b border-border py-1 last:border-b-0"
            >
              <span>Book #{book.bookId}</span>
              <Badge variant={statusVariant(book.status)}>
                {book.status === "pending" ? pendingLabel : book.status}
              </Badge>
              {book.error && (
                <span
                  className="ml-2 truncate text-destructive"
                  title={book.error}
                >
                  {book.error}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export default JobProgress;
