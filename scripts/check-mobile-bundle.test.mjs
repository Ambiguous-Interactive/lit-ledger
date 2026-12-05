#!/usr/bin/env node
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import test from "node:test";

import { checkMobileExport } from "./check-mobile-bundle.mjs";

const appReact = "/apps/mobile/node_modules/react/cjs/react.production.js";
const rootReact = "/node_modules/react/cjs/react.production.js";
const bundle = "_expo/static/js/android/index-0123.hbc";

const cases = [
  {
    name: "one React copy passes",
    sources: [appReact, "/apps/mobile/app/index.tsx"],
    problems: [],
  },
  {
    name: "a second React copy fails and names both",
    sources: [appReact, rootReact],
    problems: [
      `android bundle holds 2 copies of React; expected 1:\n  ${appReact}\n  ${rootReact}`,
    ],
  },
  {
    name: "a bundle without React's production build fails",
    sources: ["/apps/mobile/node_modules/react/cjs/react.development.js"],
    problems: ["android bundle holds 0 copies of React; expected 1"],
  },
  {
    name: "a path that only ends like React's is not React",
    sources: [appReact, "/node_modules/not-react/cjs/react.production.js"],
    problems: [],
  },
];

for (const { name, sources, problems } of cases) {
  test(name, () => {
    withExport(
      {
        "metadata.json": metadata({ android: bundle }),
        [`${bundle}.map`]: sourceMap(sources),
      },
      (exportDir) => assert.deepEqual(checkMobileExport(exportDir), problems),
    );
  });
}

test("a bundle without a source map fails", () => {
  withExport({ "metadata.json": metadata({ android: bundle }) }, (exportDir) =>
    assert.deepEqual(checkMobileExport(exportDir), [
      `android bundle has no source map at ${bundle}.map; export with --source-maps`,
    ]),
  );
});

test("an export without an Android bundle fails", () => {
  withExport({ "metadata.json": metadata({}) }, (exportDir) =>
    assert.deepEqual(checkMobileExport(exportDir), [
      "export metadata lists no android bundle",
    ]),
  );
});

test("every exported platform is checked", () => {
  const iosBundle = "_expo/static/js/ios/index-4567.hbc";
  withExport(
    {
      "metadata.json": metadata({ android: bundle, ios: iosBundle }),
      [`${bundle}.map`]: sourceMap([appReact]),
      [`${iosBundle}.map`]: sourceMap([appReact, rootReact]),
    },
    (exportDir) =>
      assert.deepEqual(checkMobileExport(exportDir), [
        `ios bundle holds 2 copies of React; expected 1:\n  ${appReact}\n  ${rootReact}`,
      ]),
  );
});

function metadata(bundles) {
  const fileMetadata = Object.fromEntries(
    Object.entries(bundles).map(([platform, path]) => [
      platform,
      { bundle: path, assets: [] },
    ]),
  );
  return JSON.stringify({ version: 0, bundler: "metro", fileMetadata });
}

function sourceMap(sources) {
  return JSON.stringify({ version: 3, sources, mappings: "" });
}

function withExport(files, check) {
  const exportDir = mkdtempSync(join(tmpdir(), "mobile-bundle-"));
  try {
    for (const [path, contents] of Object.entries(files)) {
      const file = join(exportDir, path);
      mkdirSync(dirname(file), { recursive: true });
      writeFileSync(file, contents);
    }
    check(exportDir);
  } finally {
    rmSync(exportDir, { recursive: true, force: true });
  }
}
