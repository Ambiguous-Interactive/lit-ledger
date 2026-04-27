import { defineConfig, devices } from "@playwright/test";

// -----------------------------------------------------------------------------
// Playwright configuration
// -----------------------------------------------------------------------------
//
// NOTE: For now this suite runs against `vite preview` with NO backend. The
// preview server listens on its own port (4173 by default — overridable via
// LIT_LEDGER_PREVIEW_PORT). This deliberately does NOT collide with the Echo backend
// which defaults to :8080 (see `internal/config/config.go`).
//
// A future workstream will add backend mocking / a test-only server mode so
// these e2e tests can make real API calls. Until then, treat this as a harness
// for pure-frontend smoke checks — any spec that needs API data should either
// stub at the network layer or be skipped.
//
// Browser install: only chromium is installed with `--with-deps` in CI to keep
// the footprint small. Add firefox/webkit below when real e2e specs need
// multi-browser coverage; install locally via
//
//   npx playwright install firefox webkit
//
// -----------------------------------------------------------------------------

const PREVIEW_PORT = Number(process.env.LIT_LEDGER_PREVIEW_PORT ?? "4173");

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  workers: process.env.CI ? 1 : undefined,
  reporter: process.env.CI ? [["github"], ["list"]] : "list",

  use: {
    baseURL: `http://localhost:${PREVIEW_PORT}`,
    trace: "on-first-retry",
    screenshot: "only-on-failure",
  },

  projects: [
    // add firefox/webkit when real e2e specs need multi-browser coverage;
    // install via `npx playwright install firefox webkit`
    { name: "chromium", use: { ...devices["Desktop Chrome"] } },
  ],

  webServer: {
    // `vite preview` serves the built `dist/` — the backend is NOT started,
    // so specs that need real API data should mock at the network layer or
    // be skipped until the backend-test-mode workstream lands.
    command: `npm run preview -- --port ${PREVIEW_PORT} --strictPort`,
    url: `http://localhost:${PREVIEW_PORT}`,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
  },
});
