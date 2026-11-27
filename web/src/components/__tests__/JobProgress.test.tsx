import { describe, expect, it } from "vitest";

import { renderWithProviders, screen } from "@/test/test-utils";
import JobProgress from "@/components/JobProgress";
import type { EnrichmentJob, EnrichmentJobBook } from "@/lib/types";

function makeJob(overrides: Partial<EnrichmentJob> = {}): EnrichmentJob {
  return {
    id: 1,
    libraryId: 1,
    status: "running",
    filter: {},
    totalBooks: 10,
    processedBooks: 4,
    succeededBooks: 3,
    failedBooks: 1,
    progress: 0.4,
    createdAt: "2026-04-26T00:00:00Z",
    ...overrides,
  };
}

describe("JobProgress", () => {
  it("reflects processed/total in the progress bar percentage", () => {
    renderWithProviders(<JobProgress job={makeJob()} />);
    const bar = screen.getByRole("progressbar");
    expect(bar).toHaveAttribute("aria-valuenow", "4");
    expect(bar).toHaveAttribute("aria-valuemax", "10");
    expect(screen.getByTestId("job-progress-pct")).toHaveTextContent("40%");
    expect(screen.getByText(/4 \/ 10 books processed/)).toBeInTheDocument();
  });

  it("renders per-book error rows", () => {
    const books: EnrichmentJobBook[] = [
      { jobId: 1, bookId: 11, status: "succeeded" },
      { jobId: 1, bookId: 12, status: "failed", error: "boom" },
    ];
    renderWithProviders(<JobProgress job={makeJob()} books={books} />);
    expect(screen.getByText("Book #11")).toBeInTheDocument();
    expect(screen.getByText("Book #12")).toBeInTheDocument();
    expect(screen.getByText("boom")).toBeInTheDocument();
  });

  it.each([
    ["queued", undefined, "pending"],
    ["running", "2026-04-26T00:00:01Z", "pending"],
    ["failed", "2026-04-26T00:00:01Z", "outcome unknown"],
    ["cancelled", "2026-04-26T00:00:01Z", "outcome unknown"],
    ["failed", undefined, "not started"],
    ["cancelled", undefined, "not started"],
  ] as const)(
    "labels unrecorded books on a %s job started at %s as %s",
    (status, startedAt, label) => {
      renderWithProviders(
        <JobProgress
          job={makeJob({ status, startedAt })}
          books={[
            { jobId: 1, bookId: 11, status: "pending" },
            { jobId: 1, bookId: 12, status: "skipped" },
          ]}
        />,
      );

      expect(screen.getByText(label)).toBeInTheDocument();
      expect(screen.getByText("skipped")).toBeInTheDocument();
    },
  );

  it("rounds 0% bar when total is zero", () => {
    renderWithProviders(
      <JobProgress
        job={makeJob({ totalBooks: 0, processedBooks: 0, progress: 0 })}
      />,
    );
    expect(screen.getByTestId("job-progress-pct")).toHaveTextContent("0%");
  });
});
