import { defineConfig, devices } from "@playwright/test";

// -----------------------------------------------------------------------------
// Playwright configuration for the compose sign-in stack
// -----------------------------------------------------------------------------
//
// Runs e2e/compose against a server and test OIDC issuer that are already up:
//
//   docker compose -f docker/docker-compose.oidc-test.yml up --build --wait
//   npm exec --workspace web -- playwright test -c playwright.compose.config.ts
//
// The spec bootstraps the first admin, which a server allows once, so each
// run needs a fresh stack (`docker compose ... down` first). For the same
// reason there are no retries.
// -----------------------------------------------------------------------------

export default defineConfig({
  testDir: "./e2e/compose",
  forbidOnly: !!process.env.CI,
  retries: 0,
  workers: 1,
  reporter: process.env.CI ? [["github"], ["list"]] : "list",
  outputDir: "test-results/compose",

  use: {
    baseURL: process.env.LIT_LEDGER_E2E_SERVER_URL ?? "http://localhost:8080",
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },

  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
