#!/usr/bin/env node
// Hydrate, inspect, and verify the managed MCP client configs.
//
//   node scripts/mcp/configure.mjs configure   rewrite the managed configs
//   node scripts/mcp/configure.mjs list        print the planned servers
//   node scripts/mcp/configure.mjs probe       check each server's runtime
//   node scripts/mcp/configure.mjs check       exit 1 when configs drifted
//
// This command never reads .env.local and never prints or writes a secret:
// generated configs carry env-var NAMES only (see clients.mjs). Runtime
// secrets reach the harnesses through the environment (the managed ~/.bashrc
// hook installed by scripts/mcp-hydrate.sh, or host forwarding).
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

import { isMainModule } from "../lib/esm-entrypoint.mjs";
import { cliArgs } from "../lib/cli-argv.mjs";

import { clientWrites, writeClients } from "./clients.mjs";
import { plannedServers, RETIRED_SERVER_NAMES, serverById, SERVER_NAMES, VERSIONS } from "./servers.mjs";
import { spawnSync } from "node:child_process";

const PROJECT_ROOT = path.resolve(fileURLToPath(new URL("../..", import.meta.url)));

function fail(message) {
  throw new Error(message);
}

function parseArgs(argv) {
  const positional = [];
  let projectPath;
  for (let index = 0; index < argv.length; index += 1) {
    const token = argv[index];
    if (token === "--project") {
      projectPath = argv[(index += 1)];
      continue;
    }
    if (token.startsWith("--project=")) {
      projectPath = token.slice("--project=".length);
      continue;
    }
    if (token.startsWith("--")) fail(`Unknown option: ${token}`);
    positional.push(token);
  }
  return { command: positional[0] ?? "configure", projectPath };
}

function list(current) {
  for (const server of current) {
    console.log(`${server.name}\t${server.command} ${server.args.join(" ")}`);
    if ((server.envNames ?? []).length > 0) {
      console.log(`  env (by name): ${server.envNames.join(", ")}`);
    }
  }
  return 0;
}

function firstAvailable(command, args, timeoutMs = 15_000) {
  const result = spawnSync(command, args, { encoding: "utf8", timeout: timeoutMs, shell: false });
  if (result.error) return `${command}: ${result.error.message}`;
  if (result.status !== 0) return `${command} exited with status ${result.status}`;
  return undefined;
}

// Read-only, offline, and secret-free: dependency availability for exactly the
// servers the current selection needs, plus whether credential vars are
// present in the CURRENT environment (never their values).
function probe(current, env = process.env) {
  let failures = 0;
  const selected = new Set(current.map((server) => server.id ?? server.name));
  const missing = [];
  if (firstAvailable("node", ["--version"])) missing.push("node");
  if (current.some((server) => server.command === "uvx")) {
    const uvxMissing = firstAvailable("uvx", ["--version"]);
    if (uvxMissing) missing.push(`uvx (install uv ${VERSIONS.uv}: see .devcontainer/install-uv.sh)`);
  }
  if (selected.has("github")) {
    const githubMissing = firstAvailable("github-mcp-server", ["--version"]);
    if (githubMissing) missing.push("github-mcp-server (rebuild the devcontainer image)");
  }
  if (selected.has("playwright")) {
    const playwrightPackage = path.join(PROJECT_ROOT, "node_modules", "@playwright", "mcp", "package.json");
    if (!fs.existsSync(playwrightPackage)) {
      missing.push(`@playwright/mcp@${VERSIONS["@playwright/mcp"]} (npm ci, or first npx run downloads it)`);
    }
    const chromiumCache = path.join(process.env.HOME ?? "", ".cache", "ms-playwright");
    if (!fs.existsSync(chromiumCache)) {
      missing.push("chromium browser (npx playwright install chromium)");
    }
  }
  for (const message of missing) {
    failures += 1;
    console.error(`missing: ${message}`);
  }

  for (const server of current) {
    const names = server.envNames ?? [];
    const absent = names.filter((name) => !env[name]);
    if (absent.length === 0) {
      console.log(`${server.name}: credentials present (by name)`);
    } else {
      console.log(`${server.name}: env not set in this shell: ${absent.join(", ")} (add to .env.local; the managed shell hook exports it)`);
    }
  }
  return failures === 0 ? 0 : 1;
}

// The committed configs are the canonical DEFAULT plan: check always compares
// against a selector-free environment so a machine that exported opt-outs for
// list/probe (or configured a subset into its working tree) does not make the
// gate report phantom drift on untouched files.
function check({ projectPath }) {
  const current = plannedServers({});
  const plannedNames = new Set(current.map((server) => server.name));
  const removeNames = [...SERVER_NAMES, ...RETIRED_SERVER_NAMES].filter((name) => !plannedNames.has(name));
  const writes = clientWrites(current, { projectPath, removeNames });
  const drifted = writes
    .filter(([file, expected]) => !fs.existsSync(file) || fs.readFileSync(file, "utf8") !== expected)
    .map(([file]) => path.relative(projectPath, file));
  if (drifted.length > 0) {
    for (const file of drifted) console.error(`${file}: stale — run \`npm run mcp:configure\`, then restart the harness`);
    return 1;
  }
  console.log(`Managed MCP configs match the catalog (${current.length} servers).`);
  return 0;
}

export async function main(argv = cliArgs()) {
  const { command, projectPath } = parseArgs(argv);
  const root = path.resolve(projectPath ?? PROJECT_ROOT);
  if (!["configure", "list", "probe", "check"].includes(command)) {
    fail(`Unknown command: ${command} (expected configure|list|probe|check)`);
  }
  if (command === "check") return check({ projectPath: root });
  const current = plannedServers();
  const plannedNames = new Set(current.map((server) => server.name));
  const removeNames = [...SERVER_NAMES, ...RETIRED_SERVER_NAMES].filter((name) => !plannedNames.has(name));
  if (command === "list") return list(current);
  if (command === "probe") return probe(current);

  const written = writeClients(current, { projectPath: root, removeNames });
  console.log(`Configured MCP servers: ${current.map((server) => server.name).join(", ")}`);
  if (removeNames.length > 0) {
    console.log(`Removed deselected/retired servers: ${removeNames.join(", ")}`);
  }
  if (written.length > 0) {
    console.log(`Updated: ${written.map((file) => path.relative(root, file)).join(", ")}`);
  } else {
    console.log("Managed configs are already current.");
  }
  const github = SERVER_NAMES.includes("github") && current.some((server) => server.name === "github") ? serverById("github") : undefined;
  if (github) {
    const token = process.env.GITHUB_PERSONAL_ACCESS_TOKEN;
    if (!token) {
      console.error("note: GITHUB_PERSONAL_ACCESS_TOKEN is not set in this shell; the github server will start without it until .env.local exports it (managed shell hook).");
    }
  }
  return 0;
}

if (isMainModule(import.meta.url)) {
  main()
    .then((code) => {
      process.exitCode = code;
    })
    .catch((error) => {
      console.error(`mcp-configure: ${error.message}`);
      process.exitCode = 1;
    });
}
