import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw";

import {
  renderWithProviders,
  screen,
  waitFor,
  userEvent,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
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
});

describe("Layout sidebar active-state", () => {
  // Parametrize across every nav item exported from Layout so new sidebar
  // entries auto-gain active-state coverage. Calibre paths are included too
  // (the flag is installed as "true" in each test) so prefix-matching bugs
  // (e.g. "/settings" lighting up on "/settings/sources") get caught by
  // every entry, not just the two that happened to collide today.
  const allPaths = navItems.map((n) => n.to);

  for (const path of allPaths) {
    it(`marks exactly one nav link active in the desktop sidebar at ${path}`, async () => {
      installCalibreFlag("true");
      renderWithProviders(<Layout />, { initialEntries: [path] });

      // Wait for Calibre link to appear so the sidebar has rendered all
      // items (gating query has resolved).
      await waitFor(() => {
        expect(
          screen.getByRole("link", { name: /^calibre$/i }),
        ).toBeInTheDocument();
      });

      // Scope queries to the desktop sidebar so we don't accidentally
      // double-count links if the mobile overlay is ever open.
      const desktopSidebar = document.querySelector(
        "aside.hidden.md\\:block",
      ) as HTMLElement | null;
      expect(desktopSidebar).not.toBeNull();
      const sidebar = desktopSidebar as HTMLElement;

      // NavLink sets aria-current="page" on active links per the a11y
      // contract (https://reactrouter.com/en/main/components/nav-link).
      // Selecting on that attribute instead of a Tailwind class keeps
      // the assertion stable across styling refactors.
      const activeLinks = within(sidebar).getAllByRole("link", {
        current: "page",
      });
      expect(activeLinks).toHaveLength(1);
      // This checks the raw href attribute string (not the resolved `.href`
      // DOM property, which would expand to an absolute URL).
      expect(activeLinks[0]).toHaveAttribute("href", path);
    });
  }

  for (const path of allPaths) {
    it(`marks exactly one nav link active in the mobile sidebar at ${path}`, async () => {
      installCalibreFlag("true");
      const user = userEvent.setup();
      renderWithProviders(<Layout />, { initialEntries: [path] });

      await waitFor(() => {
        expect(
          screen.getByRole("link", { name: /^calibre$/i }),
        ).toBeInTheDocument();
      });

      // Open the mobile overlay so its sidebar mounts.
      await user.click(screen.getByRole("button", { name: /open menu/i }));

      // Scope to the mobile sidebar specifically; with the overlay open the
      // same NavLink is rendered twice (desktop + mobile), so we need to
      // pick the mobile aside unambiguously.
      const mobileSidebar = document.querySelector(
        "aside.fixed.inset-y-0.left-0.z-50",
      ) as HTMLElement | null;
      expect(mobileSidebar).not.toBeNull();
      const sidebar = mobileSidebar as HTMLElement;

      const activeLinks = within(sidebar).getAllByRole("link", {
        current: "page",
      });
      expect(activeLinks).toHaveLength(1);
      // This checks the raw href attribute string (not the resolved `.href`
      // DOM property, which would expand to an absolute URL).
      expect(activeLinks[0]).toHaveAttribute("href", path);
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
