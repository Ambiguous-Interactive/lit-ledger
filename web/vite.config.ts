import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "node:path";

const usePolling = ["1", "true", "yes"].includes((process.env.LIT_LEDGER_VITE_USE_POLLING ?? "").toLowerCase());
const watcherInterval = Number(process.env.LIT_LEDGER_VITE_POLL_INTERVAL_MS ?? "250");
const pollingInterval = Number.isFinite(watcherInterval) && watcherInterval > 0 ? watcherInterval : 250;

const backendURL = `http://localhost:${process.env.LIT_LEDGER_API_PORT ?? "8080"}`;

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      "@": path.resolve(import.meta.dirname, "./src"),
    },
  },
  build: {
    outDir: "dist",
    // Deliberately false: a tracked `dist/.gitkeep` is what lets
    // `//go:embed all:web/dist` compile on a fresh clone (see frontend.go), and
    // emptying the directory would delete it on every build. The build script
    // clears `dist/assets` instead, so hashed bundles still cannot accumulate —
    // and it does so only AFTER `tsc -b` passes, so a failing typecheck leaves
    // the previous build servable rather than stranding index.html against
    // deleted bundles.
    emptyOutDir: false,
  },
  server: {
    proxy: {
      "/api": backendURL,
      "/opds": backendURL,
    },
    watch: usePolling
      ? {
        usePolling: true,
        interval: pollingInterval,
      }
      : undefined,
  },
});
