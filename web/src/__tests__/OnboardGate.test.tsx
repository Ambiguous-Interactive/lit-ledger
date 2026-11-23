import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";
import { delay } from "msw/utils/delay";
import { useEffect, type ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";

import {
  act,
  makeTestQueryClient,
  screen,
  seedAuthenticatedSession,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { AppBody } from "@/App";
import { AuthProvider } from "@/lib/auth-context";
import { rememberLibrarySeedTarget } from "@/lib/onboarding";

function PathRecorder({ history }: { history: string[] }) {
  const location = useLocation();
  useEffect(() => {
    history.push(location.pathname);
  }, [history, location.pathname]);
  return null;
}

function mount(
  initialEntries: string[],
  history?: string[],
  queryClient = makeTestQueryClient(),
) {
  // The global auth gate now wraps AppBody; seed an authenticated session so
  // the onboard subtree under test renders.
  seedAuthenticatedSession();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>
        <AuthProvider>
          {history ? <PathRecorder history={history} /> : null}
          {children}
        </AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>
  );
  const utils = render(<AppBody />, { wrapper: Wrapper });
  return { ...utils, queryClient };
}

function emptyBooks() {
  return HttpResponse.json({
    data: [],
    meta: { total: 0, limit: 1, offset: 0 },
  });
}

function someBooks(total: number) {
  return HttpResponse.json({
    data: [
      {
        id: 1,
        title: "Sample Book",
        source: "manual",
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      },
    ],
    meta: { total, limit: 1, offset: 0 },
  });
}

function notFound() {
  return HttpResponse.json(
    { error: { code: 404, message: "not found" } },
    { status: 404 },
  );
}

function wizardComplete() {
  return HttpResponse.json({
    data: { key: "wizard_completed", value: "true" },
  });
}

function librarySeeded() {
  return HttpResponse.json({
    data: { key: "library_seeded", value: "true" },
  });
}

describe("AppBody onboard gate", () => {
  it("wizard complete + library_seeded=true: renders Dashboard, no flash to /onboard", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () => wizardComplete()),
      http.get("/api/config/library_seeded", () => librarySeeded()),
      http.get("/api/books", () => emptyBooks()),
    );

    mount(["/"]);

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
    // Hold for a beat to confirm the dashboard does not get unmounted.
    const start = Date.now();
    while (Date.now() - start < 60) {
      expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
      await new Promise((r) => setTimeout(r, 5));
    }
  });

  it("wizard complete + library_seeded 404 + books.total > 0: renders Dashboard (book presence implies seeded)", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () => wizardComplete()),
      http.get("/api/config/library_seeded", () => notFound()),
      http.get("/api/books", () => someBooks(1)),
    );

    mount(["/"]);

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
  });

  it("wizard complete + library_seeded 404 + books.total === 0: renders LibrarySeedWizard", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () => wizardComplete()),
      http.get("/api/config/library_seeded", () => notFound()),
      http.get("/api/books", () => emptyBooks()),
    );

    mount(["/"]);

    await waitFor(() => {
      expect(
        screen.getByTestId("library-seed-wizard-root"),
      ).toBeInTheDocument();
    });
    expect(screen.queryByTestId("dashboard-root")).toBeNull();
  });

  it("never flashes Dashboard while books query is still loading", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () => wizardComplete()),
      http.get("/api/config/library_seeded", () => notFound()),
      http.get("/api/books", async () => {
        await delay(40);
        return emptyBooks();
      }),
    );

    mount(["/"]);

    const start = Date.now();
    while (Date.now() - start < 60) {
      expect(screen.queryByTestId("dashboard-root")).toBeNull();
      await new Promise((r) => setTimeout(r, 5));
    }

    await waitFor(() => {
      expect(
        screen.getByTestId("library-seed-wizard-root"),
      ).toBeInTheDocument();
    });
    expect(screen.queryByTestId("dashboard-root")).toBeNull();
  });

  it("redirects /library to /onboard in needsSeed state without flashing Library", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () => wizardComplete()),
      http.get("/api/config/library_seeded", () => notFound()),
      http.get("/api/books", () => emptyBooks()),
    );

    mount(["/library"]);

    await waitFor(() => {
      expect(
        screen.getByTestId("library-seed-wizard-root"),
      ).toBeInTheDocument();
    });
    // Library page's primary heading must never render.
    expect(screen.queryByRole("heading", { name: /^library$/i })).toBeNull();
    expect(screen.queryByTestId("dashboard-root")).toBeNull();
  });

  it("post-skip flow: optimistic cache write transitions URL to / exactly once and no wizard re-mount", async () => {
    let librarySeeded = false;
    server.use(
      http.get("/api/config/wizard_completed", () => wizardComplete()),
      http.get("/api/config/library_seeded", () =>
        librarySeeded
          ? HttpResponse.json({
              data: { key: "library_seeded", value: "true" },
            })
          : notFound(),
      ),
      http.get("/api/books", () => emptyBooks()),
    );

    const pathHistory: string[] = [];
    function PathRecorder() {
      const location = useLocation();
      useEffect(() => {
        pathHistory.push(location.pathname);
      }, [location.pathname]);
      return null;
    }

    seedAuthenticatedSession();
    const queryClient = makeTestQueryClient();
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={["/onboard"]}>
          <AuthProvider>
            <PathRecorder />
            <AppBody />
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    await waitFor(() => {
      expect(
        screen.getByTestId("library-seed-wizard-root"),
      ).toBeInTheDocument();
    });

    // Simulate the LibrarySeedWizard skip-mutation onSuccess.
    librarySeeded = true;
    await act(async () => {
      queryClient.setQueryData(["config", "library_seeded"], {
        data: { key: "library_seeded", value: "true" },
      });
      await queryClient.invalidateQueries({
        queryKey: ["config", "library_seeded"],
      });
    });

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });

    // After landing, the wizard must not reappear.
    const settleStart = Date.now();
    while (Date.now() - settleStart < 150) {
      expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
      await new Promise((r) => setTimeout(r, 10));
    }

    // Once "/" arrived, no later "/onboard" entries.
    const firstRootIdx = pathHistory.findIndex((p) => p === "/");
    expect(firstRootIdx).toBeGreaterThanOrEqual(0);
    expect(pathHistory.slice(firstRootIdx + 1)).not.toContain("/onboard");
  });

  it.each(["/onboard", "/onboard/", "/Onboard"])(
    "redirects %s to / when already seeded (bookmark case)",
    async (initialPath) => {
      // Seed the gate queries directly instead of mutating the process-wide
      // MSW handler registry. Vitest runs this suite beside other files, and
      // a handler override can otherwise be reset while this async redirect
      // is waiting on React Query. The auth/dashboard requests still use the
      // shared default handlers.
      const queryClient = makeTestQueryClient();
      queryClient.setQueryData(["config", "wizard_completed"], {
        data: { key: "wizard_completed", value: "true" },
      });
      queryClient.setQueryData(["config", "library_seeded"], {
        data: { key: "library_seeded", value: "true" },
      });
      queryClient.setQueryData(["books", "count-for-onboard-gate"], {
        data: [],
        meta: { total: 0, limit: 1, offset: 0 },
      });

      const pathHistory: string[] = [];
      mount([initialPath], pathHistory, queryClient);

      await waitFor(() => {
        expect(pathHistory).toContain("/");
        expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
      });
      expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
    },
  );

  it("redirects /onboard to / when book presence already implies seeded", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () => wizardComplete()),
      http.get("/api/config/library_seeded", () => notFound()),
      http.get("/api/books", () => someBooks(1)),
    );

    mount(["/onboard"]);

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
  });

  it("falls back to / when a consumed seed target points back to /onboard", async () => {
    rememberLibrarySeedTarget("/onboard?stale=1");
    server.use(
      http.get("/api/config/wizard_completed", () => wizardComplete()),
      http.get("/api/config/library_seeded", () => librarySeeded()),
      http.get("/api/books", () => emptyBooks()),
    );

    mount(["/onboard"]);

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
  });

  it("wizard_completed 404 + library state irrelevant: renders SetupWizard (gates do not interfere)", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () => notFound()),
      http.get("/api/config/library_seeded", () => notFound()),
      http.get("/api/books", () => emptyBooks()),
    );

    mount(["/"]);

    await waitFor(() => {
      expect(screen.getByTestId("setup-wizard-root")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("library-seed-wizard-root")).toBeNull();
    expect(screen.queryByTestId("dashboard-root")).toBeNull();
  });
});
