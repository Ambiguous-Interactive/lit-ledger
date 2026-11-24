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
import { testPrincipal } from "@/test/msw-handlers";
import { AppBody } from "@/App";
import { AuthProvider } from "@/lib/auth-context";

function mount(initialEntries: string[]) {
  // The global auth gate now wraps AppBody; seed an authenticated session so
  // the gate resolves and the wizard/onboard subtree under test renders.
  seedAuthenticatedSession();
  const queryClient = makeTestQueryClient();
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>
        <AuthProvider>{children}</AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>
  );
  const utils = render(<AppBody />, { wrapper: Wrapper });
  return { ...utils, queryClient };
}

describe("AppBody wizard gate", () => {
  it("lets a reader open the library when instance configuration is forbidden", async () => {
    let setupRequests = 0;
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            ...testPrincipal,
            instanceAdmin: false,
            libraryRoles: { "1": "reader" },
          },
        }),
      ),
      http.get("/api/config/:key", ({ params }) => {
        if (
          params.key === "wizard_completed" ||
          params.key === "library_seeded"
        ) {
          setupRequests += 1;
        }
        return HttpResponse.json({ error: { code: 403 } }, { status: 403 });
      }),
    );

    mount(["/library"]);

    expect(await screen.findByTestId("library-root")).toBeVisible();
    expect(setupRequests).toBe(0);
  });

  it("renders loader while wizard_completed query is pending", async () => {
    server.use(
      http.get("/api/config/wizard_completed", async () => {
        await delay(50);
        return HttpResponse.json({
          data: { key: "wizard_completed", value: "true" },
        });
      }),
    );

    mount(["/"]);

    // The auth gate resolves first (it boots asynchronously via GET
    // /api/auth/me), then the wizard gate's loader shows while the delayed
    // wizard_completed query is still pending. Either way a loader is on
    // screen and neither the dashboard nor the wizard may flash through.
    await waitFor(() => {
      expect(screen.getByTestId("wizard-gate-loading")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("dashboard-root")).toBeNull();
    expect(screen.queryByTestId("setup-wizard-root")).toBeNull();

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
  });

  it("renders SetupWizard when wizard_completed returns 404", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () =>
        HttpResponse.json(
          { error: { code: 404, message: "not found" } },
          { status: 404 },
        ),
      ),
    );

    mount(["/"]);

    await waitFor(() => {
      expect(screen.getByTestId("setup-wizard-root")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("dashboard-root")).toBeNull();
  });

  it("never flashes Dashboard during pending window when query is 404", async () => {
    server.use(
      http.get("/api/config/wizard_completed", async () => {
        await delay(30);
        return HttpResponse.json(
          { error: { code: 404, message: "not found" } },
          { status: 404 },
        );
      }),
    );

    mount(["/"]);

    const start = Date.now();
    while (Date.now() - start < 60) {
      expect(screen.queryByTestId("dashboard-root")).toBeNull();
      await new Promise((r) => setTimeout(r, 5));
    }

    await waitFor(() => {
      expect(screen.getByTestId("setup-wizard-root")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("dashboard-root")).toBeNull();
  });

  it("renders Dashboard and not SetupWizard when wizard_completed is true", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () =>
        HttpResponse.json({
          data: { key: "wizard_completed", value: "true" },
        }),
      ),
    );

    mount(["/"]);

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    expect(screen.queryByTestId("setup-wizard-root")).toBeNull();
  });

  it.each(["/setup", "/setup/", "/Setup"])(
    "redirects %s to / when wizard is complete (no wizard flash)",
    async (initialPath) => {
      server.use(
        http.get("/api/config/wizard_completed", () =>
          HttpResponse.json({
            data: { key: "wizard_completed", value: "true" },
          }),
        ),
      );

      mount([initialPath]);

      // While the gate is still loading, neither subtree paints. Once the
      // query settles, the gate must go directly to the Dashboard, and the
      // wizard must never appear on the way there.
      await waitFor(() => {
        expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
      });
      expect(screen.queryByTestId("setup-wizard-root")).toBeNull();
    },
  );

  it("redirects /library to /setup when wizard is incomplete without flashing Library", async () => {
    server.use(
      http.get("/api/config/wizard_completed", () =>
        HttpResponse.json(
          { error: { code: 404, message: "not found" } },
          { status: 404 },
        ),
      ),
    );

    mount(["/library"]);

    await waitFor(() => {
      expect(screen.getByTestId("setup-wizard-root")).toBeInTheDocument();
    });
    // Library's primary heading must never render.
    expect(screen.queryByRole("heading", { name: /library/i })).toBeNull();
    expect(screen.queryByTestId("dashboard-root")).toBeNull();
  });

  it("flash-regression: post-finish cache write swaps wizard for dashboard without flashing back", async () => {
    let completedFlag = false;
    server.use(
      http.get("/api/config/wizard_completed", () => {
        if (completedFlag) {
          return HttpResponse.json({
            data: { key: "wizard_completed", value: "true" },
          });
        }
        return HttpResponse.json(
          { error: { code: 404, message: "not found" } },
          { status: 404 },
        );
      }),
    );

    const { queryClient } = mount(["/setup"]);

    await waitFor(() => {
      expect(screen.getByTestId("setup-wizard-root")).toBeInTheDocument();
    });

    // Simulate what finishMutation.onSuccess does, in order.
    completedFlag = true;
    await act(async () => {
      queryClient.setQueryData(["config", "wizard_completed"], {
        data: { key: "wizard_completed", value: "true" },
      });
      await queryClient.invalidateQueries({
        queryKey: ["config", "wizard_completed"],
      });
    });

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });
    // After landing, the wizard must not reappear.
    const reappearStart = Date.now();
    while (Date.now() - reappearStart < 150) {
      expect(screen.queryByTestId("setup-wizard-root")).toBeNull();
      await new Promise((r) => setTimeout(r, 10));
    }
  });

  it("finish-flow: URL settles at / and wizard stays unmounted after optimistic write", async () => {
    // This test exercises the full original flash bug: it mounts the real
    // AppBody at /setup with wizard_completed 404, simulates the mutation
    // cache write + invalidate sequence, and asserts that:
    //   - URL transitions reach "/" exactly once (no ping-pong)
    //   - SetupWizard is unmounted and stays unmounted
    //   - Dashboard is visible at the end
    let completedFlag = false;
    server.use(
      http.get("/api/config/wizard_completed", () => {
        if (completedFlag) {
          return HttpResponse.json({
            data: { key: "wizard_completed", value: "true" },
          });
        }
        return HttpResponse.json(
          { error: { code: 404, message: "not found" } },
          { status: 404 },
        );
      }),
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
        <MemoryRouter initialEntries={["/setup"]}>
          <AuthProvider>
            <PathRecorder />
            <AppBody />
          </AuthProvider>
        </MemoryRouter>
      </QueryClientProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId("setup-wizard-root")).toBeInTheDocument();
    });

    // Simulate finishMutation.onSuccess in its canonical order.
    completedFlag = true;
    await act(async () => {
      queryClient.setQueryData(["config", "wizard_completed"], {
        data: { key: "wizard_completed", value: "true" },
      });
      await queryClient.invalidateQueries({
        queryKey: ["config", "wizard_completed"],
      });
    });

    await waitFor(() => {
      expect(screen.getByTestId("dashboard-root")).toBeInTheDocument();
    });

    // Wizard subtree is unmounted and stays unmounted.
    const settleStart = Date.now();
    while (Date.now() - settleStart < 150) {
      expect(screen.queryByTestId("setup-wizard-root")).toBeNull();
      await new Promise((r) => setTimeout(r, 10));
    }

    // Once the gate flipped to "/", there must be no later "/setup" in the
    // path history. A single "/" arrival is enough.
    const firstRootIdx = pathHistory.findIndex((p) => p === "/");
    expect(firstRootIdx).toBeGreaterThanOrEqual(0);
    expect(pathHistory.slice(firstRootIdx + 1)).not.toContain("/setup");
  });
});
