import { describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";
import { delay } from "msw/utils/delay";

import Reports from "@/pages/Reports";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";

interface ReportRow {
  id: number;
  bookId?: number | null;
  reportedUserId?: number | null;
  reporterUserId: number;
  reason: string;
  status?: "open" | "dismissed";
  dismissedByUserId?: number | null;
  dismissalNote?: string | null;
  bookTitle?: string | null;
  reportedUserName?: string | null;
  createdAt?: string;
  updatedAt?: string;
}

function report(row: ReportRow) {
  return {
    id: row.id,
    libraryId: 7,
    bookId: row.bookId ?? null,
    reportedUserId: row.reportedUserId ?? null,
    reporterUserId: row.reporterUserId,
    reason: row.reason,
    status: row.status ?? "open",
    dismissedByUserId: row.dismissedByUserId ?? null,
    dismissalNote: row.dismissalNote ?? null,
    createdAt: row.createdAt ?? "2026-01-04T00:00:00Z",
    updatedAt: row.updatedAt ?? "2026-01-04T00:00:00Z",
    bookTitle: row.bookTitle ?? null,
    reportedUserName: row.reportedUserName ?? null,
  };
}

function reportList(rows: ReportRow[], total = rows.length, offset = 0) {
  return {
    data: rows.map((row) => report(row)),
    meta: { total, limit: 20, offset },
  };
}

const libraryFixtures = {
  id: 7,
  name: "Central Library",
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
};

function useCentralLibrary() {
  server.use(
    http.get("/api/libraries", () =>
      HttpResponse.json({
        data: [libraryFixtures],
        meta: { total: 1, limit: 100, offset: 0 },
      }),
    ),
  );
}

describe("Reports", () => {
  it("renders open reports inside the production page shell", async () => {
    useCentralLibrary();
    server.use(
      http.get("/api/reports", ({ request }) => {
        const url = new URL(request.url);
        expect(url.searchParams.get("libraryId")).toBe("7");
        expect(url.searchParams.get("limit")).toBe("20");
        expect(url.searchParams.get("offset")).toBe("0");
        return HttpResponse.json(
          reportList([
            {
              id: 91,
              bookId: 3,
              reporterUserId: 44,
              reason: "Wrong cover edition for this title.",
              bookTitle: "Dune",
              createdAt: "2026-01-04T00:00:00Z",
            },
            {
              id: 92,
              reportedUserId: 45,
              reporterUserId: 46,
              reason: "Spamming the discussion threads.",
              reportedUserName: "Robin Reader",
              createdAt: "2026-01-05T00:00:00Z",
            },
          ]),
        );
      }),
    );

    const { container } = renderWithProviders(<Reports />);

    const shell = await screen.findByTestId("reports-root");
    expect(shell).toHaveAttribute("data-page-shell", "reports");
    const header = container.querySelector('[data-page-header="reports"]');
    expect(header).toBeInTheDocument();
    const headerScope = within(header as HTMLElement);
    expect(headerScope.getByText("Library admin")).toHaveClass("ll-eyebrow");
    expect(headerScope.getByRole("heading", { name: "Reports" })).toHaveClass(
      "ll-serif",
    );

    expect(
      await screen.findByRole("combobox", { name: "Managed library" }),
    ).toHaveValue("7");

    const table = await screen.findByRole("table", {
      name: "Content reports for Central Library",
    });
    expect(table).toHaveAttribute("data-testid", "reports-table");
    expect(within(table).getByText("Dune")).toBeInTheDocument();
    expect(within(table).getByText("Book")).toBeInTheDocument();
    expect(within(table).getByText("Robin Reader")).toBeInTheDocument();
    expect(within(table).getByText("Member")).toBeInTheDocument();
    expect(
      within(table).getByText("Wrong cover edition for this title."),
    ).toBeInTheDocument();
    expect(
      within(table).getByText("Spamming the discussion threads."),
    ).toBeInTheDocument();
    expect(within(table).getAllByText(/^User \d+$/)).toHaveLength(2);
    expect(
      within(table).getByText(
        new Date("2026-01-04T00:00:00Z").toLocaleDateString(),
      ),
    ).toBeInTheDocument();
    expect(
      within(table).getByRole("button", {
        name: "Dismiss report for Dune",
      }),
    ).toHaveAttribute("data-testid", "reports-dismiss-91");

    expect(screen.getByTestId("reports-meta")).toHaveTextContent(
      "Showing 1–2 of 2 open reports",
    );
    expect(screen.getByTestId("reports-pagination-status")).toHaveTextContent(
      "Page 1 of 1",
    );
  });

  it("dismisses a report with a note and refreshes the queue", async () => {
    const user = userEvent.setup();
    useCentralLibrary();
    let dismissed = false;
    const dismissals: unknown[] = [];
    server.use(
      http.get("/api/reports", () =>
        HttpResponse.json(
          dismissed
            ? reportList([])
            : reportList([
                {
                  id: 91,
                  bookId: 3,
                  reporterUserId: 44,
                  reason: "Wrong cover edition for this title.",
                  bookTitle: "Dune",
                },
              ]),
        ),
      ),
      http.post("/api/reports/91/dismiss", async ({ request }) => {
        const body = await request.json();
        dismissals.push(body);
        dismissed = true;
        return HttpResponse.json({
          data: report({
            id: 91,
            bookId: 3,
            reporterUserId: 44,
            reason: "Wrong cover edition for this title.",
            bookTitle: "Dune",
            status: "dismissed",
            dismissedByUserId: 1,
            dismissalNote: "Duplicate listing",
            updatedAt: "2026-01-06T00:00:00Z",
          }),
        });
      }),
    );

    renderWithProviders(<Reports />);

    const table = await screen.findByRole("table", {
      name: "Content reports for Central Library",
    });
    await user.click(
      within(table).getByRole("button", { name: "Dismiss report for Dune" }),
    );

    const dialog = await screen.findByRole("dialog", {
      name: "Dismiss report",
    });
    await user.type(
      within(dialog).getByLabelText("Note (optional)"),
      "Duplicate listing",
    );
    await user.click(
      within(dialog).getByRole("button", { name: "Dismiss report" }),
    );

    await waitFor(() => {
      expect(dismissals).toEqual([{ note: "Duplicate listing" }]);
    });
    // The invalidation refetch sees the queue emptied: the empty state
    // replaces the table, meta line and pagination footer.
    expect(await screen.findByText("No open reports")).toBeVisible();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(screen.queryByTestId("reports-meta")).not.toBeInTheDocument();
  });

  it("dismisses without a note when the operator adds none", async () => {
    const user = userEvent.setup();
    useCentralLibrary();
    let dismissed = false;
    const dismissals: unknown[] = [];
    server.use(
      http.get("/api/reports", () =>
        HttpResponse.json(
          dismissed
            ? reportList([])
            : reportList([
                {
                  id: 92,
                  reportedUserId: 45,
                  reporterUserId: 46,
                  reason: "Spamming the discussion threads.",
                  reportedUserName: "Robin Reader",
                },
              ]),
        ),
      ),
      http.post("/api/reports/92/dismiss", async ({ request }) => {
        const body = await request.json();
        dismissals.push(body);
        dismissed = true;
        return HttpResponse.json({
          data: report({
            id: 92,
            reportedUserId: 45,
            reporterUserId: 46,
            reason: "Spamming the discussion threads.",
            reportedUserName: "Robin Reader",
            status: "dismissed",
          }),
        });
      }),
    );

    renderWithProviders(<Reports />);

    const table = await screen.findByRole("table", {
      name: "Content reports for Central Library",
    });
    await user.click(
      within(table).getByRole("button", {
        name: "Dismiss report for Robin Reader",
      }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Dismiss report",
    });
    await user.click(
      within(dialog).getByRole("button", { name: "Dismiss report" }),
    );

    await waitFor(() => {
      expect(dismissals).toEqual([{}]);
    });
    await screen.findByText("No open reports");
  });

  it("keeps the dialog open with an error note when dismissal fails", async () => {
    const user = userEvent.setup();
    useCentralLibrary();
    server.use(
      http.get("/api/reports", () =>
        HttpResponse.json(
          reportList([
            {
              id: 91,
              bookId: 3,
              reporterUserId: 44,
              reason: "Wrong cover edition for this title.",
              bookTitle: "Dune",
            },
          ]),
        ),
      ),
      http.post("/api/reports/91/dismiss", () =>
        HttpResponse.json(
          { error: { code: 500, message: "dismiss failed" } },
          { status: 500 },
        ),
      ),
    );

    renderWithProviders(<Reports />);

    const table = await screen.findByRole("table", {
      name: "Content reports for Central Library",
    });
    await user.click(
      within(table).getByRole("button", { name: "Dismiss report for Dune" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Dismiss report",
    });
    await user.click(
      within(dialog).getByRole("button", { name: "Dismiss report" }),
    );

    const alert = await within(dialog).findByRole("alert");
    expect(alert).toHaveTextContent("500: dismiss failed");
    expect(
      within(dialog).getByRole("button", { name: "Dismiss report" }),
    ).toBeEnabled();
    // The report stays open in the queue.
    expect(within(table).getByText("Dune")).toBeInTheDocument();
  });

  it("hides report administration for a reader-only principal", async () => {
    useCentralLibrary();
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            user: {
              id: 5,
              displayName: "Reader User",
              email: "reader@example.test",
              status: "active",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            session: {
              id: 50,
              userId: 5,
              expiresAt: "2099-01-01T00:00:00Z",
              absoluteExpiresAt: "2099-06-01T00:00:00Z",
              createdAt: "2026-01-01T00:00:00Z",
              updatedAt: "2026-01-01T00:00:00Z",
            },
            instanceAdmin: false,
            libraryRoles: { "7": "reader" },
          },
        }),
      ),
    );

    renderWithProviders(<Reports />);

    expect(await screen.findByText("No report administration")).toBeVisible();
    expect(
      screen.queryByRole("combobox", { name: "Managed library" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByTestId("reports-table")).not.toBeInTheDocument();
  });

  it("paginates the queue through the offset parameter", async () => {
    const user = userEvent.setup();
    useCentralLibrary();
    const offsets: Array<string | null> = [];
    server.use(
      http.get("/api/reports", ({ request }) => {
        const url = new URL(request.url);
        offsets.push(url.searchParams.get("offset"));
        const offset = Number(url.searchParams.get("offset") ?? "0");
        if (offset === 0) {
          return HttpResponse.json(
            reportList(
              Array.from({ length: 20 }, (_, index) => ({
                id: 100 + index,
                bookId: 3,
                reporterUserId: 44,
                reason: `Reason ${String(index + 1)}`,
                bookTitle: "Dune",
              })),
              25,
            ),
          );
        }
        return HttpResponse.json(
          reportList(
            Array.from({ length: 5 }, (_, index) => ({
              id: 120 + index,
              bookId: 3,
              reporterUserId: 44,
              reason: `Reason ${String(index + 21)}`,
              bookTitle: "Dune",
            })),
            25,
            20,
          ),
        );
      }),
    );

    renderWithProviders(<Reports />);

    const table = await screen.findByRole("table", {
      name: "Content reports for Central Library",
    });
    expect(screen.getByTestId("reports-meta")).toHaveTextContent(
      "Showing 1–20 of 25 open reports",
    );
    expect(screen.getByTestId("reports-pagination-status")).toHaveTextContent(
      "Page 1 of 2",
    );

    const previous = screen.getByRole("button", { name: "Previous" });
    const next = screen.getByRole("button", { name: "Next" });
    expect(previous).toBeDisabled();
    expect(next).toBeEnabled();

    await user.click(next);

    await screen.findByText("Showing 21–25 of 25 open reports");
    expect(offsets).toEqual(["0", "20"]);
    expect(within(table).getByText("Reason 21")).toBeInTheDocument();
    expect(screen.getByTestId("reports-pagination-status")).toHaveTextContent(
      "Page 2 of 2",
    );
    expect(screen.getByRole("button", { name: "Previous" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Next" })).toBeDisabled();
  });

  it("offers a retry when the report queue fails to load", async () => {
    const user = userEvent.setup();
    useCentralLibrary();
    let failing = true;
    server.use(
      http.get("/api/reports", () => {
        if (failing) {
          return HttpResponse.json(
            { error: { code: 500, message: "queue failed" } },
            { status: 500 },
          );
        }
        return HttpResponse.json(
          reportList([
            {
              id: 91,
              bookId: 3,
              reporterUserId: 44,
              reason: "Wrong cover edition for this title.",
              bookTitle: "Dune",
            },
          ]),
        );
      }),
    );

    renderWithProviders(<Reports />);

    expect(await screen.findByText("Couldn't load reports.")).toBeVisible();

    failing = false;
    await user.click(screen.getByRole("button", { name: "Retry" }));

    expect(
      await screen.findByRole("table", {
        name: "Content reports for Central Library",
      }),
    ).toBeInTheDocument();
    expect(screen.getByTestId("reports-meta")).toHaveTextContent(
      "Showing 1 of 1 open report",
    );
  });

  it("renders loading, not the other library's rows, when switching libraries", async () => {
    const user = userEvent.setup();
    server.use(
      http.get("/api/libraries", () =>
        HttpResponse.json({
          data: [
            libraryFixtures,
            { ...libraryFixtures, id: 8, name: "East Branch" },
          ],
          meta: { total: 2, limit: 100, offset: 0 },
        }),
      ),
      http.get("/api/reports", async ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("libraryId") === "8") {
          await delay(50);
          return HttpResponse.json(
            reportList([
              {
                id: 150,
                bookId: 9,
                reporterUserId: 44,
                reason: "Wrong edition filed under this title.",
                bookTitle: "Neuromancer",
              },
            ]),
          );
        }
        return HttpResponse.json(
          reportList([
            {
              id: 91,
              bookId: 3,
              reporterUserId: 44,
              reason: "Wrong cover edition for this title.",
              bookTitle: "Dune",
            },
          ]),
        );
      }),
    );

    renderWithProviders(<Reports />);

    expect(await screen.findByText("Dune")).toBeVisible();

    await user.selectOptions(
      screen.getByRole("combobox", { name: "Managed library" }),
      "8",
    );

    // The previous library's rows never linger as placeholder data: a
    // switch renders loading until the next library's queue arrives.
    expect(screen.queryByText("Dune")).not.toBeInTheDocument();
    expect(screen.getByTestId("reports-loading")).toBeInTheDocument();

    expect(await screen.findByText("Neuromancer")).toBeVisible();
  });

  it("steps back a page when dismissing empties the last page", async () => {
    const user = userEvent.setup();
    useCentralLibrary();
    let dismissed = false;
    const firstPage = (total: number) =>
      reportList(
        Array.from({ length: 20 }, (_, index) => ({
          id: 100 + index,
          bookId: 3,
          reporterUserId: 44,
          reason: `Reason ${String(index + 1)}`,
          bookTitle: "Dune",
        })),
        total,
      );
    server.use(
      http.get("/api/reports", ({ request }) => {
        const url = new URL(request.url);
        if (url.searchParams.get("offset") !== "20") {
          return HttpResponse.json(firstPage(dismissed ? 20 : 21));
        }
        if (dismissed) {
          // The last page emptied: offset 20 is past the final row.
          return HttpResponse.json(reportList([], 20, 20));
        }
        return HttpResponse.json(
          reportList(
            [
              {
                id: 121,
                bookId: 3,
                reporterUserId: 44,
                reason: "Reason 21",
                bookTitle: "Dune",
              },
            ],
            21,
            20,
          ),
        );
      }),
      http.post("/api/reports/121/dismiss", () => {
        dismissed = true;
        return HttpResponse.json({
          data: report({
            id: 121,
            bookId: 3,
            reporterUserId: 44,
            reason: "Reason 21",
            bookTitle: "Dune",
            status: "dismissed",
          }),
        });
      }),
    );

    renderWithProviders(<Reports />);

    const table = await screen.findByRole("table", {
      name: "Content reports for Central Library",
    });
    expect(screen.getByTestId("reports-pagination-status")).toHaveTextContent(
      "Page 1 of 2",
    );

    await user.click(screen.getByRole("button", { name: "Next" }));
    await screen.findByText("Showing 21 of 21 open reports");

    await user.click(within(table).getByTestId("reports-dismiss-121"));
    const dialog = await screen.findByRole("dialog", {
      name: "Dismiss report",
    });
    await user.click(
      within(dialog).getByRole("button", { name: "Dismiss report" }),
    );

    // The emptied last page steps back to the previous page instead of
    // resting on an empty offset.
    expect(
      await screen.findByText("Showing 1–20 of 20 open reports"),
    ).toBeVisible();
    expect(screen.getByTestId("reports-pagination-status")).toHaveTextContent(
      "Page 1 of 1",
    );
  });

  it("blocks every close path while the dismissal is pending", async () => {
    const user = userEvent.setup();
    useCentralLibrary();
    const dismissals: unknown[] = [];
    let releaseDismiss: (() => void) | null = null;
    const pendingDismiss = new Promise<Response>((resolve) => {
      releaseDismiss = () =>
        resolve(
          HttpResponse.json({
            data: report({
              id: 91,
              bookId: 3,
              reporterUserId: 44,
              reason: "Wrong cover edition for this title.",
              bookTitle: "Dune",
              status: "dismissed",
              dismissedByUserId: 1,
            }),
          }),
        );
    });
    const releaseDismissal = (): void => {
      releaseDismiss?.();
    };
    server.use(
      http.get("/api/reports", () =>
        HttpResponse.json(
          reportList([
            {
              id: 91,
              bookId: 3,
              reporterUserId: 44,
              reason: "Wrong cover edition for this title.",
              bookTitle: "Dune",
            },
          ]),
        ),
      ),
      http.post("/api/reports/91/dismiss", async ({ request }) => {
        dismissals.push(await request.json());
        return pendingDismiss;
      }),
    );

    renderWithProviders(<Reports />);

    const table = await screen.findByRole("table", {
      name: "Content reports for Central Library",
    });
    await user.click(
      within(table).getByRole("button", { name: "Dismiss report for Dune" }),
    );
    const dialog = await screen.findByRole("dialog", {
      name: "Dismiss report",
    });
    await user.click(
      within(dialog).getByRole("button", { name: "Dismiss report" }),
    );

    // While the write is in flight the confirm, cancel and header close
    // buttons are all disabled.
    expect(
      within(dialog).getByRole("button", { name: "Dismissing" }),
    ).toBeDisabled();
    expect(
      within(dialog).getByRole("button", { name: "Cancel" }),
    ).toBeDisabled();
    expect(
      within(dialog).getByRole("button", { name: "Close" }),
    ).toBeDisabled();

    // Escape cannot close the dialog mid-write.
    await user.keyboard("{Escape}");
    expect(
      screen.getByRole("dialog", { name: "Dismiss report" }),
    ).toBeInTheDocument();

    // Neither can an overlay click.
    await user.click(document.querySelector(".fixed.inset-0") as HTMLElement);
    expect(
      screen.getByRole("dialog", { name: "Dismiss report" }),
    ).toBeInTheDocument();

    releaseDismissal();

    await waitFor(() => {
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
    // The write was not orphaned: the dismissal settled exactly once.
    expect(dismissals).toEqual([{}]);
  });
});
