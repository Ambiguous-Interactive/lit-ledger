import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import {
  clickWhenEnabled,
  renderWithProviders,
  screen,
  typeInto,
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
    // Wait for the typed "0" to replace the default (60) before submitting.
    // The Create button is NOT value-gated, so without this wait a slow runner
    // could submit while the field still holds 60 — a valid interval — and the
    // expected validation rejection (and no-POST assertion) would never happen.
    await typeInto(user, input, "0");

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
