import { defineConfig, devices } from "@playwright/test";

// -----------------------------------------------------------------------------
// Playwright configuration
// -----------------------------------------------------------------------------
//
// The shared preview serves fixture-backed journeys on its own port. The
// weekly persistence test starts a dedicated Go server on an ephemeral port
// with an isolated SQLite database and the embedded frontend.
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
  // e2e/compose needs a live server and OIDC issuer; it has its own config.
  testIgnore: ["compose/**"],
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  workers: process.env.CI ? 1 : undefined,
  reporter: process.env.CI ? [["github"], ["list"]] : "list",

  use: {
    baseURL: `http://localhost:${PREVIEW_PORT}`,
    trace:
      process.env.WEEKLY_BROWSER_REVIEW === "1"
        ? "retain-on-failure"
        : "on-first-retry",
    screenshot: "only-on-failure",
  },

  projects: [
    // add firefox/webkit when real e2e specs need multi-browser coverage;
    // install via `npx playwright install firefox webkit`
    { name: "chromium", use: { ...devices["Desktop Chrome"] } },
  ],

  webServer: {
    command: `npm run preview -- --port ${PREVIEW_PORT} --strictPort`,
    url: `http://localhost:${PREVIEW_PORT}`,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
  },
});
