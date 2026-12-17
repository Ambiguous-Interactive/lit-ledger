#!/usr/bin/env node
// Bundles the mobile app with Metro, as a release build does, and fails unless
// each bundle holds one copy of React. Vitest dedupes React on its own, so a
// second copy in the shipped bundle would otherwise go unnoticed.
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";

import { isMainModule } from "./lib/esm-entrypoint.mjs";

const mobile = new URL("../apps/mobile/", import.meta.url);
const reactProductionBuild =
  /(^|\/)node_modules\/react\/cjs\/react\.production\.js$/;

export function checkMobileExport(exportDir, platforms = ["android"]) {
  const metadata = JSON.parse(
    readFileSync(join(exportDir, "metadata.json"), "utf8"),
  );
  const problems = platforms
    .filter((platform) => !metadata.fileMetadata?.[platform]?.bundle)
    .map((platform) => `export metadata lists no ${platform} bundle`);

  for (const [platform, { bundle }] of Object.entries(
    metadata.fileMetadata ?? {},
  )) {
    const mapPath = `${bundle}.map`;
    if (!existsSync(join(exportDir, mapPath))) {
      problems.push(
        `${platform} bundle has no source map at ${mapPath}; export with --source-maps`,
      );
      continue;
    }
    const { sources } = JSON.parse(
      readFileSync(join(exportDir, mapPath), "utf8"),
    );
    const copies = sources.filter((source) =>
      reactProductionBuild.test(source),
    );
    if (copies.length !== 1) {
      problems.push(
        [
          `${platform} bundle holds ${copies.length} copies of React; expected 1${copies.length ? ":" : ""}`,
          ...copies.map((copy) => `  ${copy}`),
        ].join("\n"),
      );
    }
  }
  return problems;
}

function exportAndroidBundle(outputDir) {
  const requireFromMobile = createRequire(new URL("package.json", mobile));
  const manifestPath = requireFromMobile.resolve("expo/package.json");
  const { bin } = JSON.parse(readFileSync(manifestPath, "utf8"));
  const cli = resolve(dirname(manifestPath), bin.expo);
  const result = spawnSync(
    process.execPath,
    [
      cli,
      "export",
      "--platform",
      "android",
      "--output-dir",
      outputDir,
      "--source-maps",
    ],
    {
      cwd: mobile,
      stdio: "inherit",
      timeout: 600_000,
      env: { ...process.env, CI: "1" },
    },
  );
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error(`expo export exited with status ${result.status}`);
  }
}

if (isMainModule(import.meta.url)) {
  const outputDir = mkdtempSync(join(tmpdir(), "lit-ledger-mobile-export-"));
  try {
    exportAndroidBundle(outputDir);
    const problems = checkMobileExport(outputDir);
    for (const problem of problems) console.error(problem);
    if (problems.length === 0) {
      console.log("Mobile bundle check passed: one copy of React.");
    }
    process.exitCode = problems.length === 0 ? 0 : 1;
  } catch (error) {
    console.error(`Could not check the mobile bundle: ${error.message}`);
    process.exitCode = 2;
  } finally {
    rmSync(outputDir, { recursive: true, force: true });
  }
}
