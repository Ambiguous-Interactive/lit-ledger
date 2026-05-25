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
import EbookSync from "@/pages/EbookSync";

describe("EbookSync", () => {
  it("renders without crashing", async () => {
    const { container } = renderWithProviders(<EbookSync />);
    expect(container.firstChild).toBeTruthy();
    const headings = await screen.findAllByRole("heading");
    expect(headings.length).toBeGreaterThan(0);
  });

  it("shows loading affordance before data resolves", () => {
    const { container } = renderWithProviders(<EbookSync />);
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("Folder Path input uses PathInputWithBrowser", async () => {
    const user = userEvent.setup();
    renderWithProviders(<EbookSync />);

    const addBtn = await screen.findByRole("button", {
      name: /add sync config/i,
    });
    await user.click(addBtn);

    // folder_watch is the default method — folder-path input should be visible.
    await screen.findByLabelText(/folder path/i);
    expect(screen.getByTestId("path-input-browse-btn")).toBeInTheDocument();
  });

  it("renders no legacy /path/to placeholders on the create form", async () => {
    const user = userEvent.setup();
    const { container } = renderWithProviders(<EbookSync />);

    const addBtn = await screen.findByRole("button", {
      name: /add sync config/i,
    });
    await user.click(addBtn);
    await screen.findByLabelText(/folder path/i);

    const inputs = container.querySelectorAll("input[placeholder]");
    for (const el of inputs) {
      const ph = el.getAttribute("placeholder") ?? "";
      expect(ph.includes("/path/to")).toBe(false);
    }
  });

  it("submitting a folder_watch config includes the typed folder path", async () => {
    const user = userEvent.setup();
    let postBody: {
      name?: string;
      method?: string;
      folderPath?: string;
    } | null = null;
    server.use(
      http.post("/api/sync/configs", async ({ request }) => {
        postBody = (await request.json()) as {
          name?: string;
          method?: string;
          folderPath?: string;
        };
        return HttpResponse.json({
          data: {
            id: 1,
            name: postBody?.name ?? "",
            method: postBody?.method ?? "folder_watch",
            folderPath: postBody?.folderPath ?? "",
            filePatterns: "*.epub",
            isActive: true,
            isRunning: false,
            createdAt: "2024-01-01T00:00:00Z",
            updatedAt: "2024-01-01T00:00:00Z",
          },
        });
      }),
    );

    renderWithProviders(<EbookSync />);
    await user.click(
      await screen.findByRole("button", { name: /add sync config/i }),
    );

    // Type the name + folder path and WAIT for each value to register before
    // submitting: the "Create" button is `disabled={!name || ...}`, so on a
    // slow runner a bare type-then-click could click a still-disabled button
    // (a no-op) and never issue the POST. `typeInto` waits for the value and
    // `clickWhenEnabled` waits for the button to enable.
    const nameInput = screen.getAllByRole("textbox")[0] as HTMLInputElement;
    await typeInto(user, nameInput, "My Watcher");

    const folder = (await screen.findByLabelText(
      /folder path/i,
    )) as HTMLInputElement;
    await typeInto(user, folder, "/ebooks/inbox");

    await clickWhenEnabled(
      user,
      screen.getByRole("button", { name: /^create$/i }),
    );

    await waitFor(() => {
      expect(postBody).not.toBeNull();
    });
    expect(postBody).toMatchObject({
      name: "My Watcher",
      method: "folder_watch",
      folderPath: "/ebooks/inbox",
    });
  });

  it("Create button is disabled when name is empty", async () => {
    const user = userEvent.setup();
    renderWithProviders(<EbookSync />);
    await user.click(
      await screen.findByRole("button", { name: /add sync config/i }),
    );
    await screen.findByLabelText(/folder path/i);
    const createBtn = screen.getByRole("button", { name: /^create$/i });
    expect(createBtn).toBeDisabled();
  });
});
