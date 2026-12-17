import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";

// Replace JobsPanel with a controllable throw-on-render stub so we can
// drive the ErrorBoundary integration without manufacturing a malformed
// API payload (every realistic payload survives the JSON pipe just fine).
vi.mock("@/components/JobsPanel", () => ({
  __esModule: true,
  default: function MockJobsPanel() {
    const flag = (globalThis as { __JOBS_PANEL_THROWS__?: boolean })
      .__JOBS_PANEL_THROWS__;
    if (flag) throw new Error("synthetic SSE-frame parse error");
    return <div data-testid="mock-jobs-panel">mocked jobs</div>;
  },
}));

// Activity must be imported AFTER vi.mock so the hoisted mock takes effect.
import Activity from "@/pages/Activity";

describe("Activity ErrorBoundary integration", () => {
  beforeEach(() => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    (globalThis as { __JOBS_PANEL_THROWS__?: boolean }).__JOBS_PANEL_THROWS__ =
      false;
  });
  afterEach(() => {
    vi.restoreAllMocks();
    (globalThis as { __JOBS_PANEL_THROWS__?: boolean }).__JOBS_PANEL_THROWS__ =
      false;
  });

  it("surfaces a recoverable error UI when the JobsPanel throws on render", async () => {
    (globalThis as { __JOBS_PANEL_THROWS__?: boolean }).__JOBS_PANEL_THROWS__ =
      true;
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<Activity />);
    await waitFor(() => {
      expect(
        screen.getByText(/synthetic SSE-frame parse error/i),
      ).toBeInTheDocument();
    });
    expect(
      screen.getByRole("button", { name: /retry/i }),
    ).toBeInTheDocument();
  });

  it("Retry remounts the boundary and re-renders children when the cause is gone", async () => {
    (globalThis as { __JOBS_PANEL_THROWS__?: boolean }).__JOBS_PANEL_THROWS__ =
      true;
    server.use(
      http.get("/api/activity", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 20, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<Activity />);
    await waitFor(() => {
      expect(
        screen.getByText(/synthetic SSE-frame parse error/i),
      ).toBeInTheDocument();
    });
    (globalThis as { __JOBS_PANEL_THROWS__?: boolean }).__JOBS_PANEL_THROWS__ =
      false;
    await userEvent.click(screen.getByRole("button", { name: /retry/i }));
    await waitFor(() => {
      expect(screen.getByTestId("mock-jobs-panel")).toBeInTheDocument();
    });
  });
});
