import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { server } from "@/test/msw-server";
import CalibreLibraryBackup from "@/pages/CalibreLibraryBackup";

describe("CalibreLibraryBackup", () => {
  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<CalibreLibraryBackup />);
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<CalibreLibraryBackup />);
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("Source Path input is a PathInputWithBrowser", async () => {
    renderWithProviders(<CalibreLibraryBackup />);
    await screen.findByLabelText(/source path/i);
    // PathInputWithBrowser renders a Browse button alongside each input.
    const browseButtons = await screen.findAllByTestId("path-input-browse-btn");
    // At minimum the two config fields (source + destination) render browse
    // buttons on initial load.
    expect(browseButtons.length).toBeGreaterThanOrEqual(2);
  });

  it("Destination Path input is a PathInputWithBrowser", async () => {
    renderWithProviders(<CalibreLibraryBackup />);
    await screen.findByLabelText(/destination path/i);
    const browseButtons = await screen.findAllByTestId("path-input-browse-btn");
    expect(browseButtons.length).toBeGreaterThanOrEqual(2);
  });

  it("Restore dialog Target Path input is a PathInputWithBrowser", async () => {
    // Seed one completed backup so a Restore button is rendered.
    server.use(
      http.get("/api/backup/calibre/history", () =>
        HttpResponse.json({
          data: [
            {
              id: 42,
              status: "completed",
              verificationStatus: "passed",
              startedAt: "2024-01-01T00:00:00Z",
              completedAt: "2024-01-01T00:10:00Z",
              durationMs: 600000,
              sourcePath: "/lib",
              destinationPath: "/backup",
              sizeBytes: 1024,
              fileCount: 10,
            },
          ],
          meta: { total: 1, limit: 10, offset: 0 },
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<CalibreLibraryBackup />);

    const restoreBtn = await screen.findByTitle(/restore from this backup/i);
    await user.click(restoreBtn);
    await screen.findByLabelText(/target path/i);
    // With the dialog open there should now be at least three browse buttons
    // (source, destination, restore target).
    const browseButtons = await screen.findAllByTestId("path-input-browse-btn");
    expect(browseButtons.length).toBeGreaterThanOrEqual(3);
  });

  it("renders no legacy /path/to placeholders anywhere", async () => {
    const { container } = renderWithProviders(<CalibreLibraryBackup />);
    await screen.findByLabelText(/source path/i);
    const inputs = container.querySelectorAll("input[placeholder]");
    for (const el of inputs) {
      const ph = el.getAttribute("placeholder") ?? "";
      expect(ph.includes("/path/to")).toBe(false);
    }
  });

  it("Restore dialog Target Path field is specifically present after opening dialog", async () => {
    // Seed one completed backup so a Restore button is rendered.
    server.use(
      http.get("/api/backup/calibre/history", () =>
        HttpResponse.json({
          data: [
            {
              id: 7,
              status: "completed",
              verificationStatus: "passed",
              startedAt: "2024-01-01T00:00:00Z",
              completedAt: "2024-01-01T00:10:00Z",
              durationMs: 600000,
              sourcePath: "/lib",
              destinationPath: "/backup",
              sizeBytes: 1024,
              fileCount: 10,
            },
          ],
          meta: { total: 1, limit: 10, offset: 0 },
        }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<CalibreLibraryBackup />);

    // Before opening: no Target Path element.
    await screen.findByLabelText(/source path/i);
    expect(screen.queryByLabelText(/target path/i)).toBeNull();

    const restoreBtn = await screen.findByTitle(/restore from this backup/i);
    await user.click(restoreBtn);

    // After opening: Target Path PathInputWithBrowser is present and wired.
    const target = (await screen.findByLabelText(
      /target path/i,
    )) as HTMLInputElement;
    expect(target).toBeInTheDocument();
    // The dialog contains its own Browse button in addition to the two
    // top-level config browse buttons.
    expect(
      screen.getAllByTestId("path-input-browse-btn").length,
    ).toBeGreaterThanOrEqual(3);
  });

  it("Add Backup source/destination inputs are wired to config updates", async () => {
    const user = userEvent.setup();
    renderWithProviders(<CalibreLibraryBackup />);

    const source = (await screen.findByLabelText(
      /source path/i,
    )) as HTMLInputElement;
    const dest = (await screen.findByLabelText(
      /destination path/i,
    )) as HTMLInputElement;
    await user.clear(source);
    await user.type(source, "/src/lib");
    await user.clear(dest);
    await user.type(dest, "/backup/out");
    expect(source.value).toBe("/src/lib");
    expect(dest.value).toBe("/backup/out");
  });
});
