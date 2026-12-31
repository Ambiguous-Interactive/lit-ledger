import { existsSync, readFileSync, statSync } from "node:fs";
import { dirname, isAbsolute, join, resolve } from "node:path";

import { parseJsonc } from "./jsonc.mjs";

// Physical bundler-style resolution for the mobile export audit. The
// TypeScript 7 client API exposes no module-resolution surface, and the
// audit must follow physical files (including aliases shadowed by ambient
// declarations), so the resolution subset the audit needs lives here. The
// probing orders mirror TypeScript 6's resolveModuleName behavior, which
// was verified empirically per case before this port (pairwise fixtures
// recorded in the audit's test suite).
const probedExtensions = [".ts", ".tsx", ".d.ts", ".js", ".jsx"];
const explicitExtensionSuffixes = [
  ".d.mts",
  ".d.cts",
  ".d.ts",
  ".mts",
  ".cts",
  ".ts",
  ".tsx",
  ".mjs",
  ".cjs",
  ".js",
  ".jsx",
  ".json",
];
// An explicit extension searches its TypeScript substitutions before its
// own literal file, exactly as TypeScript 6 does (an explicit "./api.js"
// resolves an existing api.ts over api.js).
const explicitExtensionSearch = new Map([
  [".js", [".ts", ".tsx", ".d.ts", ".js", ".jsx"]],
  [".jsx", [".ts", ".tsx", ".d.ts", ".jsx"]],
  [".mjs", [".mts", ".d.mts", ".mjs"]],
  [".cjs", [".cts", ".d.cts", ".cjs"]],
]);

export function createAuditedModuleResolver(repoRoot) {
  const absoluteRepoRoot = resolve(repoRoot);
  const config = loadResolutionConfig(
    join(absoluteRepoRoot, "apps/mobile/tsconfig.json"),
    new Set(),
  );
  return (importer, specifier) =>
    resolveAuditedImport(config, importer, specifier);
}

function resolveAuditedImport(config, importer, specifier) {
  if (typeof specifier !== "string" || specifier.length === 0) {
    return undefined;
  }
  // A trailing slash (and ".", "..", "./", "../") names a directory directly:
  // TypeScript skips file probing and resolves the directory's index.
  if (specifier === "." || specifier === ".." || specifier.endsWith("/")) {
    return probeDirectory(resolve(dirname(importer), specifier));
  }
  const trimmed = specifier.replace(/\/+$/u, "");
  if (trimmed.startsWith("./") || trimmed.startsWith("../")) {
    return probeModulePath(resolve(dirname(importer), trimmed));
  }
  if (isAbsolute(trimmed)) {
    return probeModulePath(resolve(trimmed));
  }
  const aliased = resolveAliasTarget(config, trimmed);
  return aliased ? probeModulePath(aliased) : undefined;
}

function probeDirectory(directory) {
  if (!directory || !isDirectory(directory)) {
    return undefined;
  }
  for (const suffix of probedExtensions) {
    const candidate = join(directory, `index${suffix}`);
    if (isFile(candidate)) {
      return candidate;
    }
  }
  return undefined;
}

function resolveAliasTarget(config, specifier) {
  const { baseUrl, patterns } = config;
  // TypeScript checks exact alias keys before wildcard keys and selects the
  // single best-matching pattern: the first match in that order probes its
  // candidates, and a miss does NOT fall through to broader patterns.
  for (const { pattern, prefix, suffix, candidates } of patterns) {
    let remainder;
    if (suffix === undefined) {
      if (specifier !== pattern) {
        continue;
      }
    } else {
      if (
        !specifier.startsWith(prefix) ||
        !specifier.endsWith(suffix) ||
        specifier.length < prefix.length + suffix.length
      ) {
        continue;
      }
      remainder = specifier.slice(
        prefix.length,
        specifier.length - suffix.length,
      );
    }
    const baseDir = baseUrl
      ? resolve(baseUrl.dir, baseUrl.value)
      : config.pathsDir;
    for (const candidate of candidates) {
      const substituted =
        remainder === undefined || !candidate.includes("*")
          ? candidate
          : candidate.replaceAll("*", remainder);
      const hit = probeModulePath(resolve(baseDir, substituted));
      if (hit) {
        return hit;
      }
    }
    return undefined;
  }
  return undefined;
}

