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
import { testPrincipal } from "@/test/msw-handlers";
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
    await screen.findByLabelText(/^name$/i);
    await typeInto(user, () => screen.getByLabelText(/^name$/i), "My Watcher");

    await screen.findByLabelText(/folder path/i);
    await typeInto(
      user,
      () => screen.getByLabelText(/folder path/i),
      "/ebooks/inbox",
    );

    await screen.findByRole("button", { name: /^create$/i });
    await clickWhenEnabled(user, () =>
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

  it("library admins submit folder_watch configs for the selected administered library", async () => {
    const user = userEvent.setup();
    let postBody: {
      libraryId?: number;
      name?: string;
      method?: string;
      folderPath?: string;
    } | null = null;
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            ...testPrincipal,
            instanceAdmin: false,
            libraryRoles: {
              "7": "library_admin",
              "11": "library_admin",
              "13": "reader",
            },
          },
        }),
      ),
      http.post("/api/sync/configs", async ({ request }) => {
        postBody = (await request.json()) as {
          libraryId?: number;
          name?: string;
          method?: string;
          folderPath?: string;
        };
        return HttpResponse.json(
          {
            data: {
              id: 1,
              libraryId: postBody?.libraryId ?? 0,
              name: postBody?.name ?? "",
              method: postBody?.method ?? "folder_watch",
              folderPath: postBody?.folderPath ?? "",
              filePatterns: "*.epub",
              isActive: true,
              isRunning: false,
              createdAt: "2024-01-01T00:00:00Z",
              updatedAt: "2024-01-01T00:00:00Z",
            },
          },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<EbookSync />);
    await user.click(
      await screen.findByRole("button", { name: /add sync config/i }),
    );

    const librarySelect = (await screen.findByLabelText(
      /^library$/i,
    )) as HTMLSelectElement;
    await user.selectOptions(librarySelect, "11");
    expect(librarySelect.value).toBe("11");

    await screen.findByLabelText(/^name$/i);
    await typeInto(
      user,
      () => screen.getByLabelText(/^name$/i),
      "Shared Watcher",
    );

    await screen.findByLabelText(/folder path/i);
    await typeInto(
      user,
      () => screen.getByLabelText(/folder path/i),
      "/shared/ebooks",
    );

    await screen.findByRole("button", { name: /^create$/i });
    await clickWhenEnabled(user, () =>
      screen.getByRole("button", { name: /^create$/i }),
    );

    await waitFor(() => {
      expect(postBody).toEqual(
        expect.objectContaining({
          libraryId: 11,
          name: "Shared Watcher",
          method: "folder_watch",
          folderPath: "/shared/ebooks",
        }),
      );
    });
  });

  it("non-admins without administered libraries cannot create sync configs", async () => {
    const user = userEvent.setup();
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            ...testPrincipal,
            instanceAdmin: false,
            libraryRoles: {
              "13": "reader",
            },
          },
        }),
      ),
    );

    renderWithProviders(<EbookSync />);
    await user.click(
      await screen.findByRole("button", { name: /add sync config/i }),
    );

    expect(
      await screen.findByText(/library admin access is required/i),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText(/^library$/i)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^create$/i })).toBeDisabled();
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
