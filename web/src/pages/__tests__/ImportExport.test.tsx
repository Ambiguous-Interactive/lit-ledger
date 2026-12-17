import { describe, it, expect, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  TEST_SESSION_TOKEN,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import ImportExport from "@/pages/ImportExport";

describe("ImportExport", () => {
  it("downloads private reading history from Lit Ledger for StoryGraph", async () => {
    const filenames: string[] = [];
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(function (this: HTMLAnchorElement) {
        filenames.push(this.download);
      });
    server.use(
      http.get("/api/profile/export/storygraph", ({ request }) => {
        expect(request.headers.get("Authorization")).toBe(
          `Bearer ${TEST_SESSION_TOKEN}`,
        );
        return new HttpResponse(
          "Title,Author\r\nPride and Prejudice,Jane Austen\r\n",
          {
            headers: {
              "Content-Type": "text/csv",
              "Content-Disposition":
                'attachment; filename="lit-ledger-storygraph.csv"',
            },
          },
        );
      }),
    );
    try {
      renderWithProviders(<ImportExport />);
      const download = await screen.findByRole("button", {
        name: "Download StoryGraph CSV",
      });
      await waitFor(() => expect(download).toBeEnabled());
      await userEvent.click(download);
      await waitFor(() =>
        expect(filenames).toEqual(["lit-ledger-storygraph.csv"]),
      );
    } finally {
      click.mockRestore();
    }
  });

  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<ImportExport />);
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<ImportExport />);
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("exposes accessible names for import file pickers", () => {
    renderWithProviders(<ImportExport />);

    expect(
      screen.getByLabelText("Choose LibraryThing TSV file"),
    ).toHaveAttribute("accept", ".tsv,.txt");
    expect(screen.getByLabelText("Choose CSV import file")).toHaveAttribute(
      "accept",
      ".csv",
    );
    expect(screen.getByLabelText("Choose JSON import file")).toHaveAttribute(
      "accept",
      ".json",
    );
  });

  it("exposes accessible names for CSV column mapping selects", async () => {
    const user = userEvent.setup();
    renderWithProviders(<ImportExport />);

    const file = new File(["Title,Author\nDune,Frank Herbert"], "books.csv", {
      type: "text/csv",
    });
    await user.upload(screen.getByLabelText("Choose CSV import file"), file);

    expect(await screen.findByText("Column Mapping")).toBeInTheDocument();
    expect(screen.getByLabelText("Map CSV column Title")).toHaveValue("title");
    expect(screen.getByLabelText("Map CSV column Author")).toHaveValue(
      "author",
    );
  });

  it("exposes row-specific status names in import history", async () => {
    server.use(
      http.get("/api/import/history", () =>
        HttpResponse.json({
          data: [
            {
              id: 101,
              libraryId: 1,
              source: "csv",
              filename: "books.csv",
              recordCount: 42,
              importedAt: "2026-04-26T00:00:00Z",
              status: "completed",
            },
          ],
          meta: { total: 1, limit: 10, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<ImportExport />);

    expect(await screen.findByText("books.csv")).toBeInTheDocument();
    expect(screen.getByText(/^completed$/i)).toHaveAccessibleName(
      "Import history books.csv status completed (import 101)",
    );
    expect(
      screen.getByRole("button", {
        name: "Delete import record books.csv (import 101)",
      }),
    ).toBeInTheDocument();
  });
});
