import { afterEach, beforeEach, describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import { PointerEventsCheckLevel } from "@testing-library/user-event";
import { Route, Routes, useLocation } from "react-router-dom";

import {
  renderWithProviders,
  screen,
  waitFor,
  userEvent,
  within,
} from "@/test/test-utils";
import {
  expectAriaControlsTargetsToExist,
  expectAriaReferencesToExist,
} from "@/test/dom-assertions";
import { server } from "@/test/msw-server";
import { testPrincipal } from "@/test/msw-handlers";
import { readStoredSession } from "@/lib/session-storage";
import { __resetAuthTokenForTests } from "@/lib/auth-token";
import Layout, { navItems } from "@/components/Layout";

function installCalibreFlag(value: "true" | "false") {
  server.use(
    http.get("/api/config/:key", ({ params }) => {
      const key = params.key as string;
      if (key === "calibre_enabled") {
        return HttpResponse.json({ data: { key, value } });
      }
      if (key === "wizard_completed") {
        return HttpResponse.json({ data: { key, value: "true" } });
      }
      return HttpResponse.json({ data: { key, value: "" } });
    }),
  );
}

function LocationProbe() {
  const location = useLocation();
  return (
    <div data-testid="location-probe">{`${location.pathname}${location.search}`}</div>
  );
}

function renderLayoutWithLocationProbe(initialPath = "/"): void {
  renderWithProviders(
    <Routes>
      <Route path="/" element={<Layout />}>
        <Route index element={<LocationProbe />} />
        <Route path="library" element={<LocationProbe />} />
        <Route path="books/new" element={<LocationProbe />} />
        <Route path="*" element={<LocationProbe />} />
      </Route>
    </Routes>,
    { initialEntries: [initialPath] },
  );
}

function sidebarLinkSnapshot(sidebar: HTMLElement): string {
  const links = within(sidebar).queryAllByRole("link");
  if (links.length === 0) {
    return "<no links in sidebar>";
  }
  return links
    .map((link) => {
      const label =
        link.textContent?.replace(/\s+/g, " ").trim() || "<empty label>";
      const href = link.getAttribute("href") ?? "<no href>";
      const current = link.getAttribute("aria-current") ?? "false";
      return `${label} => ${href} (current=${current})`;
    })
    .join(" | ");
}

function errorMessage(error: unknown): string {
  if (error instanceof Error) {
    return error.message;
  }
  return String(error);
}

function allLinkSnapshot(): string {
  const links = screen.queryAllByRole("link");
  if (links.length === 0) {
    return "<no links rendered>";
  }
  return links
    .map((link) => {
      const label =
        link.textContent?.replace(/\s+/g, " ").trim() || "<empty label>";
      const href = link.getAttribute("href") ?? "<no href>";
      const current = link.getAttribute("aria-current") ?? "false";
      return `${label} => ${href} (current=${current})`;
    })
    .join(" | ");
}

function expectPageContentFocus(): void {
  expect(screen.getByRole("main")).toHaveFocus();
  expect(screen.getByRole("button", { name: /open menu/i })).not.toHaveFocus();
}

async function waitForCalibreLink(path: string): Promise<void> {
  try {
    await screen.findByRole("link", { name: /^calibre$/i }, { timeout: 3_000 });
  } catch (error) {
    throw new Error(
      `Calibre nav link did not render for path=${path}; location=${window.location.pathname}; links=${allLinkSnapshot()}; original_error=${errorMessage(error)}`,
      { cause: error },
    );
  }
}

function getDesktopSidebar(path: string): HTMLElement {
  try {
    return screen.getByRole("complementary", {
      name: /desktop sidebar navigation/i,
    });
  } catch (error) {
    throw new Error(
      `Desktop sidebar not found for path=${path}; location=${window.location.pathname}; links=${allLinkSnapshot()}; original_error=${errorMessage(error)}`,
      { cause: error },
    );
  }
}

function getMobileSidebar(path: string): HTMLElement {
  try {
    return screen.getByRole("complementary", {
      name: /mobile sidebar navigation/i,
    });
  } catch (error) {
    throw new Error(
      `Mobile sidebar not found for path=${path}; location=${window.location.pathname}; links=${allLinkSnapshot()}; original_error=${errorMessage(error)}`,
      { cause: error },
    );
  }
}

function assertSingleActiveLink(options: {
  path: string;
  sidebar: HTMLElement;
  mode: "desktop" | "mobile";
}): void {
  const { path, sidebar, mode } = options;
  const activeLinks = within(sidebar).queryAllByRole("link", {
    current: "page",
  });
  expect(
    activeLinks,
    `expected exactly one active ${mode} nav link for path=${path}; sidebar_links=${sidebarLinkSnapshot(sidebar)}`,
  ).toHaveLength(1);

  expect(
    activeLinks[0],
    `active ${mode} nav href mismatch for path=${path}; sidebar_links=${sidebarLinkSnapshot(sidebar)}`,
  ).toHaveAttribute("href", path);
}

describe("Layout Calibre nav gating", () => {
  it("hides the Calibre link when calibre_enabled=false", async () => {
    installCalibreFlag("false");
    renderWithProviders(<Layout />);
    await waitFor(() => {
      expect(screen.queryByRole("link", { name: /^calibre$/i })).toBeNull();
    });
    // Non-Calibre links should remain visible.
    expect(
      screen.getByRole("link", { name: /dashboard/i }),
    ).toBeInTheDocument();
  });

  it("shows the Calibre link pointing to /calibre/libraries when calibre_enabled=true", async () => {
    installCalibreFlag("true");
    renderWithProviders(<Layout />);
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: /^calibre$/i }),
      ).toBeInTheDocument();
    });
    const calibreLink = screen.getByRole("link", { name: /^calibre$/i });
    expect(calibreLink).toHaveAttribute("href", "/calibre/libraries");
  });

  it("keeps the Calibre link visible while config is still loading", () => {
    // Never-resolving config request so the flag stays in loading state.
    server.use(http.get("/api/config/:key", () => new Promise(() => {})));
    renderWithProviders(<Layout />);
    // Optimistic visibility: show Calibre entry until we know otherwise.
    expect(
      screen.getByRole("link", { name: /^calibre$/i }),
    ).toBeInTheDocument();
  });

  it("does NOT render a standalone Calibre Backup sidebar entry", async () => {
    // Backup now lives as a tab inside the Calibre library detail page;
    // the sidebar should surface only the unified "Calibre" entry.
    installCalibreFlag("true");
    renderWithProviders(<Layout />);
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: /^calibre$/i }),
      ).toBeInTheDocument();
    });
    expect(
      screen.queryByRole("link", { name: /^calibre backup$/i }),
    ).toBeNull();
  });

  it("renders the Sources sidebar entry", async () => {
    // The unified Sources entry surfaces SourceConnector instances
    // (Calibre, LibraryThing, ...) and must always be visible regardless
    // of the calibre_enabled flag.
    installCalibreFlag("true");
    renderWithProviders(<Layout />);
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: /^sources$/i }),
      ).toBeInTheDocument();
    });
    const link = screen.getByRole("link", { name: /^sources$/i });
    expect(link).toHaveAttribute("href", "/settings/sources");
  });

  it("keeps the Sources sidebar entry visible when calibre_enabled=false", async () => {
    installCalibreFlag("false");
    renderWithProviders(<Layout />);
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: /^sources$/i }),
      ).toBeInTheDocument();
      expect(screen.queryByRole("link", { name: /^calibre$/i })).toBeNull();
    });
  });

  it("keeps the Calibre nav visible when config lookup fails", async () => {
    server.use(
      http.get("/api/config/:key", ({ params }) => {
        const key = params.key as string;
        if (key === "calibre_enabled") {
          return HttpResponse.json({ error: "boom" }, { status: 500 });
        }
        return HttpResponse.json({ data: { key, value: "" } });
      }),
    );
    renderWithProviders(<Layout />);

    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: /^calibre$/i }),
      ).toBeInTheDocument();
    });
    const link = screen.getByRole("link", { name: /^calibre$/i });
    expect(link).toHaveAttribute("href", "/calibre/libraries");
  });
});

