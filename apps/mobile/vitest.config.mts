import { defineConfig } from "vitest/config";

// Metro bundles one React: the app's own copy in apps/mobile/node_modules.
// In Node, hoisted libraries such as @tanstack/react-query would resolve the
// workspace root's React instead, so tests resolve it the way Metro does.
export default defineConfig({
  resolve: { dedupe: ["react", "react-dom"] },
  test: {
    server: { deps: { inline: ["@tanstack/react-query"] } },
    setupFiles: ["./vitest.setup.ts"],
  },
});
