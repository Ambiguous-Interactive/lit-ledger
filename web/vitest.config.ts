import { defineConfig, mergeConfig } from "vitest/config";
import viteConfig from "./vite.config.ts";

// Vitest configuration for the `web` package. We merge with the main Vite
// config so plugins + aliases stay in one place. Coverage thresholds below
// are a **ratchet floor** — raise them as substantive tests land; the initial
// 30 smoke tests only cover ~27% of lines, so they're set just under that to
// prevent CI flapping while still blocking regressions. Use the informational
// `test:coverage:report` script to see coverage without gating.
export default mergeConfig(
  viteConfig,
  defineConfig({
    test: {
      globals: true,
      environment: "jsdom",
      // Keep devcontainer/CI runs bounded: a smaller worker pool avoids
      // starving slower React/jsdom tests, while 15s covers source-scanning
      // contracts without hiding genuine hangs.
      testTimeout: 15_000,
      hookTimeout: 15_000,
      maxWorkers: 4,
      setupFiles: ["./src/test/web-stream-polyfill.ts", "./src/test/setup.ts"],
      // Include both the React component suite under src/ AND the
      // custom ESLint rule-tester suite under eslint-rules/__tests__.
      // The rule-tester tests are JS (no JSX, no TS) but vitest's
      // default glob doesn't see them unless we opt in; this is the
      // H8 fix wiring them into `npx vitest run`.
      include: [
        "src/**/*.{test,spec}.{ts,tsx}",
        "eslint-rules/__tests__/**/*.test.js",
      ],
      exclude: ["dist/**", "node_modules/**", "src/test/**", "e2e/**"],
      // Keep CSS processing off for speed; source-level CSS contracts read
      // files directly when they need to assert static token definitions.
      css: false,
      typecheck: {
        tsconfig: "./tsconfig.test.json",
      },
      coverage: {
        provider: "v8",
        reporter: ["text", "html", "json-summary", "json"],
        include: ["src/**/*.{ts,tsx}"],
        exclude: [
          "src/**/*.d.ts",
          "src/**/*.{test,spec}.{ts,tsx}",
          "src/test/**",
          "src/main.tsx",
          "src/vite-env.d.ts",
          "src/assets/**",
        ],
        thresholds: {
          lines: 27,
          functions: 16,
          branches: 18,
          statements: 25,
        },
      },
    },
  }),
);