describe("Layout sidebar active-state", () => {
  // Parametrize across every nav item exported from Layout so new sidebar
  // entries auto-gain active-state coverage. Calibre paths are included too
  // (the flag is installed as "true" in each test) so prefix-matching bugs
  // (e.g. "/settings" lighting up on "/settings/sources") get caught by
  // every entry, not just the two that happened to collide today.
  const allPaths = navItems.map((n) => n.to);

  it("exports at least one sidebar path for active-state coverage", () => {
    expect(allPaths).not.toHaveLength(0);
  });

  it("toggles mobile menu accessibility state and closes via close button", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    const openMenuButton = screen.getByRole("button", { name: /open menu/i });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");
    expect(openMenuButton).not.toHaveAttribute("aria-controls");
    expectAriaControlsTargetsToExist();

    await user.click(openMenuButton);

    const closeMenuButton = await screen.findByRole("button", {
      name: /close menu/i,
    });
    await waitFor(() => {
      expect(closeMenuButton).toHaveFocus();
    });
    const mobileSidebar = getMobileSidebar("/");
    expect(mobileSidebar).toHaveAttribute("id", "mobile-sidebar-navigation");
    expect(openMenuButton).toHaveAttribute("aria-expanded", "true");
    expect(openMenuButton).toHaveAttribute(
      "aria-controls",
      "mobile-sidebar-navigation",
    );
    expectAriaControlsTargetsToExist();

    await user.click(closeMenuButton);
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: /close menu/i })).toBeNull();
    });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");
    expect(openMenuButton).not.toHaveAttribute("aria-controls");
    expect(openMenuButton).toHaveFocus();
  });

  it("closes the mobile menu when the backdrop is clicked", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    const openMenuButton = screen.getByRole("button", { name: /open menu/i });
    await user.click(openMenuButton);
    const closeMenuButton = await screen.findByRole("button", {
      name: /close menu/i,
    });
    closeMenuButton.focus();

    await user.click(screen.getByTestId("mobile-menu-backdrop"));
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: /close menu/i })).toBeNull();
    });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");
    expect(openMenuButton).toHaveFocus();
  });

  it("closes the mobile menu when Escape is pressed", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    const openMenuButton = screen.getByRole("button", { name: /open menu/i });
    await user.click(openMenuButton);
    const closeMenuButton = await screen.findByRole("button", {
      name: /close menu/i,
    });
    closeMenuButton.focus();

    await user.keyboard("{Escape}");

    await waitFor(() => {
      expect(screen.queryByRole("button", { name: /close menu/i })).toBeNull();
    });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");
    expect(openMenuButton).toHaveFocus();
  });

  it("closes the mobile menu when a mobile nav link is clicked", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderLayoutWithLocationProbe("/");

    await waitForCalibreLink("/");

    const openMenuButton = screen.getByRole("button", { name: /open menu/i });
    await user.click(openMenuButton);
    await screen.findByRole("button", { name: /close menu/i });

    const mobileSidebar = getMobileSidebar("/");
    await user.click(
      within(mobileSidebar).getByRole("link", { name: /^library$/i }),
    );

    await waitFor(() => {
      expect(screen.queryByRole("button", { name: /close menu/i })).toBeNull();
    });
    await waitFor(() => {
      expect(screen.getByTestId("location-probe")).toHaveTextContent(
        /^\/library$/,
      );
    });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");
    expectPageContentFocus();
  });

  it("renders a desktop nav link for every exported nav item when enabled", async () => {
    installCalibreFlag("true");
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    const sidebar = getDesktopSidebar("/");
    const navigation = within(sidebar).getByRole("navigation", {
      name: "Primary",
    });
    const links = within(navigation).queryAllByRole("link");
    expect(links).toHaveLength(navItems.length);
    expect(
      within(sidebar).getByRole("link", { name: "Reading devices" }),
    ).toHaveAttribute("href", "/settings/reading-devices");
  });

  it("closes the mobile menu when search is submitted", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      // Windows CI can be sensitive to pointer-event checks in large DOM trees.
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderLayoutWithLocationProbe("/");

    await waitForCalibreLink("/");

    const openMenuButton = screen.getByRole("button", { name: /open menu/i });
    await user.click(openMenuButton);
    await screen.findByRole("button", { name: /close menu/i });

    const searchInput = screen.getByRole("searchbox", {
      name: /search library/i,
    });
    await user.type(searchInput, "dune{enter}");

    await waitFor(() => {
      expect(screen.queryByRole("button", { name: /close menu/i })).toBeNull();
    });
    await waitFor(() => {
      expect(screen.getByTestId("location-probe")).toHaveTextContent(
        /^\/library\?q=dune$/,
      );
    });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");
    expect(searchInput).toHaveValue("");
    expectPageContentFocus();
  });

  it("URL-encodes reserved characters in submitted search queries", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderLayoutWithLocationProbe("/");

    await waitForCalibreLink("/");

    const searchInput = screen.getByRole("searchbox", {
      name: /search library/i,
    });
    searchInput.focus();
    await user.type(searchInput, "a+b & c/d?{enter}");

    await waitFor(() => {
      expect(screen.getByTestId("location-probe")).toHaveTextContent(
        /^\/library\?q=a%2Bb%20%26%20c%2Fd%3F$/,
      );
    });
    expect(searchInput).toHaveValue("");
    expect(searchInput).toHaveFocus();
  });

  it("does not navigate or close the menu for whitespace-only search", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderLayoutWithLocationProbe("/");

    await waitForCalibreLink("/");

    const openMenuButton = screen.getByRole("button", { name: /open menu/i });
    await user.click(openMenuButton);
    await screen.findByRole("button", { name: /close menu/i });

    const searchInput = screen.getByRole("searchbox", {
      name: /search library/i,
    });
    await user.type(searchInput, "   {enter}");

    expect(
      screen.queryByRole("button", { name: /close menu/i }),
    ).not.toBeNull();
    expect(openMenuButton).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("location-probe")).toHaveTextContent(/^\/$/);
    expect(searchInput).toHaveValue("   ");
  });

  it("navigates to Add Book from desktop when menu is closed", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderLayoutWithLocationProbe("/");

    await waitForCalibreLink("/");

    const openMenuButton = screen.getByRole("button", { name: /open menu/i });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");

    const addBookButton = screen.getByRole("button", { name: /add book/i });
    addBookButton.focus();

    await user.click(addBookButton);

    await waitFor(() => {
      expect(screen.getByTestId("location-probe")).toHaveTextContent(
        /^\/books\/new$/,
      );
    });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");
    expect(addBookButton).toHaveFocus();
  });

  it("renders the notifications trigger in the header", async () => {
    installCalibreFlag("true");
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");
    expect(
      screen.getByRole("button", { name: /notifications/i }),
    ).toBeInTheDocument();
  });

  it("wires and restores focus for notification panel dismissal", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    const trigger = screen.getByRole("button", { name: /notifications/i });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(trigger).not.toHaveAttribute("aria-controls");

    await user.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    expectAriaReferencesToExist();

    await user.click(
      screen.getByRole("button", { name: /close notifications/i }),
    );
    await waitFor(() => {
      expect(trigger).toHaveAttribute("aria-expanded", "false");
    });
    expect(trigger).not.toHaveAttribute("aria-controls");
    expect(trigger).toHaveFocus();

    await user.click(trigger);
    await user.keyboard("{Escape}");
    await waitFor(() => {
      expect(trigger).toHaveAttribute("aria-expanded", "false");
    });
    expect(trigger).toHaveFocus();

    await user.click(trigger);
    const searchInput = screen.getByRole("searchbox", {
      name: /search library/i,
    });
    await user.click(searchInput);
    await waitFor(() => {
      expect(trigger).toHaveAttribute("aria-expanded", "false");
    });
    expect(searchInput).toHaveFocus();
  });

  it("closes the mobile menu when Add Book is clicked", async () => {
    installCalibreFlag("true");
    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderLayoutWithLocationProbe("/");

    await waitForCalibreLink("/");

    const openMenuButton = screen.getByRole("button", { name: /open menu/i });
    await user.click(openMenuButton);
    await screen.findByRole("button", { name: /close menu/i });

    await user.click(screen.getByRole("button", { name: /add book/i }));

    await waitFor(() => {
      expect(screen.queryByRole("button", { name: /close menu/i })).toBeNull();
    });
    await waitFor(() => {
      expect(screen.getByTestId("location-probe")).toHaveTextContent(
        /^\/books\/new$/,
      );
    });
    expect(openMenuButton).toHaveAttribute("aria-expanded", "false");
    expectPageContentFocus();
  });

  for (const path of allPaths) {
    it(`marks exactly one nav link active in the desktop sidebar at ${path}`, async () => {
      installCalibreFlag("true");
      renderWithProviders(<Layout />, { initialEntries: [path] });

      await waitForCalibreLink(path);

      const sidebar = getDesktopSidebar(path);
      assertSingleActiveLink({ path, sidebar, mode: "desktop" });
    });
  }

  for (const path of allPaths) {
    it(`marks exactly one nav link active in the mobile sidebar at ${path}`, async () => {
      installCalibreFlag("true");
      const user = userEvent.setup({
        pointerEventsCheck: PointerEventsCheckLevel.Never,
      });
      renderWithProviders(<Layout />, { initialEntries: [path] });

      await waitForCalibreLink(path);

      // Open the mobile overlay so its sidebar mounts.
      await user.click(screen.getByRole("button", { name: /open menu/i }));

      // Wait for the close affordance to appear before asserting links so
      // slower CI runners cannot race sidebar mount state transitions.
      await waitFor(() => {
        const closeButton = screen.queryByRole("button", {
          name: /close menu/i,
        });
        expect(
          closeButton,
          `mobile menu did not open for path=${path}; location=${window.location.pathname}`,
        ).not.toBeNull();
      });

      const sidebar = getMobileSidebar(path);
      assertSingleActiveLink({ path, sidebar, mode: "mobile" });
    });
  }

  it("shows the Recommendations sidebar entry (renamed from AI Recs)", async () => {
    installCalibreFlag("true");
    renderWithProviders(<Layout />);
    await waitFor(() => {
      expect(
        screen.getByRole("link", { name: /^recommendations$/i }),
      ).toBeInTheDocument();
    });
    const link = screen.getByRole("link", { name: /^recommendations$/i });
    expect(link).toHaveAttribute("href", "/recommendations");
    expect(screen.queryByRole("link", { name: /^ai recs$/i })).toBeNull();
  });
});

