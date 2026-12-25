import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import { fireEvent } from "@testing-library/react";

import {
  clickWhenEnabled,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { expectAriaReferencesToExist } from "@/test/dom-assertions";
import CalibreLibraryDetail from "@/pages/CalibreLibraryDetail";

function seed(libraryId: number) {
  server.use(
    http.get(`/api/calibre/libraries/${libraryId}`, () =>
      HttpResponse.json({
        data: {
          id: libraryId,
          name: "Primary",
          libraryPath: "/data/cal",
          isActive: true,
          lastSyncAt: null,
          createdAt: "2024-01-01T00:00:00Z",
          updatedAt: "2024-01-01T00:00:00Z",
        },
      }),
    ),
    http.get(`/api/calibre/libraries/${libraryId}/sync/history`, () =>
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 5, offset: 0 },
      }),
    ),
    http.get(`/api/calibre/libraries/${libraryId}/schedules`, () =>
      HttpResponse.json({
        data: [],
        meta: { total: 0, limit: 0, offset: 0 },
      }),
    ),
  );
}

describe("CalibreLibraryDetail", () => {
  it("shows the current title disagreement once across repeated syncs", async () => {
    seed(7);
    const conflict = {
      calibreBookId: 12,
      bookId: 21,
      sourceTitle: "Calibre correction",
      catalogTitle: "Curator correction",
    };
    server.use(
      http.get("/api/calibre/libraries/7", () =>
        HttpResponse.json({
          data: {
            id: 7,
            ownerLibraryId: 1,
            name: "Primary",
            libraryPath: "/data/cal",
            isActive: true,
            currentTitleConflicts: [conflict],
            createdAt: "2024-01-01T00:00:00Z",
            updatedAt: "2024-01-01T00:00:00Z",
          },
        }),
      ),
      http.get("/api/calibre/libraries/7/sync/history", () =>
        HttpResponse.json({
          data: [32, 31].map((id) => ({
            id,
            libraryId: 7,
            status: "completed",
            booksAdded: 0,
            booksUpdated: 0,
            booksSkipped: 1,
            titleConflicts: [conflict],
            startedAt: "2026-04-26T00:00:00Z",
          })),
          meta: { total: 2, limit: 5, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<CalibreLibraryDetail />, {
      initialEntries: ["/calibre/libraries/7"],
      routePath: "/calibre/libraries/:id",
    });

    expect(
      await screen.findByRole("heading", { name: "Title conflicts" }),
    ).toBeInTheDocument();
    expect(screen.getAllByText("Calibre correction")).toHaveLength(1);
    expect(
      screen.getByRole("link", { name: "Curator correction" }),
    ).toHaveAttribute("href", "/books/21/edit");
    expect(
      await screen.findByRole("columnheader", { name: "Conflicted" }),
    ).toBeInTheDocument();
  });

  it("shows metadata field conflicts with both sides named", async () => {
    seed(7);
    server.use(
      http.get("/api/calibre/libraries/7", () =>
        HttpResponse.json({
          data: {
            id: 7,
            ownerLibraryId: 1,
            name: "Primary",
            libraryPath: "/data/cal",
            isActive: true,
            currentFieldConflicts: [
              {
                calibreBookId: 12,
                bookId: 21,
                field: "description",
                sourceValue: "Calibre rewrote it",
                catalogValue: "Curator wrote this",
              },
              {
                calibreBookId: 12,
                bookId: 21,
                field: "seriesPosition",
                sourceValue: "7",
                catalogValue: "",
              },
              {
                calibreBookId: 12,
                bookId: 21,
                field: "tags",
                sourceValue: "classic\x00space opera",
                catalogValue: "classic",
              },
            ],
            createdAt: "2024-01-01T00:00:00Z",
            updatedAt: "2024-01-01T00:00:00Z",
          },
        }),
      ),
      http.get("/api/calibre/libraries/7/sync/history", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<CalibreLibraryDetail />, {
      initialEntries: ["/calibre/libraries/7"],
      routePath: "/calibre/libraries/:id",
    });

    expect(
      await screen.findByRole("heading", { name: "Metadata conflicts" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Description")).toBeInTheDocument();
    expect(screen.getByText("Series position")).toBeInTheDocument();
    expect(screen.getByText("Tags")).toBeInTheDocument();
    expect(screen.getByText("Calibre rewrote it")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Curator wrote this" }),
    ).toHaveAttribute("href", "/books/21/edit");
    expect(screen.getByText("(empty)")).toBeInTheDocument();
  });

  it("exposes library-specific names on status badges", async () => {
    server.use(
      http.get("/api/calibre/libraries/9", () =>
        HttpResponse.json({
          data: {
            id: 9,
            ownerLibraryId: 1,
            name: "Archive Vault",
            libraryPath: "/data/archive",
            isActive: false,
            lastSyncAt: null,
            createdAt: "2024-01-01T00:00:00Z",
            updatedAt: "2024-01-01T00:00:00Z",
          },
        }),
      ),
      http.get("/api/calibre/libraries/9/sync/history", () =>
        HttpResponse.json({
          data: [
            {
              id: 31,
              libraryId: 9,
              status: "completed",
              booksAdded: 3,
              booksUpdated: 1,
              booksSkipped: 0,
              startedAt: "2026-04-26T00:00:00Z",
              completedAt: "2026-04-26T00:01:00Z",
            },
            {
              id: 32,
              libraryId: 9,
              status: "failed",
              booksAdded: 0,
              booksUpdated: 0,
              booksSkipped: 0,
              errorMessage: "metadata.db missing",
              startedAt: "2026-04-27T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 5, offset: 0 },
        }),
      ),
      http.get("/api/calibre/libraries/9/schedules", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<CalibreLibraryDetail />, {
      initialEntries: ["/calibre/libraries/9"],
      routePath: "/calibre/libraries/:id",
    });

    expect(
      await screen.findByRole("heading", { name: "Archive Vault" }),
    ).toBeInTheDocument();
    expect(await screen.findByText("metadata.db missing")).toBeInTheDocument();
    expect(
      screen.getByLabelText(
        "Calibre library Archive Vault status Inactive (library 9)",
      ),
    ).toHaveTextContent("Inactive");
    expect(
      screen.getByLabelText("Calibre sync run 31 status completed (library 9)"),
    ).toHaveTextContent("completed");
    expect(
      screen.getByLabelText("Calibre sync run 32 status failed (library 9)"),
    ).toHaveTextContent("failed");
  });

  it("exposes schedule-specific names on schedule editor controls", async () => {
    seed(7);
    const user = userEvent.setup();

    server.use(
      http.get("/api/calibre/libraries/7/schedules", () =>
        HttpResponse.json({
          data: [
            {
              id: 51,
              libraryId: 7,
              kind: "sync",
              intervalSeconds: 3600,
              cron: null,
              enabled: true,
              createdAt: "2026-04-26T00:00:00Z",
              updatedAt: "2026-04-26T00:00:00Z",
            },
            {
              id: 52,
              libraryId: 7,
              kind: "backup",
              intervalSeconds: null,
              cron: "0 2 * * *",
              enabled: false,
              createdAt: "2026-04-27T00:00:00Z",
              updatedAt: "2026-04-27T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 2, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<CalibreLibraryDetail />, {
      initialEntries: ["/calibre/libraries/7"],
      routePath: "/calibre/libraries/:id",
    });

    await user.click(await screen.findByRole("tab", { name: /schedule/i }));

    expect(
      await screen.findByRole("button", {
        name: "Use interval mode for sync schedule",
      }),
    ).toHaveTextContent("Interval");
    expect(
      screen.getByRole("button", {
        name: "Use cron mode for sync schedule",
      }),
    ).toHaveTextContent("Cron");
    expect(
      screen.getByRole("button", {
        name: "Use interval mode for backup schedule",
      }),
    ).toHaveTextContent("Interval");
    expect(
      screen.getByRole("button", {
        name: "Use cron mode for backup schedule",
      }),
    ).toHaveTextContent("Cron");
    expect(
      screen.getByRole("button", { name: "Update sync schedule" }),
    ).toHaveTextContent("Update");
    expect(
      screen.getByRole("button", { name: "Update backup schedule" }),
    ).toHaveTextContent("Update");
    expect(
      screen.getByRole("button", { name: "Delete sync schedule" }),
    ).toHaveTextContent("Delete");
    expect(
      screen.getByRole("button", { name: "Delete backup schedule" }),
    ).toHaveTextContent("Delete");
  });

  it("exposes schedule-specific names on schedule status badges", async () => {
    seed(8);
    const user = userEvent.setup();

    server.use(
      http.get("/api/calibre/libraries/8/schedules", () =>
        HttpResponse.json({
          data: [
            {
              id: 61,
              libraryId: 8,
              kind: "sync",
              intervalSeconds: 3600,
              cron: null,
              enabled: true,
              createdAt: "2026-04-26T00:00:00Z",
              updatedAt: "2026-04-26T00:00:00Z",
            },
            {
              id: 62,
              libraryId: 8,
              kind: "backup",
              intervalSeconds: null,
              cron: "0 2 * * *",
              enabled: false,
              createdAt: "2026-04-27T00:00:00Z",
              updatedAt: "2026-04-27T00:00:00Z",
            },
          ],
          meta: { total: 2, limit: 2, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<CalibreLibraryDetail />, {
      initialEntries: ["/calibre/libraries/8"],
      routePath: "/calibre/libraries/:id",
    });

    await user.click(await screen.findByRole("tab", { name: /schedule/i }));

    expect(
      await screen.findByLabelText("Sync schedule status Enabled (library 8)"),
    ).toHaveTextContent("Enabled");
    expect(
      screen.getByLabelText("Backup schedule status Paused (library 8)"),
    ).toHaveTextContent("Paused");
  });

  it("exposes a library-specific name on the detail sync action", async () => {
    seed(10);

    renderWithProviders(<CalibreLibraryDetail />, {
      initialEntries: ["/calibre/libraries/10"],
      routePath: "/calibre/libraries/:id",
    });

    expect(
      await screen.findByRole("heading", { name: "Primary" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Sync Primary now (library 10)" }),
    ).toHaveTextContent("Sync now");
  });

  it("blocks schedule submission when the interval is below the 60s floor", async () => {
    seed(5);
    const user = userEvent.setup();

    let posted = false;
    server.use(
      http.post("/api/calibre/libraries/5/schedules", async () => {
        posted = true;
        return new HttpResponse(null, { status: 201 });
      }),
    );

    renderWithProviders(<CalibreLibraryDetail />, {
      initialEntries: ["/calibre/libraries/5"],
      routePath: "/calibre/libraries/:id",
    });

    // Move to the Schedule tab.
    const scheduleTab = await screen.findByRole("tab", { name: /schedule/i });
    expectAriaReferencesToExist();
    await user.click(scheduleTab);
    expectAriaReferencesToExist();

    // Find the sync-interval input (first of two — sync vs backup).
    const inputs = (await screen.findAllByLabelText(
      /every \(minutes\)/i,
    )) as HTMLInputElement[];
    const input = inputs[0];
    // The controlled number input converts an empty value to zero while editing.
    fireEvent.change(input, { target: { value: "0" } });
    expect(input).toHaveValue(0);

    // Click the first Create button (sync schedule).
    const createBtns = await screen.findAllByRole("button", {
      name: /create/i,
    });
    await clickWhenEnabled(user, createBtns[0]);

    // Assert the validation error surfaced and nothing was POSTed.
    expect(await screen.findByText(/at least 60 seconds/i)).toBeInTheDocument();
    await waitFor(() => {
      expect(posted).toBe(false);
    });
  });
});
