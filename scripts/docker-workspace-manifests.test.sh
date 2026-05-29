#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
readonly SCRIPT_DIR REPO_ROOT

CONTRACT_REPO_ROOT="$REPO_ROOT" node <<'NODE'
const fs = require("fs");
const path = require("path");

const repoRoot = process.env.CONTRACT_REPO_ROOT;
const dockerfilePath = path.join(repoRoot, "docker", "Dockerfile");

function readJSON(relativePath) {
  return JSON.parse(fs.readFileSync(path.join(repoRoot, relativePath), "utf8"));
}

function normalizePath(value) {
  let normalized = value.trim();
  normalized = normalized.replace(/^["']|["']$/g, "");
  normalized = normalized.replace(/^\.\/+/, "");
  return normalized.replace(/\\/g, "/").replace(/\/+/g, "/");
}

function normalizeContainerPath(value) {
  const normalized = normalizePath(value);
  if (normalized === "." || normalized === "") {
    return "";
  }
  if (normalized === "/app") {
    return "";
  }
  if (normalized.startsWith("/app/")) {
    return normalized.slice("/app/".length);
  }
  return normalized.replace(/^\/+/, "/");
}

function joinContainerPath(parent, child) {
  return normalizeContainerPath(parent ? `${parent}/${child}` : child);
}

function workspacePatterns(rootPackage) {
  if (Array.isArray(rootPackage.workspaces)) {
    return rootPackage.workspaces;
  }
  if (rootPackage.workspaces && Array.isArray(rootPackage.workspaces.packages)) {
    return rootPackage.workspaces.packages;
  }
  return [];
}

function expandWorkspacePattern(pattern) {
  const cleanPattern = normalizePath(pattern);
  if (!cleanPattern.endsWith("/*")) {
    return fs.existsSync(path.join(repoRoot, cleanPattern, "package.json"))
      ? [cleanPattern]
      : [];
  }

  const parent = cleanPattern.slice(0, -2);
  const absoluteParent = path.join(repoRoot, parent);
  if (!fs.existsSync(absoluteParent)) {
    return [];
  }

  return fs
    .readdirSync(absoluteParent, { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => `${parent}/${entry.name}`)
    .filter((workspaceDir) =>
      fs.existsSync(path.join(repoRoot, workspaceDir, "package.json")),
    );
}

function splitDockerTokens(input) {
  const tokens = [];
  let token = "";
  let quote = "";

  for (let i = 0; i < input.length; i += 1) {
    const char = input[i];
    if (quote) {
      if (char === quote) {
        quote = "";
      } else {
        token += char;
      }
      continue;
    }
    if (char === '"' || char === "'") {
      quote = char;
      continue;
    }
    if (/\s/.test(char)) {
      if (token) {
        tokens.push(token);
        token = "";
      }
      continue;
    }
    token += char;
  }
  if (token) {
    tokens.push(token);
  }
  return tokens;
}

function logicalDockerLines(dockerfileText) {
  const lines = [];
  let current = "";

  for (const rawLine of dockerfileText.split(/\r?\n/)) {
    const trimmed = rawLine.trim();
    if (!current && (!trimmed || trimmed.startsWith("#"))) {
      continue;
    }
    const continued = trimmed.endsWith("\\");
    current += ` ${continued ? trimmed.slice(0, -1).trimEnd() : trimmed}`;
    if (!continued) {
      lines.push(current.trim());
      current = "";
    }
  }
  if (current.trim()) {
    lines.push(current.trim());
  }
  return lines;
}

function copiedManifestMappingsBeforeNpmCI(dockerfileText) {
  const copied = new Map();
  const lines = logicalDockerLines(dockerfileText);
  const npmCiIndex = lines.findIndex((line) => /^RUN\s+npm\s+ci(\s|$)/i.test(line));
  if (npmCiIndex === -1) {
    throw new Error("docker/Dockerfile does not contain RUN npm ci");
  }

  for (const line of lines.slice(0, npmCiIndex)) {
    const copyMatch = line.match(/^COPY\s+(.*)$/i);
    if (!copyMatch) {
      continue;
    }

    let args = copyMatch[1].trim();
    while (args.startsWith("--")) {
      const tokens = splitDockerTokens(args);
      tokens.shift();
      args = tokens.join(" ");
    }

    let sources = [];
    let destination = "";
    if (args.startsWith("[")) {
      const parsed = JSON.parse(args);
      sources = parsed.slice(0, -1);
      destination = parsed[parsed.length - 1] ?? "";
    } else {
      const tokens = splitDockerTokens(args);
      sources = tokens.slice(0, -1);
      destination = tokens[tokens.length - 1] ?? "";
    }

    const destinationIsDirectory =
      sources.length > 1 || /[\\/]$/.test(destination) || destination === "." || destination === "./";
    const normalizedDestination = normalizeContainerPath(destination);

    for (const source of sources) {
      const normalizedSource = normalizePath(source);
      const effectiveDestination = destinationIsDirectory
        ? joinContainerPath(normalizedDestination, path.posix.basename(normalizedSource))
        : normalizedDestination;
      const sourcesForDestination = copied.get(effectiveDestination) ?? new Set();
      sourcesForDestination.add(normalizedSource);
      copied.set(effectiveDestination, sourcesForDestination);
    }
  }
  return copied;
}

function missingManifests(dockerfileText, requiredManifests) {
  const copied = copiedManifestMappingsBeforeNpmCI(dockerfileText);
  return requiredManifests.filter(
    (manifest) => !(copied.get(manifest) ?? new Set()).has(manifest),
  );
}

function assertSelfTest(name, dockerfileText, requiredManifests, expectedMissing) {
  const actualMissing = missingManifests(dockerfileText, requiredManifests).sort();
  const wantMissing = [...expectedMissing].sort();
  if (JSON.stringify(actualMissing) !== JSON.stringify(wantMissing)) {
    console.error(`FAIL: ${name}`);
    console.error(`  got missing:  ${actualMissing.join(", ") || "(none)"}`);
    console.error(`  want missing: ${wantMissing.join(", ") || "(none)"}`);
    process.exit(1);
  }
}

const selfTestRequired = [
  "package.json",
  "package-lock.json",
  "apps/mobile/package.json",
];
assertSelfTest(
  "manifest contract accepts correct destination copies",
  `
    FROM node:22-alpine AS frontend-builder
    WORKDIR /app
    COPY package.json package-lock.json ./
    COPY apps/mobile/package.json ./apps/mobile/package.json
    RUN npm ci
  `,
  selfTestRequired,
  [],
);
assertSelfTest(
  "manifest contract rejects missing workspace manifests",
  `
    FROM node:22-alpine AS frontend-builder
    WORKDIR /app
    COPY package.json package-lock.json ./
    RUN npm ci
  `,
  selfTestRequired,
  ["apps/mobile/package.json"],
);
assertSelfTest(
  "manifest contract rejects workspace manifests copied to the wrong destination",
  `
    FROM node:22-alpine AS frontend-builder
    WORKDIR /app
    COPY package.json package-lock.json ./
    COPY apps/mobile/package.json ./wrong/package.json
    RUN npm ci
  `,
  selfTestRequired,
  ["apps/mobile/package.json"],
);

const rootPackage = readJSON("package.json");
const packageLock = readJSON("package-lock.json");
const workspaceDirs = new Set();

for (const pattern of workspacePatterns(rootPackage)) {
  for (const workspaceDir of expandWorkspacePattern(pattern)) {
    workspaceDirs.add(workspaceDir);
  }
}

for (const packagePath of Object.keys(packageLock.packages || {})) {
  const normalized = normalizePath(packagePath);
  if (
    normalized &&
    !normalized.split("/").includes("node_modules") &&
    fs.existsSync(path.join(repoRoot, normalized, "package.json"))
  ) {
    workspaceDirs.add(normalized);
  }
}

const requiredManifests = [
  "package.json",
  "package-lock.json",
  ...[...workspaceDirs].sort().map((workspaceDir) => `${workspaceDir}/package.json`),
];
const missing = missingManifests(fs.readFileSync(dockerfilePath, "utf8"), requiredManifests);

if (missing.length > 0) {
  console.error(
    "FAIL: docker/Dockerfile must COPY every npm workspace manifest to its workspace path before RUN npm ci",
  );
  for (const manifest of missing) {
    console.error(`  missing or wrong destination: ${manifest}`);
  }
  process.exit(1);
}

console.log(
  `PASS: docker/Dockerfile copies ${requiredManifests.length} npm workspace manifests before RUN npm ci`,
);
NODE
