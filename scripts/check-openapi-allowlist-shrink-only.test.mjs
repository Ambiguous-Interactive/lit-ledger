#!/usr/bin/env node
// Tests for scripts/check-openapi-allowlist-shrink-only.mjs.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  copyFileSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  ALLOWLIST_PATH,
  DEFAULT_BASE,
  DEFAULT_HEAD,
  classifyLine,
  diffEntries,
  evaluateDiff,
  main,
  netAddedEntries,
  parseArgs,
} from "./check-openapi-allowlist-shrink-only.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const scriptPath = join(
  repoRoot,
  "scripts",
  "check-openapi-allowlist-shrink-only.mjs",
);

// The fixture mirrors the real allowlist's shape: a comment header with
// the "# Count:" line, then "METHOD /api/path" entries.
const baseAllowlist = `${[
  "# Registered /api routes that docs/openapi.yaml does not document yet.",
  "# Shrink-only. Never add a line.",
  "#",
  "# Count: 2",
  "GET /api/books",
  "POST /api/tags",
].join("\n")}\n`;

// Fixtures live under the OS temp dir, outside the repo, so an interrupted
// run cannot poison preflights.
const tempDir = (t, prefix) => {
  const dir = mkdtempSync(join(tmpdir(), prefix));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
};

const writeTree = (root, files) => {
  for (const [path, content] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), content);
  }
};

const git = (cwd, ...args) => {
  const result = spawnSync("git", args, { cwd, encoding: "utf8" });
  assert.equal(result.status, 0, `git ${args.join(" ")}: ${result.stderr}`);
  return result.stdout.trim();
};

const initRepo = (t) => {
  const dir = tempDir(t, "openapi-allowlist-repo-");
  git(dir, "init", "--quiet", "--initial-branch=main");
  git(dir, "config", "user.email", "fixture@example.invalid");
  git(dir, "config", "user.name", "Fixture");
  git(dir, "config", "commit.gpgsign", "false");
  return dir;
};

const commitAll = (dir, message) => {
  git(dir, "add", "--all");
  git(dir, "commit", "--quiet", "--allow-empty", "-m", message);
  return git(dir, "rev-parse", "HEAD");
};

const commitAllowlist = (dir, content) => {
  writeTree(dir, { [ALLOWLIST_PATH]: content });
  return commitAll(dir, "allowlist");
};

const runGuard = async (repo, args = []) => {
  const out = [];
  const err = [];
  const code = await main(args, {
    repoRoot: repo,
    log: (line) => out.push(line),
    error: (line) => err.push(line),
  });
  return { code, out: out.join("\n"), err: err.join("\n") };
};

// --- Pure helpers -----------------------------------------------------------

test("classifyLine treats comments, the Count line and blanks as non-entries", () => {
  for (const [line, want] of [
    ["# Count: 187", "comment"],
    ["# Shrink-only. Never add a line.", "comment"],
    ["#", "comment"],
    ["   # indented comment", "comment"],
    ["", "blank"],
    ["   ", "blank"],
    ["\t", "blank"],
    ["GET /api/books", "entry"],
    ["  GET /api/books", "entry"],
    ["\tGET /api/books", "entry"],
    ["GET /api/books   ", "entry"],
    ["GET /api/books\r", "entry"],
    ["DELETE /api/books/:id/cover", "entry"],
    ["no-method", "entry"],
    ["GET /api/books # trailing note is not a comment", "entry"],
  ]) {
    assert.equal(classifyLine(line), want, JSON.stringify(line));
  }
});

test("diffEntries reads hunks only, so headers and context stay inert", () => {
  const diff = [
    "diff --git a/internal/api/testdata/openapi-undocumented-routes.txt b/internal/api/testdata/openapi-undocumented-routes.txt",
    "index 1111111..2222222 100644",
    "--- a/internal/api/testdata/openapi-undocumented-routes.txt",
    "+++ b/internal/api/testdata/openapi-undocumented-routes.txt",
    "@@ -1,6 +1,7 @@",
    " # Shrink-only. Never add a line.",
    "-GET /api/books",
    "+GET /api/books/:id",
    "+GET /api/authors",
    "+# Count: 3",
    " POST /api/tags",
  ].join("\n");
  assert.deepEqual(diffEntries(diff), {
    added: ["GET /api/books/:id", "GET /api/authors"],
    removed: ["GET /api/books"],
  });
});