export function probeModulePath(basePath) {
  const extension = explicitExtensionOf(basePath);
  if (extension) {
    for (const suffix of explicitExtensionSearch.get(extension) ?? [
      extension,
    ]) {
      const candidate = basePath.slice(0, -extension.length) + suffix;
      if (isFile(candidate)) {
        return candidate;
      }
    }
    return undefined;
  }
  for (const suffix of probedExtensions) {
    const candidate = basePath + suffix;
    if (isFile(candidate)) {
      return candidate;
    }
  }
  return probeDirectory(basePath);
}

function explicitExtensionOf(path) {
  for (const suffix of explicitExtensionSuffixes) {
    if (path.endsWith(suffix)) {
      return suffix;
    }
  }
  return undefined;
}

function isFile(path) {
  try {
    return statSync(path).isFile();
  } catch {
    return false;
  }
}

function isDirectory(path) {
  try {
    return statSync(path).isDirectory();
  } catch {
    return false;
  }
}

function loadResolutionConfig(configPath, seen) {
  const normalized = resolve(configPath);
  const empty = { baseUrl: undefined, pathsDir: normalized, patterns: [] };
  if (seen.has(normalized) || !existsSync(normalized)) {
    return empty;
  }
  seen.add(normalized);
  let parsed;
  try {
    parsed = parseJsonc(readFileSync(normalized, "utf8"));
  } catch {
    return empty;
  }
  if (!parsed || typeof parsed !== "object") {
    return empty;
  }
  let inherited = empty;
  const extendsValue = parsed.extends;
  const extendsPaths = Array.isArray(extendsValue)
    ? extendsValue
    : typeof extendsValue === "string"
      ? [extendsValue]
      : [];
  // Later extends entries override earlier ones, and each entry keeps the
  // declaring directory of the options it contributed.
  for (const entry of extendsPaths) {
    if (typeof entry !== "string") {
      continue;
    }
    if (!isAbsolute(entry) && !entry.startsWith(".")) {
      continue;
    }
    const entryPath = resolve(dirname(normalized), entry);
    // TypeScript reads the raw extends path when it is a file and otherwise
    // retries with .json (a directory at the raw path does not count).
    inherited = loadResolutionConfig(
      isFile(entryPath) ? entryPath : `${entryPath}.json`,
      seen,
    );
  }
  const options =
    parsed.compilerOptions && typeof parsed.compilerOptions === "object"
      ? parsed.compilerOptions
      : {};
  const configDir = dirname(normalized);
  const baseUrl =
    typeof options.baseUrl === "string"
      ? { value: options.baseUrl, dir: configDir }
      : inherited.baseUrl;
  const hasPaths =
    options.paths !== undefined &&
    typeof options.paths === "object" &&
    !Array.isArray(options.paths);
  const patterns = hasPaths
    ? sortPathPatterns(Object.entries(options.paths)).map(
        ([pattern, candidates]) => {
          const star = pattern.indexOf("*");
          return {
            pattern,
            prefix: star === -1 ? pattern : pattern.slice(0, star),
            suffix: star === -1 ? undefined : pattern.slice(star + 1),
            candidates: Array.isArray(candidates)
              ? candidates.filter((candidate) => typeof candidate === "string")
              : [],
          };
        },
      )
    : inherited.patterns;
  return {
    baseUrl,
    pathsDir: hasPaths ? configDir : inherited.pathsDir,
    patterns,
  };
}

// Exact keys sort before wildcard keys; wildcards sort by descending literal
// prefix length with declaration order breaking ties. TypeScript consults
// the first matching pattern only.
function sortPathPatterns(entries) {
  return entries
    .map((entry, order) => {
      const star = entry[0].indexOf("*");
      return {
        entry,
        order,
        wildcard: star !== -1,
        prefixLength: star === -1 ? entry[0].length : star,
      };
    })
    .sort((a, b) => {
      if (a.wildcard !== b.wildcard) {
        return a.wildcard ? 1 : -1;
      }
      if (a.prefixLength !== b.prefixLength) {
        return b.prefixLength - a.prefixLength;
      }
      return a.order - b.order;
    })
    .map(({ entry }) => entry);
}
