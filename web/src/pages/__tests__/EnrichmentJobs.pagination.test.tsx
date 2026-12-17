import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import type { EnrichmentJob, EnrichmentJobBook } from "@/lib/types";
import EnrichmentJobs from "@/pages/EnrichmentJobs";
import { server } from "@/test/msw-server";
import { renderWithProviders, screen, userEvent } from "@/test/test-utils";

function installJobFixtures() {
  const createdAt = "2026-04-26T00:00:00Z";
  const restartedJob: EnrichmentJob = {
    id: 7,
    libraryId: 1,
    status: "failed",
    filter: {},
    totalBooks: 51,
    processedBooks: 50,
    succeededBooks: 50,
    failedBooks: 0,
    progress: 50 / 51,
    createdAt,
    startedAt: createdAt,
    lastError: "interrupted by process restart",
  };
  const anotherJob: EnrichmentJob = {
    ...restartedJob,
    id: 8,
    status: "completed",
    totalBooks: 1,
    processedBooks: 1,
    succeededBooks: 1,
    progress: 1,
    lastError: undefined,
  };
  let laterPageUnavailable = false;
  server.use(
    http.get("/api/enrichment/jobs/active", () =>
      HttpResponse.json({ data: null }),
    ),
    http.get("/api/enrichment/jobs", () =>
      HttpResponse.json({
        data: [restartedJob, anotherJob],
        meta: { total: 2, limit: 20, offset: 0 },
      }),
    ),
    http.get("/api/enrichment/jobs/:id", ({ params, request }) => {
      const job = params.id === "7" ? restartedJob : anotherJob;
      const query = new URL(request.url).searchParams;
      const limit = Number(query.get("limit"));
      const offset = Number(query.get("offset"));
      if (offset > 0 && laterPageUnavailable) {
        return HttpResponse.json(
          { error: "page unavailable" },
          { status: 503 },
        );
      }
      const books: EnrichmentJobBook[] = Array.from(
        { length: job.totalBooks },
        (_, index) => ({
          jobId: job.id,
          bookId: job.id === 7 ? index + 1 : 101,
          status: index >= job.processedBooks ? "pending" : "succeeded",
        }),
      );
      return HttpResponse.json({
        data: {
          job,
          books: {
            data: books.slice(offset, offset + limit),
            meta: { total: books.length, limit, offset },
          },
        },
      });
    }),
  );
  return (unavailable: boolean) => {
    laterPageUnavailable = unavailable;
  };
}

describe("Enrichment Jobs detail pagination", () => {
  it("finds an unknown outcome past the first 50 books and resets when changing jobs", async () => {
    installJobFixtures();
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentJobs />);

    const restartedJob = await screen.findByRole("button", { name: "#7" });
    restartedJob.focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByText("Book #50")).toBeInTheDocument();
    expect(screen.queryByText("outcome unknown")).toBeNull();
    const previous = screen.getByRole("button", { name: "Previous" });
    const next = screen.getByRole("button", { name: "Next" });
    expect(previous).toHaveAttribute("aria-disabled", "true");

    next.focus();
    await user.keyboard("{Enter}");
    expect(await screen.findByText("Book #51")).toBeInTheDocument();
    expect(screen.getByText("outcome unknown")).toBeInTheDocument();
    expect(next).toHaveAttribute("aria-disabled", "true");
    expect(next).toHaveFocus();
    await user.keyboard("{Enter} ");
    expect(screen.getByText("Book #51")).toBeInTheDocument();
    await user.tab({ shift: true });
    expect(previous).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(await screen.findByText("Book #50")).toBeInTheDocument();

    await user.click(next);
    expect(await screen.findByText("Book #51")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "#8" }));
    expect(await screen.findByText("Book #101")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Next" })).toBeNull();

    await user.click(screen.getByRole("button", { name: "#7" }));
    expect(await screen.findByText("Book #50")).toBeInTheDocument();
    expect(screen.queryByText("Book #51")).toBeNull();
  });

  it("can retry or go back when an outcome page fails", async () => {
    const setLaterPageUnavailable = installJobFixtures();
    const user = userEvent.setup();
    renderWithProviders(<EnrichmentJobs />);

    await user.click(await screen.findByRole("button", { name: "#7" }));
    await screen.findByText("Book #50");
    setLaterPageUnavailable(true);
    await user.click(screen.getByRole("button", { name: "Next" }));
    expect(
      await screen.findByText("Could not load job detail."),
    ).toHaveAttribute("role", "status");
    await user.click(screen.getByRole("button", { name: "Previous" }));
    expect(await screen.findByText("Book #50")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByText("Could not load job detail.");
    setLaterPageUnavailable(false);
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Book #51")).toBeInTheDocument();
  });
});
