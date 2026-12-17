import { describe, it, expect, vi } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { PathInputWithBrowser } from "@/components/filesystem/PathInputWithBrowser";

function installStat(
  writable = true,
  isDir = true,
  hints: string[] = [],
): void {
  server.use(
    http.get("/api/fs/stat", ({ request }) => {
      const url = new URL(request.url);
      const path = url.searchParams.get("path") ?? "";
      return HttpResponse.json({
        data: {
          name: path.split("/").filter(Boolean).pop() ?? "/",
          path,
          isDir,
          isSymlink: false,
          size: 0,
          modTime: "2024-01-01T00:00:00Z",
          readable: true,
          writable,
          hints,
        },
      });
    }),
  );
}

describe("PathInputWithBrowser", () => {
  it("renders with value and emits onChange on typing", async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="/hello"
        onChange={onChange}
        aria-label="path"
      />,
    );
    const input = screen.getByLabelText("path");
    expect(input).toHaveValue("/hello");
    await user.type(input, "!");
    // onChange should have been called at least once with characters appended
    expect(onChange).toHaveBeenCalled();
    const last = onChange.mock.calls.at(-1)?.[0] as string;
    expect(last).toContain("!");
  });

  it("Browse button opens the dialog", async () => {
    const user = userEvent.setup();
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="/"
        onChange={() => {}}
        aria-label="path"
      />,
    );
    await user.click(screen.getByTestId("path-input-browse-btn"));
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });

  it("Selecting a path from the dialog calls onChange", async () => {
    server.use(
      http.get("/api/fs/roots", () =>
        HttpResponse.json({ data: [{ path: "/home", label: "Home" }] }),
      ),
      http.get("/api/fs/browse", () =>
        HttpResponse.json({
          data: { path: "/home", parent: "", entries: [] },
        }),
      ),
    );
    installStat();
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="/home"
        onChange={onChange}
        aria-label="path"
      />,
    );
    await user.click(screen.getByTestId("path-input-browse-btn"));
    const selectBtn = await screen.findByTestId("fs-select-btn");
    await waitFor(() => expect(selectBtn).not.toBeDisabled());
    await user.click(selectBtn);
    expect(onChange).toHaveBeenCalledWith("/home");
  });

  it("can browse from a separate initial path and route selection through onBrowseSelect", async () => {
    server.use(
      http.get("/api/fs/roots", () =>
        HttpResponse.json({ data: [{ path: "/home", label: "Home" }] }),
      ),
      http.get("/api/fs/browse", ({ request }) => {
        const url = new URL(request.url);
        const path = url.searchParams.get("path") ?? "";
        return HttpResponse.json({
          data: { path, parent: "", entries: [] },
        });
      }),
    );
    installStat();
    const onChange = vi.fn();
    const onBrowseSelect = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="Author/Book/cover.jpg"
        onChange={onChange}
        onBrowseSelect={onBrowseSelect}
        browseInitialPath="/home"
        aria-label="path"
      />,
    );

    await user.click(screen.getByTestId("path-input-browse-btn"));
    const selectBtn = await screen.findByTestId("fs-select-btn");
    await waitFor(() => expect(selectBtn).not.toBeDisabled());
    await user.click(selectBtn);

    expect(onBrowseSelect).toHaveBeenCalledWith("/home");
    expect(onChange).not.toHaveBeenCalled();
  });

  it("does not fall back to the visible value when an empty browse initial path is provided", async () => {
    const browsePaths: string[] = [];
    server.use(
      http.get("/api/fs/roots", () =>
        HttpResponse.json({ data: [{ path: "/home", label: "Home" }] }),
      ),
      http.get("/api/fs/browse", ({ request }) => {
        const url = new URL(request.url);
        const path = url.searchParams.get("path") ?? "";
        browsePaths.push(path);
        return HttpResponse.json({
          data: { path, parent: "", entries: [] },
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="Author/Book/cover.jpg"
        onChange={() => {}}
        browseInitialPath=""
        aria-label="path"
      />,
    );

    await user.click(screen.getByTestId("path-input-browse-btn"));

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    await waitFor(() => expect(browsePaths).toContain("/home"));
    expect(browsePaths).not.toContain("Author/Book/cover.jpg");
  });

  it("shows a valid icon when purposeHint=writable_dir and stat says writable", async () => {
    installStat(true, true);
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="/ok"
        onChange={() => {}}
        purposeHint="writable_dir"
        aria-label="path"
      />,
    );
    await waitFor(
      () => {
        expect(screen.getByLabelText("Valid path")).toBeInTheDocument();
      },
      { timeout: 2000 },
    );
  });

  it("shows an invalid icon when stat returns non-writable", async () => {
    installStat(false, true);
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="/readonly"
        onChange={() => {}}
        purposeHint="writable_dir"
        aria-label="path"
      />,
    );
    await waitFor(
      () => {
        expect(screen.getByLabelText("Invalid path")).toBeInTheDocument();
      },
      { timeout: 2000 },
    );
  });

  it("does not render a placeholder containing /path/to/", () => {
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value=""
        onChange={() => {}}
        aria-label="path"
      />,
    );
    const input = screen.getByLabelText("path") as HTMLInputElement;
    expect(input.placeholder ?? "").not.toContain("/path/to/");
  });

  it("forwards the id and aria-label for accessibility", () => {
    renderWithProviders(
      <PathInputWithBrowser
        id="my-path"
        value="/x"
        onChange={() => {}}
        aria-label="library path"
      />,
    );
    const input = screen.getByLabelText("library path");
    expect(input.id).toBe("my-path");
  });

  it("renders externally provided validationMessage with alert role", () => {
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="/x"
        onChange={() => {}}
        invalid
        validationMessage="must be absolute"
        aria-label="path"
      />,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("must be absolute");
  });

  it("does not stat when purposeHint is undefined or 'any'", async () => {
    let statCalls = 0;
    server.use(
      http.get("/api/fs/stat", () => {
        statCalls += 1;
        return HttpResponse.json({
          data: {
            name: "x",
            path: "/x",
            isDir: true,
            isSymlink: false,
            size: 0,
            modTime: "2024-01-01T00:00:00Z",
            readable: true,
            writable: true,
          },
        });
      }),
    );
    renderWithProviders(
      <PathInputWithBrowser
        id="p"
        value="/x"
        onChange={() => {}}
        aria-label="path"
      />,
    );
    // Wait beyond debounce window (400ms) to be sure no request fires
    await new Promise((r) => setTimeout(r, 600));
    expect(statCalls).toBe(0);
  });
});
