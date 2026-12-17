import { createRequire } from "node:module";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "vitest";

const require = createRequire(import.meta.url);
const config = require("./metro.config.js");
const workspaceRoot = fileURLToPath(new URL("../../", import.meta.url));

test("Expo exports the two native mobile targets", () => {
  const { expo } = require("./app.json");
  expect(new Set(expo.platforms)).toEqual(new Set(["android", "ios"]));
});

test("Metro limits its watch to workspace inputs", () => {
  const watchFolders = config.watchFolders.map((folder) => resolve(folder));
  expect(watchFolders).not.toContain(resolve(workspaceRoot));
  expect(watchFolders).toEqual(
    expect.arrayContaining(
      ["node_modules", "packages/api-client", "packages/domain"].map((folder) =>
        resolve(workspaceRoot, folder),
      ),
    ),
  );
});
