import { existsSync, readFileSync, statSync } from "node:fs";
import { dirname, isAbsolute, join, resolve } from "node:path";

import { parseJsonc } from "./jsonc.mjs";

// Physical bundler-style resolution for the mobile export audit. The
// TypeScript 7 client API exposes no module-resolution surface, and the
// audit must follow physical files (including aliases shadowed by ambient
// declarations), so the small resolution subset the audit needs lives here.
const indexlessExtensions = [
  ".ts",
  ".tsx",
  ".d.ts",
  ".js",
  ".jsx",
  ".mjs",
  ".cjs",
];
const indexExtensions = [...indexlessExtensions, ".json"];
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
const explicitExtensionSubstitutions = new Map([
  [".js", [".ts", ".tsx", ".d.ts"]],
  [".jsx", [".tsx", ".d.ts"]],
  [".mjs", [".mts", ".d.mts"]],
  [".cjs", [".cts", ".d.cts"]],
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
  const trimmed = specifier.replace(/\/+$/u, "");
  if (trimmed.length === 0) {
    return probeModulePath(specifier.startsWith("/") ? "/" : dirname(importer));
  }
  if (trimmed.startsWith("./") || trimmed.startsWith("../")) {
    return probeModulePath(resolve(dirname(importer), trimmed));
  }
  if (isAbsolute(trimmed)) {
    return probeModulePath(resolve(trimmed));
  }
  const aliased = resolveAliasTarget(config, trimmed);
  return aliased ? probeModulePath(aliased) : undefined;
}

function resolveAliasTarget(config, specifier) {
  const { baseUrl, patterns } = config;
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
  }
  return undefined;
}

export function probeModulePath(basePath) {
  const extension = explicitExtensionOf(basePath);
  if (extension) {
    for (const candidate of [
      basePath,
      ...(explicitExtensionSubstitutions.get(extension) ?? []).map(
        (substitute) => basePath.slice(0, -extension.length) + substitute,
      ),
    ]) {
      if (isFile(candidate)) {
        return candidate;
      }
    }
    return undefined;
  }
  for (const suffix of indexlessExtensions) {
    const candidate = basePath + suffix;
    if (isFile(candidate)) {
      return candidate;
    }
  }
  if (isDirectory(basePath)) {
    for (const suffix of indexExtensions) {
      const candidate = join(basePath, `index${suffix}`);
      if (isFile(candidate)) {
        return candidate;
      }
    }
  }
  return undefined;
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
  for (const entry of extendsPaths) {
    if (typeof entry !== "string") {
      continue;
    }
    if (!isAbsolute(entry) && !entry.startsWith(".")) {
      continue;
    }
    inherited = loadResolutionConfig(resolve(dirname(normalized), entry), seen);
    break;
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

function sortPathPatterns(entries) {
  return entries
    .map((entry, order) => {
      const star = entry[0].indexOf("*");
      return {
        entry,
        order,
        prefixLength: star === -1 ? entry[0].length : star,
      };
    })
    .sort((a, b) =>
      a.prefixLength === b.prefixLength
        ? a.order - b.order
        : b.prefixLength - a.prefixLength,
    )
    .map(({ entry }) => entry);
}
