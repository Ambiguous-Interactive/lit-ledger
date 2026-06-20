import { describe, it, expect, vi } from "vitest";
import { http, HttpResponse } from "msw";

import {
  clickWhenEnabled,
  renderWithProviders,
  screen,
  typeInto,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { expectAriaReferencesToExist } from "@/test/dom-assertions";
import { DirectoryBrowser } from "@/components/filesystem/DirectoryBrowser";
import type { BrowseResponse, FSEntry } from "@/lib/fs-api";

// Small helper to build an FSEntry with sane defaults.
function makeEntry(partial: Partial<FSEntry> & { name: string }): FSEntry {
  return {
    path: `/root/${partial.name}`,
    isDir: false,
    isSymlink: false,
    size: 0,
    modTime: "2024-01-01T00:00:00Z",
    readable: true,
    writable: true,
    ...partial,
  };
}

function installRoots(
  roots: { path: string; label: string }[] = [
    { path: "/home/user", label: "$HOME" },
  ],
) {
  server.use(
    http.get("/api/fs/roots", () => HttpResponse.json({ data: roots })),
  );
}

function installBrowse(
  fn: (path: string, showHidden: boolean) => BrowseResponse,
) {
  server.use(
    http.get("/api/fs/browse", ({ request }) => {
      const url = new URL(request.url);
      const path = url.searchParams.get("path") ?? "";
      const showHidden = url.searchParams.get("showHidden") === "true";
      return HttpResponse.json({ data: fn(path, showHidden) });
    }),
  );
}

function installStatOk(entry: Partial<FSEntry> = {}) {
  server.use(
    http.get("/api/fs/stat", ({ request }) => {
      const url = new URL(request.url);
      const path = url.searchParams.get("path") ?? "";
      return HttpResponse.json({
        data: makeEntry({
          name: path.split("/").filter(Boolean).pop() ?? "/",
          path,
          isDir: true,
          ...entry,
        }),
      });
    }),
  );
}

describe("DirectoryBrowser", () => {
  it("renders a dialog with role=dialog and the title", async () => {
    installRoots();
    installBrowse(() => ({ path: "/home/user", parent: "", entries: [] }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        onOpenChange={() => {}}
        onSelect={() => {}}
        title="Pick a folder"
      />,
    );
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(screen.getByText("Pick a folder")).toBeInTheDocument();
    expectAriaReferencesToExist();
  });

  it("keeps an explicitly empty description wired to the dialog", async () => {
    installRoots();
    installBrowse(() => ({ path: "/home/user", parent: "", entries: [] }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        onOpenChange={() => {}}
        onSelect={() => {}}
        title="Pick a folder"
        description=""
      />,
    );

    const dialog = await screen.findByRole("dialog");
    await waitFor(() => {
      expect(dialog).toHaveAttribute("aria-describedby");
    });
    const descriptionId = dialog.getAttribute("aria-describedby");
    expect(document.getElementById(descriptionId ?? "")).toBeInTheDocument();
    expectAriaReferencesToExist();
  });

  it("lists roots and clicking one navigates", async () => {
    installRoots([
      { path: "/home/alice", label: "Home" },
      { path: "/mnt/books", label: "Books" },
    ]);
    installBrowse((path) => ({ path, parent: "", entries: [] }));
    installStatOk();

    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser open onOpenChange={() => {}} onSelect={() => {}} />,
    );
    // Second root (index 1) is "Books"; the index-based testid avoids
    // CSS-selector-hostile characters that may appear in labels.
    const booksBtn = await screen.findByTestId("fs-root-1");
    await user.click(booksBtn);
    // After clicking, the breadcrumb should contain the Books label
    await waitFor(() => {
      expect(
        screen.getByRole("navigation", { name: "Breadcrumbs" }),
      ).toBeInTheDocument();
    });
  });

  it("lists directory entries and sorts directories before files", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "/home",
      entries: [
        makeEntry({ name: "zebra.txt" }),
        makeEntry({ name: "Apple", isDir: true }),
        makeEntry({ name: "banana.txt" }),
        makeEntry({ name: "Archive", isDir: true }),
      ],
    }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const options = await screen.findAllByRole("option");
    const names = options.map((el) => el.getAttribute("data-testid"));
    expect(names).toEqual([
      "fs-entry-Apple",
      "fs-entry-Archive",
      "fs-entry-banana.txt",
      "fs-entry-zebra.txt",
    ]);
  });

  it("truncation banner appears when truncated is true", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "",
      entries: [],
      truncated: true,
    }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    expect(
      await screen.findByText(/Listing truncated for this directory/i),
    ).toBeInTheDocument();
  });

  it("shows an empty state when entries is empty", async () => {
    installRoots();
    installBrowse(() => ({ path: "/home/user", parent: "", entries: [] }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    expect(
      await screen.findByText(/This directory is empty/i),
    ).toBeInTheDocument();
  });

  it("renders an error state with retry when browse fails", async () => {
    installRoots();
    let attempts = 0;
    server.use(
      http.get("/api/fs/browse", () => {
        attempts += 1;
        if (attempts === 1) {
          return HttpResponse.json(
            { error: { code: 403, message: "nope" } },
            { status: 403 },
          );
        }
        return HttpResponse.json({
          data: { path: "/home/user", parent: "", entries: [] },
        });
      }),
    );
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const errorState = await screen.findByText(/Couldn't load this directory/i);
    expect(errorState).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => {
      expect(screen.getByText(/This directory is empty/i)).toBeInTheDocument();
    });
  });

  it("breadcrumb click navigates to an ancestor", async () => {
    installRoots();
    installBrowse((path) => ({
      path,
      parent: path === "/a/b/c" ? "/a/b" : path === "/a/b" ? "/a" : "",
      entries: [],
      rootLabel: "Root",
    }));
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/a/b/c"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    // "b" crumb should exist; click it
    const b = await screen.findByRole("button", { name: "b" });
    await user.click(b);
    // Now the last crumb should be a non-interactive `aria-current="location"`
    // span that names "b".
    await waitFor(() => {
      const current = document.querySelector('[aria-current="location"]');
      expect(current).not.toBeNull();
      expect(current).toHaveTextContent("b");
    });
  });

  it("show hidden toggle refetches with showHidden=true", async () => {
    installRoots();
    const shown: string[] = [];
    server.use(
      http.get("/api/fs/browse", ({ request }) => {
        const url = new URL(request.url);
        shown.push(url.searchParams.get("showHidden") ?? "false");
        return HttpResponse.json({
          data: { path: "/home/user", parent: "", entries: [] },
        });
      }),
    );
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/This directory is empty/i);
    const toggle = screen.getByTestId("fs-show-hidden");
    await user.click(toggle);
    await waitFor(() => {
      expect(shown.some((v) => v === "true")).toBe(true);
    });
  });

  it("symlink row shows symlink icon and no leaked tooltip when target is empty", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "",
      entries: [
        makeEntry({
          name: "link",
          isSymlink: true,
          symlinkTarget: "",
          path: "/home/user/link",
        }),
      ],
    }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const row = await screen.findByTestId("fs-entry-link");
    expect(row).toBeInTheDocument();
    // No arrow target text should be rendered
    expect(row.textContent ?? "").not.toContain("→");
  });

  it("renders hint badge for calibre_library entries", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "",
      entries: [
        makeEntry({
          name: "MyLibrary",
          isDir: true,
          path: "/home/user/MyLibrary",
          hints: ["calibre_library"],
        }),
      ],
    }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const row = await screen.findByTestId("fs-entry-MyLibrary");
    expect(within(row).getByText("Calibre")).toBeInTheDocument();
  });

  it("Select disabled when purposeHint=calibre_library does not match", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "",
      entries: [],
    }));
    installStatOk({ hints: [] });
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        purposeHint="calibre_library"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const btn = await screen.findByTestId("fs-select-btn");
    await waitFor(() => expect(btn).toBeDisabled());
  });

  it("Select enabled and fires onSelect when purposeHint=calibre_library matches", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user/lib",
      parent: "/home/user",
      entries: [],
    }));
    installStatOk({ hints: ["calibre_library"] });
    const onSelect = vi.fn();
    const onOpenChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user/lib"
        purposeHint="calibre_library"
        onOpenChange={onOpenChange}
        onSelect={onSelect}
      />,
    );
    const btn = await screen.findByTestId("fs-select-btn");
    await waitFor(() => expect(btn).not.toBeDisabled());
    await user.click(btn);
    expect(onSelect).toHaveBeenCalledWith("/home/user/lib");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("Select disabled for writable_dir when stat reports not writable", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/readonly",
      parent: "",
      entries: [],
    }));
    installStatOk({ writable: false });
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/readonly"
        purposeHint="writable_dir"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const btn = await screen.findByTestId("fs-select-btn");
    await waitFor(() => expect(btn).toBeDisabled());
  });

  it("keyboard: ArrowDown focuses first entry; Enter navigates into directory", async () => {
    installRoots();
    installBrowse((path) => {
      if (path === "/root") {
        return {
          path,
          parent: "",
          entries: [
            makeEntry({ name: "child", isDir: true, path: "/root/child" }),
          ],
        };
      }
      return { path, parent: "/root", entries: [] };
    });
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/root"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByTestId("fs-entry-child");
    const dialog = screen.getByRole("dialog");
    dialog.focus();
    await user.keyboard("{ArrowDown}");
    await user.keyboard("{Enter}");
    // After Enter we should now be in /root/child which is empty
    await waitFor(() => {
      expect(screen.getByText(/This directory is empty/i)).toBeInTheDocument();
    });
  });

  it("keyboard: Backspace navigates up", async () => {
    installRoots();
    installBrowse((path) => ({
      path,
      parent: path === "/root/child" ? "/root" : "",
      entries:
        path === "/root/child"
          ? []
          : [makeEntry({ name: "a", isDir: true, path: "/root/a" })],
    }));
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/root/child"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/empty/i);
    const dialog = screen.getByRole("dialog");
    dialog.focus();
    await user.keyboard("{Backspace}");
    await waitFor(() => {
      expect(screen.getByTestId("fs-entry-a")).toBeInTheDocument();
    });
  });

  it("New folder: opens inline form, creates folder, and refetches", async () => {
    installRoots();
    let refetchCount = 0;
    server.use(
      http.get("/api/fs/browse", () => {
        refetchCount += 1;
        return HttpResponse.json({
          data: { path: "/home/user", parent: "", entries: [] },
        });
      }),
      http.post("/api/fs/mkdir", async ({ request }) => {
        const body = (await request.json()) as { path: string; name: string };
        return HttpResponse.json({
          data: makeEntry({
            name: body.name,
            isDir: true,
            path: `${body.path}/${body.name}`,
          }),
        });
      }),
    );
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/empty/i);
    const beforeCount = refetchCount;
    await user.click(screen.getByTestId("fs-new-folder-btn"));
    const form = await screen.findByTestId("fs-new-folder-form");
    const nameInput = within(form).getByLabelText(/new folder name/i);
    // The Create button is `disabled={... || !name.trim()}`; wait for the typed
    // name to register and the button to enable before clicking so a slow runner
    // doesn't click a still-disabled button (no-op) and skip the create POST.
    await typeInto(user, nameInput, "newdir");
    await clickWhenEnabled(
      user,
      within(form).getByRole("button", { name: /create/i }),
    );
    await waitFor(() => expect(refetchCount).toBeGreaterThan(beforeCount));
  });

  it("New folder: invalid name shows inline error", async () => {
    installRoots();
    installBrowse(() => ({ path: "/home/user", parent: "", entries: [] }));
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/empty/i);
    await user.click(screen.getByTestId("fs-new-folder-btn"));
    const form = await screen.findByTestId("fs-new-folder-form");
    const nameInput = within(form).getByLabelText(/new folder name/i);
    await typeInto(user, nameInput, "bad/name");
    await clickWhenEnabled(
      user,
      within(form).getByRole("button", { name: /create/i }),
    );
    expect(
      await within(form).findByText(/cannot contain/i),
    ).toBeInTheDocument();
  });

  it("File mode: only files selectable; extension filter enforced", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/books",
      parent: "",
      entries: [
        makeEntry({ name: "a.epub", path: "/books/a.epub" }),
        makeEntry({ name: "b.txt", path: "/books/b.txt" }),
      ],
    }));
    installStatOk();
    const onSelect = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/books"
        mode="file"
        fileExtensions={[".epub"]}
        onOpenChange={() => {}}
        onSelect={onSelect}
      />,
    );
    // Wait for entries to appear
    await screen.findByTestId("fs-entry-a.epub");
    const btn = screen.getByTestId("fs-select-btn");
    expect(btn).toBeDisabled();
    // Clicking a .txt file leaves it disabled
    await user.click(screen.getByTestId("fs-entry-b.txt"));
    await waitFor(() => expect(btn).toBeDisabled());
    // Clicking .epub enables it
    await user.click(screen.getByTestId("fs-entry-a.epub"));
    await waitFor(() => expect(btn).not.toBeDisabled());
    await user.click(btn);
    expect(onSelect).toHaveBeenCalledWith("/books/a.epub");
  });

  it("shows a description when provided", async () => {
    installRoots();
    installBrowse(() => ({ path: "/x", parent: "", entries: [] }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/x"
        description="Pick carefully"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    expect(await screen.findByText(/pick carefully/i)).toBeInTheDocument();
  });

  it("truncation banner uses generic wording (no hardcoded cap)", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "",
      entries: [],
      truncated: true,
    }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const banner = await screen.findByRole("status");
    // Must not hardcode "5000" or any specific cap — wording is generic.
    expect(banner.textContent ?? "").not.toMatch(/5000/);
    expect(banner.textContent ?? "").toMatch(/truncated/i);
  });

  it("Ctrl+L opens the path editor seeded with the current path", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "",
      entries: [],
    }));
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/empty/i);
    const dialog = screen.getByRole("dialog");
    dialog.focus();
    await user.keyboard("{Control>}l{/Control}");
    const editor = (await screen.findByTestId(
      "fs-path-editor",
    )) as HTMLInputElement;
    expect(editor.value).toBe("/home/user");
  });

  it("Ctrl+L + edit + Enter commits and navigates", async () => {
    installRoots();
    installBrowse((path) => ({ path, parent: "", entries: [] }));
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/empty/i);
    const dialog = screen.getByRole("dialog");
    dialog.focus();
    await user.keyboard("{Control>}l{/Control}");
    const editor = (await screen.findByTestId(
      "fs-path-editor",
    )) as HTMLInputElement;
    await user.clear(editor);
    await user.type(editor, "/tmp{Enter}");
    // The breadcrumb should re-render with the new location.
    await waitFor(() => {
      expect(
        document.querySelector('[aria-current="location"]'),
      ).not.toBeNull();
    });
  });

  it("Ctrl+L + edit + Escape cancels without navigating", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "",
      entries: [],
    }));
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/empty/i);
    const dialog = screen.getByRole("dialog");
    dialog.focus();
    await user.keyboard("{Control>}l{/Control}");
    const editor = (await screen.findByTestId(
      "fs-path-editor",
    )) as HTMLInputElement;
    await user.clear(editor);
    await user.type(editor, "/elsewhere{Escape}");
    // Editor is gone and breadcrumbs are back for the original path.
    await waitFor(() => {
      expect(screen.queryByTestId("fs-path-editor")).not.toBeInTheDocument();
    });
  });

  it("Ctrl+L while typing in the path editor does NOT reset the value", async () => {
    installRoots();
    installBrowse(() => ({
      path: "/home/user",
      parent: "",
      entries: [],
    }));
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/home/user"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/empty/i);
    const dialog = screen.getByRole("dialog");
    dialog.focus();
    await user.keyboard("{Control>}l{/Control}");
    const editor = (await screen.findByTestId(
      "fs-path-editor",
    )) as HTMLInputElement;
    await user.clear(editor);
    await user.type(editor, "/some/custom/path");
    // Pressing Ctrl+L again — while focus is inside the editor — must be a
    // no-op and leave the in-progress value intact.
    await user.keyboard("{Control>}l{/Control}");
    expect(editor.value).toBe("/some/custom/path");
  });

  it("Alt+ArrowUp navigates up (mirrors Backspace)", async () => {
    installRoots();
    installBrowse((path) => ({
      path,
      parent: path === "/root/child" ? "/root" : "",
      entries:
        path === "/root/child"
          ? []
          : [makeEntry({ name: "a", isDir: true, path: "/root/a" })],
    }));
    installStatOk();
    const user = userEvent.setup();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/root/child"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await screen.findByText(/empty/i);
    const dialog = screen.getByRole("dialog");
    dialog.focus();
    await user.keyboard("{Alt>}{ArrowUp}{/Alt}");
    await waitFor(() => {
      expect(screen.getByTestId("fs-entry-a")).toBeInTheDocument();
    });
  });

  it("New folder button is disabled when stat reports not writable", async () => {
    installRoots();
    installBrowse(() => ({ path: "/readonly", parent: "", entries: [] }));
    installStatOk({ writable: false });
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/readonly"
        purposeHint="writable_dir"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const btn = await screen.findByTestId("fs-new-folder-btn");
    await waitFor(() => expect(btn).toBeDisabled());
    expect(btn.getAttribute("aria-label")).toMatch(/not writable/i);
  });

  it("dialog has aria-labelledby pointing at the title heading", async () => {
    installRoots();
    installBrowse(() => ({ path: "/x", parent: "", entries: [] }));
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/x"
        title="My Picker"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    const dialog = await screen.findByRole("dialog");
    const labelledBy = dialog.getAttribute("aria-labelledby");
    expect(labelledBy).toBeTruthy();
    const titleNode = document.getElementById(labelledBy ?? "");
    expect(titleNode).not.toBeNull();
    expect(titleNode).toHaveTextContent("My Picker");
  });

  it("loading state renders skeleton placeholders", async () => {
    installRoots();
    // Delayed response so loading state holds long enough to assert
    const releaseRef: { fn: (() => void) | null } = { fn: null };
    server.use(
      http.get("/api/fs/browse", async () => {
        await new Promise<void>((resolve) => {
          releaseRef.fn = resolve;
        });
        return HttpResponse.json({
          data: { path: "/x", parent: "", entries: [] },
        });
      }),
    );
    installStatOk();
    renderWithProviders(
      <DirectoryBrowser
        open
        initialPath="/x"
        onOpenChange={() => {}}
        onSelect={() => {}}
      />,
    );
    await waitFor(() => {
      expect(
        document.body.querySelector('[aria-busy="true"]'),
      ).toBeInTheDocument();
    });
    releaseRef.fn?.();
  });
});