test("a whole new file adds every entry and none of its headers", () => {
  const diff = [
    "diff --git a/internal/api/testdata/openapi-undocumented-routes.txt b/internal/api/testdata/openapi-undocumented-routes.txt",
    "new file mode 100644",
    "--- /dev/null",
    "+++ b/internal/api/testdata/openapi-undocumented-routes.txt",
    "@@ -0,0 +1,3 @@",
    "+GET /api/books",
    "+POST /api/tags",
    "+# Count: 2",
  ].join("\n");
  assert.deepEqual(netAddedEntries(diff), ["GET /api/books", "POST /api/tags"]);
});

test("an added line that itself begins with +++ is an entry, not a header", () => {
  const diff = "@@ -1 +1,2 @@\n-GET /api/books\n+++ GET /api/weird\n";
  assert.deepEqual(netAddedEntries(diff), ["++ GET /api/weird"]);
});

test("deletions, comment edits and no-op diffs net to nothing", () => {
  for (const diff of [
    "",
    "@@ -1,2 +1 @@\n-GET /api/books\n-POST /api/tags\n",
    "# Count edits are comments:\n@@ -4 +4 @@\n-# Count: 2\n+# Count: 1\n",
    "@@ -1 +1 @@\n GET /api/books\n",
    "@@ -1 +1 @@\n-GET /api/books\n\\ No newline at end of file\n+GET /api/books\n\\ No newline at end of file\n",
  ]) {
    assert.deepEqual(netAddedEntries(diff), [], JSON.stringify(diff));
  }
});

test("evaluateDiff nets a reorder to a pass and a surplus copy to a fail", () => {
  assert.deepEqual(
    evaluateDiff(
      "@@ -1,2 +1,2 @@\n-GET /api/books\n-POST /api/tags\n+POST /api/tags\n+GET /api/books\n",
    ),
    { ok: true, added: [] },
  );
  assert.deepEqual(
    evaluateDiff("@@ -1 +1,2 @@\n+GET /api/books\n+GET /api/books\n"),
    {
      ok: false,
      added: ["GET /api/books", "GET /api/books"],
    },
  );
});

test("parseArgs defaults to the default base and head, falling back on empty values", () => {
  assert.deepEqual(parseArgs([]), {});
  assert.deepEqual(parseArgs(["--base="]), {});
  assert.deepEqual(parseArgs(["--base=   "]), {});
  assert.deepEqual(parseArgs(["--head="]), {});
  assert.deepEqual(parseArgs(["--base=abc123"]), { base: "abc123" });
  assert.deepEqual(parseArgs(["--base=HEAD~2"]), { base: "HEAD~2" });
  assert.deepEqual(parseArgs(["--head=HEAD~1"]), { head: "HEAD~1" });
  assert.deepEqual(parseArgs(["--repo=/somewhere/else"]), {
    repo: "/somewhere/else",
  });
  assert.deepEqual(parseArgs(["--file=other.txt"]), { file: "other.txt" });
  assert.deepEqual(parseArgs(["--help"]), { help: true });
});

test("parseArgs rejects unknown flags, dashed revisions and empty values", () => {
  for (const [argv, want] of [
    [["--tree=HEAD"], /unknown argument --tree=HEAD/],
    [["--base"], /unknown argument --base/],
    [["--base=--cached"], /--base must be a revision/],
    [["--base=two words"], /--base must be a revision/],
    [["--head=--cached"], /--head must be a revision/],
    [["--repo="], /--repo needs a value/],
    [["--file="], /--file needs a value/],
  ]) {
    assert.throws(() => parseArgs(argv), want, argv.join(" "));
  }
});

// --- End to end on a fixture repository ------------------------------------

