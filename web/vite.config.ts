import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import path from "path";

const usePolling = ["1", "true", "yes"].includes((process.env.LIT_LEDGER_VITE_USE_POLLING ?? "").toLowerCase());
const watcherInterval = Number(process.env.LIT_LEDGER_VITE_POLL_INTERVAL_MS ?? "250");
const pollingInterval = Number.isFinite(watcherInterval) && watcherInterval > 0 ? watcherInterval : 250;

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
  },
  server: {
    proxy: {
      "/api": `http://localhost:${process.env.LIT_LEDGER_API_PORT ?? "8080"}`,
    },
    watch: usePolling
      ? {
        usePolling: true,
        interval: pollingInterval,
      }
      : undefined,
  },
});
