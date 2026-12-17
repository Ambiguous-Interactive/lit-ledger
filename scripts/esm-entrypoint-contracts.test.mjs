#!/usr/bin/env node
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath, pathToFileURL } from "node:url";

import { isMainModule } from "./lib/esm-entrypoint.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

test("isMainModule handles absolute, relative, and missing argv entrypoints", () => {
  const modulePath = resolve(repoRoot, "scripts/generate-api-client.mjs");
  const moduleUrl = pathToFileURL(modulePath).href;
  const previousCwd = process.cwd();
  process.chdir(repoRoot);
  try {
    assert.equal(isMainModule(moduleUrl, ["node", modulePath]), true);
    assert.equal(
      isMainModule(moduleUrl, ["node", relative(repoRoot, modulePath)]),
      true,
    );
    assert.equal(
      isMainModule(moduleUrl, ["node", "scripts/check-ci-workflow-guards.mjs"]),
      false,
    );
    assert.equal(isMainModule(moduleUrl, ["node"]), false);
  } finally {
    process.chdir(previousCwd);
  }
});

test("isMainModule handles symlinked entrypoint paths", (t) => {
  const dir = mkdtempSync(join(tmpdir(), "esm-entrypoint-"));
  try {
    const realPath = join(dir, "real.mjs");
    const linkPath = join(dir, "link.mjs");
    writeFileSync(realPath, "export {};\n", "utf8");
    try {
      symlinkSync(realPath, linkPath, "file");
    } catch (err) {
      if (err?.code === "EPERM" || err?.code === "ENOTSUP") {
        t.skip(`symlink creation is unavailable: ${err.code}`);
        return;
      }
      throw err;
    }
    assert.equal(
      isMainModule(pathToFileURL(realPath).href, ["node", linkPath]),
      true,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

const gitListZ = (repositoryRoot, args) =>
  execFileSync("git", ["-C", repositoryRoot, ...args], {
    encoding: "buffer",
  })
    .toString("utf8")
    .split("\0")
    .filter(Boolean);

const readIndexFile = (repositoryRoot, file) =>
  execFileSync("git", ["-C", repositoryRoot, "show", `:${file}`], {
    encoding: "utf8",
  });

const candidateMjsSources = (repositoryRoot) => {
  const sources = [];
  const seenIndex = new Set();
  const staged = gitListZ(repositoryRoot, [
    "diff",
    "--cached",
    "--name-only",
    "-z",
    "--diff-filter=ACMR",
    "--",
    "*.mjs",
  ]);
  for (const file of staged) {
    sources.push({
      file,
      source: "index",
      text: readIndexFile(repositoryRoot, file),
    });
    seenIndex.add(file);
  }

  const tracked = gitListZ(repositoryRoot, ["ls-files", "-z", "*.mjs"]);
  const seenWorktree = new Set();

  for (const file of tracked) {
    if (!seenIndex.has(file)) {
      sources.push({
        file,
        source: "index",
        text: readIndexFile(repositoryRoot, file),
      });
    }

    const absolute = resolve(repositoryRoot, file);
    if (existsSync(absolute)) {
      seenWorktree.add(file);
      sources.push({
        file,
        source: "worktree",
        text: readFileSync(absolute, "utf8"),
      });
    }
  }

  const untracked = gitListZ(repositoryRoot, [
    "ls-files",
    "--others",
    "--exclude-standard",
    "-z",
    "*.mjs",
  ]);
  for (const file of untracked) {
    if (seenWorktree.has(file)) {
      continue;
    }
    const absolute = resolve(repositoryRoot, file);
    if (!existsSync(absolute)) {
      continue;
    }
    sources.push({
      file,
      source: "worktree",
      text: readFileSync(absolute, "utf8"),
    });
  }

  return sources;
};

const stripJsComments = (source) => {
  let result = "";
  let inString = false;
  let quote = "";
  let escaped = false;
  let inLineComment = false;
  let inBlockComment = false;

  for (let i = 0; i < source.length; i += 1) {
    const ch = source[i];
    const next = source[i + 1] ?? "";

    if (inLineComment) {
      if (ch === "\n" || ch === "\r") {
        inLineComment = false;
        result += ch;
      } else {
        result += " ";
      }
      continue;
    }

    if (inBlockComment) {
      if (ch === "*" && next === "/") {
        result += "  ";
        i += 1;
        inBlockComment = false;
      } else {
        result += ch === "\n" || ch === "\r" ? ch : " ";
      }
      continue;
    }

    if (inString) {
      result += ch;
      if (escaped) {
        escaped = false;
      } else if (ch === "\\") {
        escaped = true;
      } else if (ch === quote) {
        inString = false;
        quote = "";
      }
      continue;
    }

    if (ch === "/" && next === "/") {
      result += "  ";
      i += 1;
      inLineComment = true;
      continue;
    }

    if (ch === "/" && next === "*") {
      result += "  ";
      i += 1;
      inBlockComment = true;
      continue;
    }

    if (ch === '"' || ch === "'" || ch === "`") {
      inString = true;
      quote = ch;
      result += ch;
      continue;
    }

    result += ch;
  }

  return result;
};

export const hasFragileFileUrlArgvEntrypointGuard = (source) => {
  const withoutComments = stripJsComments(source);
  const importMetaUrl = /import\s*\.\s*meta\s*\.\s*url/.test(withoutComments);
  if (!importMetaUrl) {
    return false;
  }

  const processArgv = String.raw`process\s*(?:(?:\.|\?\.)\s*argv|(?:\?\.)?\s*\[\s*["']argv["']\s*\])`;
  return new RegExp(processArgv).test(withoutComments);
};

const findFragileEntrypointGuardOffenders = (repositoryRoot) =>
  candidateMjsSources(repositoryRoot)
    .filter(({ file }) => file !== "scripts/esm-entrypoint-contracts.test.mjs")
    .filter(({ text }) => hasFragileFileUrlArgvEntrypointGuard(text))
    .map(({ file, source }) => `${file} (${source})`);

test("fragile entrypoint detector rejects direct import.meta.url + argv entrypoint checks", () => {
  const importMetaUrl = ["import.meta", "url"].join(".");
  const argvOne = ["process.argv", "[1]"].join("");
  const argvAtOne = ["process.argv", ".at(1)"].join("");
  const optionalArgvOne = ["process.argv", "?.[1]"].join("");
  const stringArgvOne = ["process.argv", '["1"]'].join("");
  const optionalAtOne = ["process.argv.at", "?.(1)"].join("");
  const optionalArgvAtOne = ["process.argv", "?.at(1)"].join("");
  const optionalProcessArgvOne = ["process?.argv", "?.[1]"].join("");
  const bracketArgvOne = ["process", '["argv"][1]'].join("");
  const optionalBracketArgvOne = ["process", '?.["argv"]?.["1"]'].join("");
  const slicedArgvOne = ["process.argv", ".slice(1)[0]"].join("");
  const slicedAtArgvOne = ["process.argv", ".slice(1).at(0)"].join("");
  const slicedHexArgvOne = ["process.argv", ".slice(+1)[0x0]"].join("");
  const slicedFloatAtArgvOne = ["process.argv", ".slice(1.0).at(0b0)"].join("");
  const fileUrl = ["file:", "//"].join("");
  const longGap = "x".repeat(320);

  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === \`${fileUrl}\${${argvOne}}\`) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if ("${fileUrl}" + ${argvOne} === ${importMetaUrl}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const expected = "${fileUrl}" + ${argvOne};\nif (${importMetaUrl} === expected) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const prefix = "${fileUrl}";\nconst filler = "${longGap}";\nif (${importMetaUrl} === prefix + ${argvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if ("${fileUrl}" + ${argvAtOne} === ${importMetaUrl}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (new URL(${importMetaUrl}).pathname === ${argvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${optionalArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${stringArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${optionalAtOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${optionalArgvAtOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${optionalProcessArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${bracketArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${optionalBracketArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${slicedArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${slicedAtArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${slicedHexArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + ${slicedFloatAtArgvOne}) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const argv = process.argv;\nif (${importMetaUrl} === "${fileUrl}" + argv[1]) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const [, entrypoint] = process.argv;\nif (${importMetaUrl} === "${fileUrl}" + entrypoint) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const args = process.argv.slice(1);\nif (${importMetaUrl} === "${fileUrl}" + args[0]) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const args = process.argv.slice(1);\nif (${importMetaUrl} === "${fileUrl}" + args.at(0)) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const [entrypoint] = process.argv.slice(1);\nif (${importMetaUrl} === "${fileUrl}" + entrypoint) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const [, ...args] = process.argv;\nif (${importMetaUrl} === "${fileUrl}" + args[0]) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + process.argv[1.0]) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + process.argv[+1]) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + process.argv[0x1]) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (${importMetaUrl} === "${fileUrl}" + process.argv.at(0b1)) {}`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `const isMain = ${argvOne} && resolve(${argvOne}) === fileURLToPath(${importMetaUrl});`,
    ),
    true,
  );
  assert.equal(
    hasFragileFileUrlArgvEntrypointGuard(
      `if (isMainModule(${importMetaUrl})) {}`,
    ),
    false,
  );
});

test("ESM scan reads staged index content even when the worktree was changed back", () => {
  const dir = mkdtempSync(join(tmpdir(), "esm-entrypoint-"));
  try {
    execFileSync("git", ["init"], { cwd: dir, stdio: "ignore" });
    mkdirSync(join(dir, "scripts"), { recursive: true });
    const badFile = join(dir, "scripts", "bad.mjs");
    const importMetaUrl = ["import.meta", "url"].join(".");
    const argvOne = ["process.argv", "[1]"].join("");
    const fileUrl = ["file:", "//"].join("");
    writeFileSync(
      badFile,
      `if (${importMetaUrl} === "${fileUrl}" + ${argvOne}) {}\n`,
      "utf8",
    );
    execFileSync("git", ["add", "scripts/bad.mjs"], { cwd: dir });
    writeFileSync(badFile, "export {};\n", "utf8");

    assert.deepEqual(findFragileEntrypointGuardOffenders(dir), [
      "scripts/bad.mjs (index)",
    ]);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("ESM scan reads tracked index content when the worktree file is deleted", () => {
  const dir = mkdtempSync(join(tmpdir(), "esm-entrypoint-"));
  try {
    execFileSync("git", ["init"], { cwd: dir, stdio: "ignore" });
    execFileSync("git", ["config", "user.email", "contracts@example.com"], {
      cwd: dir,
    });
    execFileSync("git", ["config", "user.name", "ESM Entrypoint Contracts"], {
      cwd: dir,
    });
    mkdirSync(join(dir, "scripts"), { recursive: true });
    const badFile = join(dir, "scripts", "bad.mjs");
    const importMetaUrl = ["import.meta", "url"].join(".");
    const argvOne = ["process.argv", "[1]"].join("");
    const fileUrl = ["file:", "//"].join("");
    writeFileSync(
      badFile,
      `if (${importMetaUrl} === "${fileUrl}" + ${argvOne}) {}\n`,
      "utf8",
    );
    execFileSync("git", ["add", "scripts/bad.mjs"], { cwd: dir });
    execFileSync("git", ["commit", "-m", "bad baseline"], {
      cwd: dir,
      stdio: "ignore",
    });
    rmSync(badFile);

    assert.deepEqual(findFragileEntrypointGuardOffenders(dir), [
      "scripts/bad.mjs (index)",
    ]);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("tracked and staged ESM scripts avoid fragile file-url argv entrypoint guards", () => {
  const offenders = findFragileEntrypointGuardOffenders(repoRoot);

  assert.deepEqual(
    offenders,
    [],
    "compare normalized filesystem paths through scripts/lib/esm-entrypoint.mjs instead of constructing a file URL from argv[1]",
  );
});