test("a head that adds an entry line fails and names it", async (t) => {
  const repo = initRepo(t);
  const base = commitAllowlist(repo, baseAllowlist);
  commitAllowlist(
    repo,
    baseAllowlist
      .replace("# Count: 2", "# Count: 3")
      .concat("GET /api/authors\n"),
  );
  const run = await runGuard(repo, [`--base=${base}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /1 allowlist line\(s\) added/);
  assert.match(run.err, /\+ GET \/api\/authors/);
  assert.match(run.err, /shrink-only/);
});

test("a head that only deletes lines passes", async (t) => {
  const repo = initRepo(t);
  const base = commitAllowlist(repo, baseAllowlist);
  commitAllowlist(
    repo,
    baseAllowlist
      .replace("# Count: 2", "# Count: 1")
      .replace("POST /api/tags\n", ""),
  );
  const run = await runGuard(repo, [`--base=${base}`]);
  assert.equal(run.code, 0);
  assert.match(run.out, /no allowlist line was added/);
});

test("an unchanged head passes", async (t) => {
  const repo = initRepo(t);
  const base = commitAllowlist(repo, baseAllowlist);
  commitAll(repo, "unrelated work");
  const run = await runGuard(repo, [`--base=${base}`]);
  assert.equal(run.code, 0);
});

test("a head that edits only comments and the Count line passes", async (t) => {
  const repo = initRepo(t);
  const base = commitAllowlist(repo, baseAllowlist);
  commitAllowlist(
    repo,
    baseAllowlist
      .replace(
        "# Shrink-only. Never add a line.",
        "# Shrink-only. Still never add a line.",
      )
      .replace("# Count: 2", "# Count: 2 (unchanged)"),
  );
  const run = await runGuard(repo, [`--base=${base}`]);
  assert.equal(run.code, 0);
});

test("an allowlist that is new at head adds every entry and fails", async (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "README.md": "# fixture\n" });
  const base = commitAll(repo, "base without the allowlist");
  commitAllowlist(repo, baseAllowlist);
  const run = await runGuard(repo, [`--base=${base}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /2 allowlist line\(s\) added/);
  assert.match(run.err, /\+ GET \/api\/books/);
  assert.match(run.err, /\+ POST \/api\/tags/);
});

test("an unreadable base fails loudly with git's stderr", async (t) => {
  const repo = initRepo(t);
  commitAllowlist(repo, baseAllowlist);
  const run = await runGuard(repo, ["--base=deadbeefcafe"]);
  assert.equal(run.code, 2);
  assert.match(run.err, /failed \(exit/);
  assert.match(run.err, /fatal: bad revision 'deadbeefcafe'/);
});

test("--head selects the committed tree the gate judges", async (t) => {
  const repo = initRepo(t);
  const base = commitAllowlist(repo, baseAllowlist);
  commitAllowlist(repo, baseAllowlist.concat("GET /api/authors\n"));
  // The addition sits at HEAD; diffing base against HEAD^ (== base) sees
  // nothing, diffing base against HEAD names the added entry.
  const behind = await runGuard(repo, [`--base=${base}`, "--head=HEAD^"]);
  assert.equal(behind.code, 0);
  const current = await runGuard(repo, [`--base=${base}`, "--head=HEAD"]);
  assert.equal(current.code, 1);
  assert.match(current.err, /\+ GET \/api\/authors/);
});

test("a rewritten working tree cannot hide a committed addition", async (t) => {
  const repo = initRepo(t);
  const base = commitAllowlist(repo, baseAllowlist);
  commitAllowlist(repo, baseAllowlist.concat("GET /api/authors\n"));
  // A PR-controlled step could restore the base content into the working
  // tree before the gate runs; the committed-tree diff must not care.
  writeFileSync(join(repo, ALLOWLIST_PATH), baseAllowlist);
  const run = await runGuard(repo, [`--base=${base}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /\+ GET \/api\/authors/);
});

test("a -diff gitattributes rule cannot turn the added entry into a binary notice", async (t) => {
  const repo = initRepo(t);
  writeTree(repo, {
    ".gitattributes": `${ALLOWLIST_PATH} -diff\n`,
    [ALLOWLIST_PATH]: baseAllowlist,
  });
  const base = commitAll(repo, "base with the allowlist marked -diff");
  commitAllowlist(
    repo,
    baseAllowlist
      .replace("# Count: 2", "# Count: 3")
      .concat("GET /api/authors\n"),
  );
  const run = await runGuard(repo, [`--base=${base}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /\+ GET \/api\/authors/);
});

test("a copy of the checker extracted to another tree runs standalone against --repo", (t) => {
  const repo = initRepo(t);
  // The extraction lives in a second temp dir OUTSIDE the fixture repo, as
  // the CI gate step's extracted copy does: a broken --repo override must
  // be detectable, not hidden by the copy defaulting to the fixture repo.
  const extracted = tempDir(t, "openapi-allowlist-extracted-");
  mkdirSync(join(extracted, "scripts", "lib"), { recursive: true });
  copyFileSync(
    scriptPath,
    join(extracted, "scripts", "check-openapi-allowlist-shrink-only.mjs"),
  );
  for (const lib of ["cli-argv.mjs", "esm-entrypoint.mjs"]) {
    copyFileSync(
      join(repoRoot, "scripts", "lib", lib),
      join(extracted, "scripts", "lib", lib),
    );
  }
  const base = commitAllowlist(repo, baseAllowlist);
  commitAllowlist(repo, baseAllowlist.concat("GET /api/authors\n"));
  const copy = join(
    extracted,
    "scripts",
    "check-openapi-allowlist-shrink-only.mjs",
  );
  const overriding = spawnSync(
    process.execPath,
    [copy, `--repo=${repo}`, `--base=${base}`, "--head=HEAD"],
    {
      // A cwd outside both trees proves --repo, not the working directory,
      // selects the repository the diff runs in.
      cwd: tmpdir(),
      encoding: "utf8",
    },
  );
  assert.equal(
    overriding.status,
    1,
    `${overriding.stdout}\n${overriding.stderr}`,
  );
  assert.match(overriding.stderr, /\+ GET \/api\/authors/);

  // Without the override the copy would diff inside its own tree, which is
  // no git repository: the loud failure proves --repo is what selected the
  // fixture repository.
  const unoverridden = spawnSync(
    process.execPath,
    [copy, `--base=${base}`, "--head=HEAD"],
    { cwd: tmpdir(), encoding: "utf8" },
  );
  assert.equal(unoverridden.status, 2);
  assert.match(unoverridden.stderr, /failed \(exit/);
});

test("the default base is HEAD^ and an empty --base falls back to it", async (t) => {
  const repo = initRepo(t);
  commitAllowlist(repo, baseAllowlist);
  commitAllowlist(
    repo,
    baseAllowlist
      .replace("# Count: 2", "# Count: 3")
      .concat("GET /api/authors\n"),
  );
  for (const args of [[], ["--base="]]) {
    const run = await runGuard(repo, args);
    assert.equal(run.code, 1, JSON.stringify(args));
    assert.match(run.err, /added between HEAD\^ and HEAD/);
  }
});

test("the default base passes on a branch that left the allowlist alone", async (t) => {
  const repo = initRepo(t);
  commitAllowlist(repo, baseAllowlist);
  commitAll(repo, "unrelated work");
  const run = await runGuard(repo, []);
  assert.equal(run.code, 0);
  assert.match(run.out, /added between HEAD\^ and HEAD/);
});

// --- The real script, on the real repository --------------------------------

test("the CLI exits 2 with git's stderr on a bogus base", () => {
  const failing = spawnSync(
    process.execPath,
    [scriptPath, "--base=deadbeefcafe"],
    {
      cwd: repoRoot,
      encoding: "utf8",
    },
  );
  assert.equal(failing.status, 2);
  assert.match(failing.stderr, /failed \(exit/);
  assert.match(failing.stderr, /fatal: bad revision 'deadbeefcafe'/);
  assert.equal(failing.stdout, "");
});

// A shallow or parentless checkout has no HEAD^ for the default base to
// resolve, and the guard correctly exits 2 there; this smoke only asserts
// the pass in a checkout with full history.
const realHeadParentResolves = () => {
  if (existsSync(join(repoRoot, ".git", "shallow"))) return false;
  const parent = spawnSync("git", ["rev-parse", "-q", "--verify", "HEAD^"], {
    cwd: repoRoot,
    encoding: "utf8",
  });
  return parent.status === 0;
};

test("the CLI passes on the clean branch against the default base", (t) => {
  if (!realHeadParentResolves()) {
    t.skip("shallow or parentless checkout: HEAD^ does not resolve here");
    return;
  }
  const clean = spawnSync(process.execPath, [scriptPath], {
    cwd: repoRoot,
    encoding: "utf8",
  });
  assert.equal(clean.status, 0);
  assert.match(
    clean.stdout,
    /no allowlist line was added between HEAD\^ and HEAD/,
  );
});

// A shallow or partial checkout may not carry the branch-point commit the
// explicit-base smoke diffs against, and the guard correctly exits 2 on an
// unresolvable base.
const realHistoryHasBranchPoint = () => {
  const branchPoint = spawnSync(
    "git",
    ["rev-parse", "-q", "--verify", "910caa2d^{commit}"],
    { cwd: repoRoot, encoding: "utf8" },
  );
  return branchPoint.status === 0;
};

test("the CLI compares the committed head against an explicit base", (t) => {
  if (!realHistoryHasBranchPoint()) {
    t.skip("shallow or partial checkout: the branch point 910caa2d is absent");
    return;
  }
  // The branch base commit, predating this gate: the allowlist never moved,
  // so the committed-tree diff is empty even though the branch added files.
  const result = spawnSync(
    process.execPath,
    [scriptPath, "--base=910caa2d", "--head=HEAD"],
    { cwd: repoRoot, encoding: "utf8" },
  );
  assert.equal(result.status, 0);
  assert.match(
    result.stdout,
    /no allowlist line was added between 910caa2d and HEAD/,
  );
});

test("the module exports the constants the CI wiring and the workflow guard pin", () => {
  assert.equal(
    ALLOWLIST_PATH,
    "internal/api/testdata/openapi-undocumented-routes.txt",
  );
  assert.equal(DEFAULT_BASE, "HEAD^");
  assert.equal(DEFAULT_HEAD, "HEAD");
});