describe("Layout account control", () => {
  beforeEach(() => {
    localStorage.clear();
    __resetAuthTokenForTests();
  });

  afterEach(() => {
    localStorage.clear();
    __resetAuthTokenForTests();
  });

  it("renders the signed-in user's display name", async () => {
    installCalibreFlag("true");
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    // The default MSW principal's displayName is shown in the sidebar.
    const names = await screen.findAllByText(testPrincipal.user.displayName);
    expect(names.length).toBeGreaterThan(0);
  });

  it("derives the account sublabel from the admin principal", async () => {
    installCalibreFlag("true");
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    const sublabels = await screen.findAllByTestId("account-sublabel");
    expect(sublabels[0]).toHaveTextContent(
      `Instance admin · ${testPrincipal.user.email}`,
    );
    expect(screen.queryByText("Admin workspace")).toBeNull();
  });

  it("does not label non-admin principals as admin", async () => {
    installCalibreFlag("true");
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            ...testPrincipal,
            instanceAdmin: false,
            user: {
              ...testPrincipal.user,
              displayName: "Reader User",
              email: "reader@example.test",
            },
          },
        }),
      ),
    );
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    const sublabels = await screen.findAllByTestId("account-sublabel");
    expect(sublabels[0]).toHaveTextContent("Member · reader@example.test");
    expect(screen.queryByText(/admin workspace/i)).toBeNull();
  });

  it("signs out via the sign-out button, hitting logout and clearing storage", async () => {
    installCalibreFlag("true");
    let logoutHit = 0;
    server.use(
      http.post("/api/auth/logout", () => {
        logoutHit += 1;
        return HttpResponse.json({ data: { status: "ok" } });
      }),
    );

    const user = userEvent.setup({
      pointerEventsCheck: PointerEventsCheckLevel.Never,
    });
    renderWithProviders(<Layout />, { initialEntries: ["/"] });

    await waitForCalibreLink("/");

    // A real <button> with an accessible name; there's a desktop + mobile copy
    // so target the first.
    const signOutButton = screen.getAllByRole("button", {
      name: /sign out/i,
    })[0];
    await user.click(signOutButton);

    await waitFor(() => {
      expect(logoutHit).toBe(1);
    });
    // logout() ran a full teardown: the shared storage session is cleared.
    await waitFor(() => {
      expect(readStoredSession()).toBeNull();
    });
  });
});
