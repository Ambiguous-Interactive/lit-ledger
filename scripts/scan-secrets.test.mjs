#!/usr/bin/env node
// Tests for the secret-scan gate (scripts/scan-secrets.mjs).
//
// Planted credentials are built at runtime, so this file never holds a
// literal the scanner would flag.
import test from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from "node:fs";import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  CONFIG_PATH,
  SKIP_LIST_PATH,
  checkLockfileCredentials,
  commitRangeFromEvent,
  findIgnoreFiles,
  main,
  parseArgs,
  parseSkipLines,
  parseSkipList,
  renderReport,
  resolveGitleaks,
  scanCommits,
  scanDirectory,
  scanTree,
  verifySkippedPaths,
} from "./scan-secrets.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const configPath = join(repoRoot, CONFIG_PATH);
const SHA_A = "a".repeat(40);
const SHA_B = "b".repeat(40);
const SHA_ZERO = "0".repeat(40);

// A fake AWS access key id: the AKIA prefix plus 16 base32 characters
// derived from the label, so each planted key differs and none is a
// literal in this file.
const fakeAwsKey = (label) => {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const digest = createHash("sha256").update(label).digest();
  let tail = "";
  for (let i = 0; i < 16; i += 1) tail += alphabet[digest[i] % 32];
  return `AKIA${tail}`;
};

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
  const dir = tempDir(t, "scan-secrets-repo-");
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

const awsFixture = (key) => `package fixture\n\nconst accessKeyID = "${key}"\n`;

// --- Pure helpers -----------------------------------------------------------

test("parseArgs reads every flag and defaults to the HEAD export", () => {
  assert.deepEqual(parseArgs([]), { tree: "HEAD" });
  assert.deepEqual(
    parseArgs([
      "--tree=main",
      "--commits=event",
      "--report=out.md",
      "--gitleaks=/bin/gitleaks",
    ]),
    {
      tree: "main",
      commits: "event",
      report: "out.md",
      gitleaks: "/bin/gitleaks",
    },
  );
  assert.deepEqual(parseArgs(["--dir=export"]), { dir: "export" });
  assert.deepEqual(parseArgs(["--commits=origin/main..HEAD"]), {
    commits: "origin/main..HEAD",
  });
});

test("parseArgs rejects unknown, empty and conflicting flags", () => {
  for (const [argv, want] of [
    [["--bogus"], /unknown argument --bogus/],
    [["--tree="], /--tree needs a value/],
    [["--tree=HEAD", "--dir=x"], /--tree and --dir cannot be combined/],
    [["--commits=-p"], /--commits must be a revision range/],
    [["--commits=a b"], /--commits must be a revision range/],
    [["--tree=--output=x"], /--tree must be a revision/],
  ]) {
    assert.throws(() => parseArgs(argv), want, argv.join(" "));
  }
});

test("commitRangeFromEvent covers every CI trigger", () => {
  const cases = [
    {
      name: "pull_request scans base..head",
      event: "pull_request",
      payload: { pull_request: { base: { sha: SHA_A }, head: { sha: SHA_B } } },
      want: {
        logOpts: `${SHA_A}..${SHA_B}`,
        label: `${SHA_A.slice(0, 7)}..${SHA_B.slice(0, 7)}`,
      },
    },
    {
      name: "merge_group scans base_sha..head_sha",
      event: "merge_group",
      payload: { merge_group: { base_sha: SHA_A, head_sha: SHA_B } },
      want: {
        logOpts: `${SHA_A}..${SHA_B}`,
        label: `${SHA_A.slice(0, 7)}..${SHA_B.slice(0, 7)}`,
      },
    },
    {
      name: "push scans before..after",
      event: "push",
      payload: { before: SHA_A, after: SHA_B },
      want: {
        logOpts: `${SHA_A}..${SHA_B}`,
        label: `${SHA_A.slice(0, 7)}..${SHA_B.slice(0, 7)}`,
      },
    },
    {
      name: "push without a previous head scans the pushed commit",
      event: "push",
      payload: { before: SHA_ZERO, after: SHA_B },
      want: {
        logOpts: SHA_B,
        label: `${SHA_B.slice(0, 7)} and its history`,
      },
    },
  ];
  for (const { name, event, payload, want } of cases) {
    assert.deepEqual(commitRangeFromEvent(event, payload), want, name);
  }
});

test("commitRangeFromEvent rejects unknown events and malformed SHAs", () => {
  assert.throws(
    () => commitRangeFromEvent("workflow_dispatch", {}),
    /no commit range for event workflow_dispatch/,
  );
  assert.throws(
    () =>
      commitRangeFromEvent("pull_request", {
        pull_request: { base: { sha: "--all" }, head: { sha: SHA_B } },
      }),
    /pull_request base SHA is not a commit id/,
  );
  assert.throws(
    () => commitRangeFromEvent("push", { before: SHA_A }),
    /push after SHA is not a commit id/,
  );
});

test("renderReport lists locations and never prints secret material", () => {
  const secret = "SHOULD-NOT-APPEAR-IN-REPORT";
  const report = renderReport([
    { label: "Tree `HEAD` export (2 files)", findings: [] },
    {
      label: "Commits `aaaaaaa..bbbbbbb`",
      findings: [
        {
          File: "cmd/x.go",
          StartLine: 3,
          RuleID: "aws-access-token",
          Commit: SHA_B,
          Secret: secret,
          Match: `key = "${secret}"`,
          Line: secret,
          Fingerprint: `${SHA_B}:cmd/x.go:aws-access-token:3`,
        },
      ],
    },
  ]);
  assert.match(report, /\| Tree `HEAD` export \(2 files\) \| 0 \|/);
  assert.match(report, /\| Commits `aaaaaaa\.\.bbbbbbb` \| 1 \|/);
  assert.match(report, /`cmd\/x\.go:3` \| aws-access-token \| bbbbbbb/);
  assert.doesNotMatch(report, new RegExp(secret));
});

test("findIgnoreFiles finds .gitleaksignore at any depth", (t) => {
  const root = tempDir(t, "scan-secrets-ignore-");
  writeTree(root, { "a.txt": "x", "nested/deep/.gitleaksignore": "fp\n" });
  assert.deepEqual(findIgnoreFiles(root), ["nested/deep/.gitleaksignore"]);
});

// Every line of .gitleaks.toml must take one of these forms, so the file
// cannot add or extend rules, disable default rules, or allow a pattern
// wider than one literal path and one or more literal values.
const LITERAL_PATH = String.raw`'''\^(?:[\w/-]|\\\.)+\$'''`;
const LITERAL_VALUE = String.raw`'''\^(?:[\w=-]|\\[.+/])+\$'''`;
const ALLOWLIST_KEYS = {
  description: /^description = "[^"]{20,}"$/,
  condition: /^condition = "AND"$/,
  targetRules: /^targetRules = \["[a-z-]+"\]$/,
  paths: new RegExp(String.raw`^paths = \[${LITERAL_PATH}\]$`),
  regexes: new RegExp(
    String.raw`^regexes = \[${LITERAL_VALUE}(?:, ${LITERAL_VALUE})*\]$`,
  ),
};

test("the config extends the default rules and scopes every allowlist", () => {
  const lines = readFileSync(configPath, "utf8").split("\n");
  const header = [];
  const blocks = [];
  for (const [index, line] of lines.entries()) {
    if (line === "" || line.startsWith("#")) continue;
    const where = `.gitleaks.toml:${index + 1}`;
    if (line === "[[allowlists]]") {
      blocks.push({ where, keys: [] });
      continue;
    }
    if (blocks.length === 0) {
      header.push(line);
      continue;
    }
    const key = line.split(" = ")[0];
    assert.ok(
      Object.hasOwn(ALLOWLIST_KEYS, key),
      `${where}: unexpected ${line}`,
    );
    assert.match(line, ALLOWLIST_KEYS[key], `${where}: too broad: ${line}`);
    blocks.at(-1).keys.push(key);
  }
  assert.equal(header.length, 3, header.join("\n"));
  assert.match(header[0], /^title = "[^"]+"$/);
  assert.deepEqual(header.slice(1), ["[extend]", "useDefault = true"]);
  assert.ok(blocks.length > 0, "expected at least one allowlist");
  for (const { where, keys } of blocks) {
    assert.deepEqual(
      [...keys].sort(),
      Object.keys(ALLOWLIST_KEYS).sort(),
      `${where}: each allowlist sets each key once`,
    );
  }
});

// The path and rule of each allowlist, read back from the TOML text.
const allowlists = () =>
  readFileSync(configPath, "utf8")
    .split(/^\[\[allowlists\]\]$/m)
    .slice(1)
    .map((block) => ({
      path: /^paths = \['''\^([^']+)\$'''\]$/m
        .exec(block)[1]
        .replaceAll("\\.", "."),
      rule: /^targetRules = \["([a-z-]+)"\]$/m.exec(block)[1],
    }));

// --- Scanner integration ----------------------------------------------------

let gitleaksPath;
const gitleaks = () => {
  gitleaksPath ??= resolveGitleaks(repoRoot);
  return gitleaksPath;
};

const scanFiles = (t, files) => {
  const root = tempDir(t, "scan-secrets-tree-");
  writeTree(root, files);
  return scanDirectory({ gitleaks: gitleaks(), dir: root, config: configPath });
};

test("a planted fake AWS key turns the scan red", (t) => {
  const { findings } = scanFiles(t, {
    "internal/api/fixture_test.go": awsFixture(fakeAwsKey("planted")),
  });
  assert.deepEqual(
    findings.map(({ File, RuleID }) => `${File} ${RuleID}`),
    ["internal/api/fixture_test.go aws-access-token"],
  );
});

test("the scan decodes base64 and ignores inline allow comments", (t) => {
  const key = fakeAwsKey("encoded");
  const allow = ["gitleaks", "allow"].join(":");
  const { findings } = scanFiles(t, {
    "encoded.txt": `blob: ${Buffer.from(`aws_access_key_id = ${key}\n`).toString("base64")}\n`,
    "inline.go": `package fixture\n\nconst accessKeyID = "${fakeAwsKey("inline")}" // ${allow}\n`,
  });
  assert.deepEqual(findings.map(({ File }) => File).sort(), [
    "encoded.txt",
    "inline.go",
  ]);
});

// These two tests read the real fixture files. They look only at the
// planted key's rule and at each allowlist's own rule, so the scan step,
// not these tests, reports anything else a fixture file holds.
test("allowlists cover only their fixture value, not the whole file", (t) => {
  const paths = allowlists().map(({ path }) => path);
  assert.ok(paths.length > 0);
  const { findings } = scanFiles(
    t,
    Object.fromEntries(
      paths.map((path) => [
        path,
        `${readFileSync(join(repoRoot, path), "utf8")}\n${awsFixture(fakeAwsKey(path))}`,
      ]),
    ),
  );
  const flagged = findings
    .filter(({ RuleID }) => RuleID === "aws-access-token")
    .map(({ File }) => File);
  assert.deepEqual([...new Set(flagged)].sort(), [...paths].sort());
});

test("each allowlist is still needed and holds only at its own path", (t) => {
  for (const { path, rule } of allowlists()) {
    const content = readFileSync(join(repoRoot, path), "utf8");
    const moved = `moved/${path.replaceAll("/", "_")}`;
    const { findings } = scanFiles(t, { [path]: content, [moved]: content });
    const ruleFindings = findings.filter(({ RuleID }) => RuleID === rule);
    assert.ok(
      ruleFindings.length > 0,
      `${path}: the allowlist matches nothing; delete it`,
    );
    assert.deepEqual(
      [...new Set(ruleFindings.map(({ File }) => File))],
      [moved],
      `${path}: findings should appear only at the moved copy`,
    );
  }
});

test("a .gitleaksignore in the tree stops the scan", (t) => {
  const root = tempDir(t, "scan-secrets-tree-");
  writeTree(root, { ".gitleaksignore": "fixture.go:aws-access-token:3\n" });
  assert.throws(
    () =>
      scanDirectory({ gitleaks: gitleaks(), dir: root, config: configPath }),
    /\.gitleaksignore suppresses findings without a reason; add a scoped \[\[allowlists\]\] entry to \.gitleaks\.toml instead/,
  );
});

test("the tree scan exports a revision and the commit scan reads history", (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "README.md": "fixture\n" });
  const base = commitAll(repo, "base");
  writeTree(repo, { "creds.go": awsFixture(fakeAwsKey("history")) });
  commitAll(repo, "add a key");
  rmSync(join(repo, "creds.go"));
  const head = commitAll(repo, "remove the key");

  const tree = scanTree({
    gitleaks: gitleaks(),
    repoRoot: repo,
    rev: "HEAD",
    config: configPath,
  });
  assert.equal(
    tree.findings.length,
    0,
    "the removed key is not in the HEAD export",
  );
  assert.match(tree.label, /^Tree `HEAD` export \(1 file\)$/);

  const commits = scanCommits({
    gitleaks: gitleaks(),
    repoRoot: repo,
    logOpts: `${base}..${head}`,
    label: "fixture range",
    config: configPath,
  });
  assert.deepEqual(
    commits.findings.map(({ File, RuleID }) => `${File} ${RuleID}`),
    ["creds.go aws-access-token"],
  );
});

test("main exits 1 with a report when the export holds a key", async (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "creds.go": awsFixture(fakeAwsKey("main")) });
  commitAll(repo, "add a key");
  copyFileSync(configPath, join(repo, CONFIG_PATH));
  const report = join(tempDir(t, "scan-secrets-report-"), "report.md");
  const lines = [];
  const code = await main([`--report=${report}`, `--gitleaks=${gitleaks()}`], {
    repoRoot: repo,
    log: (line) => lines.push(line),
  });
  assert.equal(code, 1);
  assert.match(
    readFileSync(report, "utf8"),
    /`creds\.go:3` \| aws-access-token/,
  );
  assert.ok(
    lines.some((line) => /creds\.go:3 aws-access-token/.test(line)),
    lines.join("\n"),
  );
  assert.ok(
    !lines.join("\n").includes(fakeAwsKey("main")),
    "the key must not be logged",
  );
});

test("main exits 0 on a clean export", async (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "README.md": "clean\n" });
  commitAll(repo, "clean");
  copyFileSync(configPath, join(repo, CONFIG_PATH));
  const code = await main([`--gitleaks=${gitleaks()}`], {
    repoRoot: repo,
    log: () => {},
  });
  assert.equal(code, 0);
});

test("the commit scan fails when git cannot resolve the range", (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "README.md": "fixture\n" });
  const head = commitAll(repo, "only");
  // gitleaks alone scans zero commits and passes on an unknown base, as a
  // shallow CI checkout would produce.
  assert.throws(
    () =>
      scanCommits({
        gitleaks: gitleaks(),
        repoRoot: repo,
        logOpts: `${SHA_A}..${head}`,
        label: "unknown base",
        config: configPath,
      }),
    /git cannot resolve a{40}\.\.[0-9a-f]{40}; fetch full history/,
  );
  assert.throws(
    () =>
      scanCommits({
        gitleaks: gitleaks(),
        repoRoot: repo,
        logOpts: `${head}..${head}`,
        label: "empty",
        config: configPath,
        minCommits: 1,
      }),
    /holds 0 commits; expected at least 1/,
  );
});

test("main --commits=event scans the pull request's commits", async (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "README.md": "fixture\n" });
  const base = commitAll(repo, "base");
  writeTree(repo, { "creds.go": awsFixture(fakeAwsKey("event")) });
  commitAll(repo, "add a key");
  rmSync(join(repo, "creds.go"));
  const head = commitAll(repo, "remove the key");
  copyFileSync(configPath, join(repo, CONFIG_PATH));
  const event = join(tempDir(t, "scan-secrets-event-"), "event.json");
  writeFileSync(
    event,
    JSON.stringify({
      pull_request: { base: { sha: base }, head: { sha: head } },
    }),
  );
  const lines = [];
  const code = await main(
    ["--tree=HEAD", "--commits=event", `--gitleaks=${gitleaks()}`],
    {
      repoRoot: repo,
      env: { GITHUB_EVENT_NAME: "pull_request", GITHUB_EVENT_PATH: event },
      log: (line) => lines.push(line),
    },
  );
  assert.equal(code, 1, lines.join("\n"));
  assert.ok(
    lines.includes("scan-secrets: Tree `HEAD` export (1 file): 0 finding(s)"),
    lines.join("\n"),
  );
  assert.ok(
    lines.some((line) =>
      /^scan-secrets: Commits `[0-9a-f]{7}\.\.[0-9a-f]{7}` \(2 commits\): 1 finding\(s\)$/.test(
        line,
      ),
    ),
    lines.join("\n"),
  );
});

test("a push that creates the branch scans all of its history", async (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "README.md": "fixture\n" });
  commitAll(repo, "base");
  writeTree(repo, { "creds.go": awsFixture(fakeAwsKey("new-branch")) });
  commitAll(repo, "add a key");
  rmSync(join(repo, "creds.go"));
  const head = commitAll(repo, "remove the key");
  copyFileSync(configPath, join(repo, CONFIG_PATH));
  const event = join(tempDir(t, "scan-secrets-push-"), "event.json");
  writeFileSync(event, JSON.stringify({ before: "0".repeat(40), after: head }));
  const lines = [];
  const code = await main(
    ["--tree=HEAD", "--commits=event", `--gitleaks=${gitleaks()}`],
    {
      repoRoot: repo,
      env: { GITHUB_EVENT_NAME: "push", GITHUB_EVENT_PATH: event },
      log: (line) => lines.push(line),
    },
  );
  assert.equal(code, 1, lines.join("\n"));
  assert.ok(
    lines.includes(
      `scan-secrets: Commits \`${head.slice(0, 7)} and its history\` (3 commits): 1 finding(s)`,
    ),
    lines.join("\n"),
  );
});

test("a scanner error fails the scan instead of reading as clean", (t) => {
  const root = tempDir(t, "scan-secrets-tree-");
  writeTree(root, { "README.md": "clean\n" });
  const brokenConfig = join(root, "broken.toml");
  writeFileSync(brokenConfig, "[[allowlists]\n");
  assert.throws(
    () =>
      scanDirectory({ gitleaks: gitleaks(), dir: root, config: brokenConfig }),
    /gitleaks dir failed \(exit 1\)/,
  );
});

// Each case adds a key in a way git log -p hides by default, then removes
// it, so only the commit scan can see it.
test("the commit scan reads merge commits and binary diffs", (t) => {
  const cases = [
    {
      name: "a merge commit adds the key",
      add: (repo, key) => {
        git(repo, "checkout", "--quiet", "-b", "side");
        writeTree(repo, { "side.txt": "side\n" });
        commitAll(repo, "side");
        git(repo, "checkout", "--quiet", "main");
        writeTree(repo, { "main.txt": "main\n" });
        commitAll(repo, "main");
        git(repo, "merge", "--quiet", "--no-ff", "--no-commit", "side");
        writeTree(repo, { "creds.go": awsFixture(key) });
        commitAll(repo, "merge");
      },
    },
    {
      name: "an octopus merge adds the key",
      add: (repo, key) => {
        for (const branch of ["left", "right"]) {
          git(repo, "checkout", "--quiet", "-b", branch, "main");
          writeTree(repo, { [`${branch}.txt`]: `${branch}\n` });
          commitAll(repo, branch);
        }
        git(repo, "checkout", "--quiet", "main");
        writeTree(repo, { "main.txt": "main\n" });
        commitAll(repo, "main");
        git(repo, "merge", "--quiet", "--no-commit", "left", "right");
        writeTree(repo, { "creds.go": awsFixture(key) });
        commitAll(repo, "octopus merge");
        assert.equal(
          git(repo, "rev-list", "--parents", "-n", "1", "HEAD").split(" ")
            .length,
          4,
          "the merge has three parents",
        );
      },
    },
    {
      name: "a -diff attribute hides the file's diff",
      add: (repo, key) => {
        writeTree(repo, {
          ".gitattributes": "*.go -diff\n",
          "creds.go": awsFixture(key),
        });
        commitAll(repo, "add");
      },
    },
    {
      name: "a NUL byte makes the file binary",
      add: (repo, key) => {
        writeTree(repo, { "creds.dat": `\0\n${awsFixture(key)}` });
        commitAll(repo, "add");
      },
    },
  ];
  for (const { name, add } of cases) {
    const repo = initRepo(t);
    writeTree(repo, { "README.md": "fixture\n" });
    const base = commitAll(repo, "base");
    add(repo, fakeAwsKey(name));
    for (const path of ["creds.go", "creds.dat"]) {
      rmSync(join(repo, path), { force: true });
    }
    const head = commitAll(repo, "remove the key");
    const { findings } = scanCommits({
      gitleaks: gitleaks(),
      repoRoot: repo,
      logOpts: `${base}..${head}`,
      label: name,
      config: configPath,
    });
    assert.deepEqual(
      findings.map(({ RuleID }) => RuleID),
      ["aws-access-token"],
      name,
    );
  }
});

// --- Skip review (O6b, #396) --------------------------------------------------
//
// gitleaks never reads some files: the default config's global allowlist
// skips whole paths (node_modules/, *.pdf, go.mod, the scanner's own
// config), the type sniffer skips binary content, and empty files carry
// nothing to scan. A key planted in such a file produces zero findings,
// so the gate must fail closed on every skipped path that the reviewed
// list (gitleaks-skip-list) does not cover.

// A file whose leading bytes the type sniffer reads as a SQLite database;
// gitleaks skips it as binary and never scans the key inside.
const sqliteFixture = (key) =>
  Buffer.from(
    `SQLite format 3\x00 filler bytes for the first page\naws_access_key_id = "${key}"\n`,
    "utf8",
  );

test("parseSkipLines reads the pinned gitleaks debug format", () => {
  // Lines captured from gitleaks 8.30.1 with --log-level=debug; the ANSI
  // coloring appears even when stderr is redirected to a file.
  const stderr = [
    "\x1b[90m7:07AM\x1b[0m DBG skipping binary file \x1b[36mmime_type=\x1b[0mapplication/vnd.sqlite3 \x1b[36mpath=\x1b[0mdev.db",
    "\x1b[90m7:07AM\x1b[0m DBG skipping directory: global allowlist \x1b[36mpath=\x1b[0m.git",
    "\x1b[90m7:07AM\x1b[0m DBG skipping directory: global allowlist \x1b[36mpath=\x1b[0mnode_modules",
    "\x1b[90m7:07AM\x1b[0m DBG skipping empty file \x1b[36mpath=\x1b[0mdocs/adr/.gitkeep",
    "\x1b[90m7:07AM\x1b[0m DBG skipping file: global allowlist \x1b[36mpath=\x1b[0m\"sub dir/inner.go.mod\"",
    "\x1b[90m7:07AM\x1b[0m DBG skipping symlink: follow symlinks disabled \x1b[36mpath=\x1b[0mlink.txt",
    "7:07AM DBG skipping file: too large max_size=1MB, size=25MB path=big.bin",
    "7:07AM DBG skipping archive: exceeds max archive depth path=outer.zip!inner.zip!deep.zip",
    "7:07AM DBG using github.com/wasilibs/go-re2 regex engine",
    "7:07AM TRC scanning path path=real.go",
  ].join("\n");
  const { skips, unattributable } = parseSkipLines(stderr);
  assert.deepEqual(
    skips.map(({ path }) => path),
    [
      "dev.db",
      ".git",
      "node_modules",
      "docs/adr/.gitkeep",
      "sub dir/inner.go.mod",
      "link.txt",
      "big.bin",
      "outer.zip!inner.zip!deep.zip",
    ],
  );
  assert.ok(skips.every(({ detail }) => detail.includes("skipping")));
  assert.deepEqual(unattributable, []);
});

test("a skipping line without a parseable path is unattributable", () => {
  const { skips, unattributable } = parseSkipLines(
    "7:07AM WRN skipping file: permission denied",
  );
  assert.deepEqual(skips, []);
  assert.equal(unattributable.length, 1);
  assert.match(unattributable[0], /permission denied/);
});

test("parseSkipList reads the reviewed block format", () => {
  const { entries, errors } = parseSkipList(
    [
      "# comment",
      "node_modules/",
      "    gate-suite artifact; never tracked content.",
      "go.mod",
      "    default allowlist skip.",
      "    A second reason line belongs to the same entry.",
    ].join("\n"),
  );
  assert.deepEqual(errors, []);
  assert.deepEqual(entries, [
    { path: "node_modules/", isDir: true, reasons: ["gate-suite artifact; never tracked content."] },
    {
      path: "go.mod",
      isDir: false,
      reasons: ["default allowlist skip.", "A second reason line belongs to the same entry."],
    },
  ]);
});

test("a skipped path with spaces stays reviewable", () => {
  const { entries, errors } = parseSkipList(
    "sub dir/inner.go.mod\n    default allowlist skip.\n",
  );
  assert.deepEqual(errors, []);
  assert.deepEqual(entries, [
    { path: "sub dir/inner.go.mod", isDir: false, reasons: ["default allowlist skip."] },
  ]);
});

test("a path whose .. is inside a name stays reviewable", () => {
  const { entries, errors } = parseSkipList(
    "reports/version..bak\n    default allowlist skip.\n",
  );
  assert.deepEqual(errors, []);
  assert.deepEqual(entries, [
    { path: "reports/version..bak", isDir: false, reasons: ["default allowlist skip."] },
  ]);
});

test("a quoted skip line decodes strconv.Quote escapes back to bytes", () => {
  // Captured from gitleaks 8.30.1 for a file named tab<TAB>here.go.mod:
  // the quoted value carries the escaped form and must decode before
  // matching a reviewed entry.
  const { skips } = parseSkipLines(
    '8:27AM DBG skipping file: global allowlist path="tab\\there.go.mod"',
  );
  assert.deepEqual(skips.map(({ path }) => path), ["tab\there.go.mod"]);
});

test("an escaped skip line is covered by an entry holding the real bytes", (t) => {
  const root = tempDir(t, "scan-secrets-skip-list-");
  writeTree(root, {
    [SKIP_LIST_PATH]: "tab\there.go.mod\n    default allowlist skip.\n",
  });
  const skipped = verifySkippedPaths(
    root,
    '8:27AM DBG skipping file: global allowlist path="tab\\there.go.mod"',
  );
  assert.deepEqual(skipped.map(({ path }) => path), ["tab\there.go.mod"]);
});

test("a non-BMP escape decodes to its code point", () => {
  const { skips } = parseSkipLines(
    '8:27AM DBG skipping file: global allowlist path="emoji\\U0001F600.go.mod"',
  );
  assert.deepEqual(skips.map(({ path }) => path), [
    `emoji${String.fromCodePoint(0x1f600)}.go.mod`,
  ]);
});

test("Windows separators normalize to the reviewed entry form", () => {
  const { skips } = parseSkipLines(
    "8:27AM DBG skipping empty file path=docs\\adr\\.gitkeep",
    "win32",
  );
  assert.deepEqual(skips.map(({ path }) => path), ["docs/adr/.gitkeep"]);
});

test("a POSIX path keeps a literal backslash", () => {
  const { skips } = parseSkipLines(
    "8:27AM DBG skipping file: global allowlist path=docs/adr\\.gitkeep",
    "linux",
  );
  assert.deepEqual(skips.map(({ path }) => path), ["docs/adr\\.gitkeep"]);
});

test("a credential-bearing lockfile URL fails the scan", (t) => {
  const root = tempDir(t, "scan-secrets-lockfile-");
  writeTree(root, {
    "package-lock.json": JSON.stringify({
      name: "fixture",
      lockfileVersion: 3,
      packages: {
        "node_modules/secret-pkg": {
          resolved: `https://user:${fakeAwsKey("lock")}@registry.example/secret-pkg.tgz`,
        },
      },
    }),
  });
  assert.throws(
    () => checkLockfileCredentials(root),
    /credential-bearing URLs in package-lock\.json[\s\S]*"resolved" holds a URL with a password component/,
  );
});

test("a token as the bare URL username fails the scan", (t) => {
  for (const [name, url] of [
    ["a GitHub token username", "https://ghp_secretvalue@registry.example/pkg.tgz"],
    ["an AWS key username", "https://AKIAIOSFODNN7EXAMPLE@s3.example/pkg.tgz"],
  ]) {
    const root = tempDir(t, "scan-secrets-lockfile-");
    writeTree(root, {
      "package-lock.json": JSON.stringify({
        packages: { "node_modules/pkg": { resolved: url } },
      }),
    });
    assert.throws(
      () => checkLockfileCredentials(root),
      /"resolved" holds a credential-bearing URL username/,
      name,
    );
  }
});

test("a credential-bearing query parameter fails the scan", (t) => {
  for (const [name, url] of [
    ["a token parameter", "https://registry.example/pkg.tgz?token=example-secret"],
    ["an Azure SAS signature", "https://account.blob.core.windows.net/c/pkg.tgz?sig=example-secret&exp=2027"],
    ["an X-Amz signature", "https://s3.example/pkg.tgz?X-Amz-Signature=example-secret"],
    ["a Google Cloud signature", "https://storage.googleapis.com/pkg.tgz?X-Goog-Signature=example-secret"],
    ["an OAuth client secret", "https://auth.example/token?client_secret=example-secret"],
  ]) {
    const root = tempDir(t, "scan-secrets-lockfile-");
    writeTree(root, {
      "package-lock.json": JSON.stringify({
        packages: { "node_modules/pkg": { resolved: url } },
      }),
    });
    assert.throws(
      () => checkLockfileCredentials(root),
      /credential-bearing query parameter/,
      name,
    );
  }
});

test("a clean lockfile, a scoped URL and a git user pass", (t) => {
  const root = tempDir(t, "scan-secrets-lockfile-");
  writeTree(root, {
    "package-lock.json": JSON.stringify({
      packages: {
        "node_modules/pkg": {
          resolved: "https://registry.example/pkg/-/pkg-1.0.0.tgz",
        },
        "node_modules/scoped": {
          resolved: "https://registry.example/@scope/pkg/-/pkg-2.0.0.tgz",
        },
        "node_modules/cached": {
          resolved: "https://registry.example/pkg/-/pkg-3.0.0.tgz?cache=60",
        },
        "node_modules/git-dep": {
          resolved: "git+ssh://git@github.com/example/repo.git#abc123",
        },
      },
    }),
    "web/package-lock.json": JSON.stringify({ packages: {} }),
  });
  assert.doesNotThrow(() => checkLockfileCredentials(root));
});

test("a malformed lockfile fails closed", (t) => {
  const root = tempDir(t, "scan-secrets-lockfile-");
  writeTree(root, { "package-lock.json": "{not json" });
  assert.throws(
    () => checkLockfileCredentials(root),
    /cannot parse the lockfile/,
  );
});

// The lockfile's bytes are copied under a name the allowlist does not
// skip and scanned with the same rules, so a credential in any field —
// not only resolved URLs — is found and reported at the original path.
test("a secret in any lockfile field is scanned at the original path", (t) => {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const digest = createHash("sha256").update("lockfile-pat").digest();
  const pat = `ghp_${Array.from({ length: 36 }, (_, i) => alphabet[digest[i % 32] % 32]).join("")}`;
  const root = tempDir(t, "scan-secrets-lockfile-scan-");
  writeTree(root, {
    "package-lock.json": JSON.stringify({
      name: "fixture",
      packages: { "node_modules/pkg": { resolved: "https://registry.example/pkg.tgz" } },
      note: pat,
    }),
    [SKIP_LIST_PATH]:
      "package-lock.json\n    reviewed: the content scan gives the skipped bytes equivalent coverage.\n",
  });
  const { findings, skipError } = scanDirectory({
    gitleaks: gitleaks(),
    dir: root,
    config: configPath,
  });
  assert.equal(skipError, undefined);
  assert.ok(
    findings.some(
      ({ File, RuleID }) =>
        File === "package-lock.json" && RuleID === "github-pat",
    ),
    JSON.stringify(findings.map(({ File, RuleID }) => `${File} ${RuleID}`)),
  );
});

test("a #-prefixed path stays reviewable next to comments", (t) => {
  const root = tempDir(t, "scan-secrets-skip-list-");
  writeTree(root, {
    [SKIP_LIST_PATH]: [
      "# a real comment",
      "#",
      "#credentials",
      "    the scanner's default allowlist skips paths containing gitleaks.toml and this fixture path is shaped like one.",
    ].join("\n"),
  });
  const skipped = verifySkippedPaths(
    root,
    "8:27AM DBG skipping file: global allowlist path=#credentials",
  );
  assert.deepEqual(skipped.map(({ path }) => path), ["#credentials"]);
});

test("a directory entry with a trailing slash covers the reported path", (t) => {
  const root = tempDir(t, "scan-secrets-skip-list-");
  writeTree(root, {
    [SKIP_LIST_PATH]:
      "apps/mobile/node_modules/\n    gate-suite artifact; never tracked content.\n",
  });
  const skipped = verifySkippedPaths(
    root,
    '7:07AM DBG skipping directory: global allowlist path=apps/mobile/node_modules',
  );
  assert.deepEqual(skipped.map(({ path }) => path), ["apps/mobile/node_modules"]);
});

test("a quoted skip line with spaces is covered by a spaced entry", (t) => {
  const root = tempDir(t, "scan-secrets-skip-list-");
  writeTree(root, {
    [SKIP_LIST_PATH]:
      "sub dir/inner.go.mod\n    default allowlist skip.\n",
  });
  const skipped = verifySkippedPaths(
    root,
    '7:07AM DBG skipping file: global allowlist path="sub dir/inner.go.mod"',
  );
  assert.deepEqual(skipped.map(({ path }) => path), ["sub dir/inner.go.mod"]);
});

test("parseSkipList fails closed on malformed entries", () => {
  for (const [text, message] of [
    ["go.mod", /gitleaks-skip-list: entry 'go\.mod' has no indented reason line/],
    ["    orphan reason\n", /reason line before any path line/],
    ["/absolute\n    reason\n", /without '\.\.'/],
    ["a/../b\n    reason\n", /without '\.\.'/],
    ["go.mod\n    reason\ngo.mod\n    reason\n", /duplicate entry/],
    ["go.mod\n   \n", /entry 'go\.mod' has no indented reason line/],
  ]) {
    const { errors } = parseSkipList(text);
    assert.ok(
      errors.some((error) => message.test(error)),
      `${JSON.stringify(text)}: expected ${message}, got ${JSON.stringify(errors)}`,
    );
  }
});

test("verifySkippedPaths passes when every skip is reviewed", (t) => {
  const root = tempDir(t, "scan-secrets-skip-list-");
  writeTree(root, {
    [SKIP_LIST_PATH]: "node_modules/\n    gate-suite artifact; never tracked content.\n",
  });
  const skipped = verifySkippedPaths(root, "7:07AM DBG skipping directory: global allowlist path=node_modules");
  assert.deepEqual(skipped.map(({ path }) => path), ["node_modules"]);
});

test("verifySkippedPaths fails on a path missing from the reviewed list", (t) => {
  const root = tempDir(t, "scan-secrets-skip-list-");
  writeTree(root, {
    [SKIP_LIST_PATH]: "go.mod\n    default allowlist skip.\n",
  });
  assert.throws(
    () =>
      verifySkippedPaths(
        root,
        "7:07AM DBG skipping binary file mime_type=application/vnd.sqlite3 path=dev.db",
      ),
    /gitleaks skipped path\(s\) missing from gitleaks-skip-list[\s\S]*dev\.db/,
  );
});

test("verifySkippedPaths fails when the reviewed list is missing", (t) => {
  const root = tempDir(t, "scan-secrets-skip-list-");
  assert.throws(
    () =>
      verifySkippedPaths(
        root,
        "7:07AM DBG skipping file: global allowlist path=go.mod",
      ),
    /gitleaks skipped 1 path\(s\) and gitleaks-skip-list does not exist/,
  );
});

test("verifySkippedPaths fails closed on an unattributable skip", (t) => {
  const root = tempDir(t, "scan-secrets-skip-list-");
  writeTree(root, { [SKIP_LIST_PATH]: "go.mod\n    reason.\n" });
  assert.throws(
    () => verifySkippedPaths(root, "7:07AM WRN skipping file: permission denied"),
    /unattributable skip/,
  );
});

test("a symlinked skip list is rejected even when its content would pass", (t) => {
  const root = tempDir(t, "scan-secrets-symlink-list-");
  const outside = join(tempDir(t, "scan-secrets-outside-"), "external-list");
  writeFileSync(outside, "node_modules\n    fabricated external review.\n");
  writeTree(root, {});
  symlinkSync(outside, join(root, SKIP_LIST_PATH));
  assert.throws(
    () =>
      verifySkippedPaths(
        root,
        "7:07AM DBG skipping directory: global allowlist path=node_modules",
      ),
    /must be a regular file in the scanned tree.*symlink/,
  );
});

test("a key gitleaks cannot read turns the scan red", (t) => {
  const cases = [
    {
      name: "a SQLite file",
      files: { "dev.db": sqliteFixture(fakeAwsKey("sqlite")) },
      skipped: "dev.db",
    },
    {
      name: "a %-prefixed PDF text file",
      files: { "docs/report.pdf": `%PDF-1.4\naws_access_key_id = ${fakeAwsKey("pdf")}\n` },
      skipped: "docs/report.pdf",
    },
    {
      name: "node_modules",
      files: {
        "node_modules/pkg/index.js": `module.exports = "${fakeAwsKey("node")}"\n`,
      },
      skipped: "node_modules",
    },
  ];
  for (const { name, files, skipped: path } of cases) {
    const root = tempDir(t, "scan-secrets-skip-");
    writeTree(root, files);
    const { findings, skipError } = scanDirectory({
      gitleaks: gitleaks(),
      dir: root,
      config: configPath,
    });
    assert.ok(
      skipError !== undefined &&
        new RegExp(`gitleaks skipped[\\s\\S]*${path.replaceAll(".", "\\.")}`).test(
          skipError.message,
        ),
      `${name}: expected the scan to fail naming ${path}`,
    );
    assert.deepEqual(findings, [], `${name}: a skipped key is not a finding`);
  }
});

test("findings survive a failed skip verification", (t) => {
  const root = tempDir(t, "scan-secrets-both-");
  const key = fakeAwsKey("both");
  writeTree(root, {
    "internal/api/fixture_test.go": awsFixture(key),
    "docs/adr/.gitkeep": "",
  });
  const { findings, skipped, skipError } = scanDirectory({
    gitleaks: gitleaks(),
    dir: root,
    config: configPath,
  });
  assert.deepEqual(
    findings.map(({ File }) => File),
    ["internal/api/fixture_test.go"],
  );
  assert.equal(skipped, undefined);
  assert.match(skipError.message, /docs\/adr\/\.gitkeep/);
});

test("a reviewed skip keeps the scan green and reports the count", (t) => {
  const root = tempDir(t, "scan-secrets-skip-reviewed-");
  writeTree(root, {
    [SKIP_LIST_PATH]:
      "node_modules/\n    gate-suite artifact; never tracked content.\n",
    "node_modules/pkg/index.js": `module.exports = "${fakeAwsKey("reviewed")}"\n`,
  });
  const { findings, skipped } = scanDirectory({
    gitleaks: gitleaks(),
    dir: root,
    config: configPath,
  });
  assert.deepEqual(findings, []);
  assert.deepEqual(skipped.map(({ path }) => path), ["node_modules"]);
});

test("renderReport reports reviewed skip counts", () => {
  const report = renderReport([
    {
      label: "Tree `HEAD` export (2 files)",
      findings: [],
      skipped: [{ path: "go.mod", detail: "skipping file: global allowlist" }],
    },
    { label: "Commits `aaaaaaa..bbbbbbb`", findings: [] },
  ]);
  assert.match(report, /\| Scan \| Findings \| Skipped \|/);
  assert.match(report, /\| Tree `HEAD` export \(2 files\) \| 0 \| 1 \|/);
  assert.match(report, /\| Commits `aaaaaaa\.\.bbbbbbb` \| 0 \| - \|/);
});

test("main fails on an unreviewed skip and passes once it is reviewed", async (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "README.md": "clean\n", "docs/adr/.gitkeep": "" });
  commitAll(repo, "empty placeholder");
  copyFileSync(configPath, join(repo, CONFIG_PATH));

  const lines = [];
  const code = await main([`--gitleaks=${gitleaks()}`], {
    repoRoot: repo,
    log: (line) => lines.push(line),
  });
  assert.equal(code, 1);
  assert.ok(
    lines.some((line) => /docs\/adr\/\.gitkeep/.test(line) && /gitleaks skipped/.test(line)),
    lines.join("\n"),
  );

  writeTree(repo, {
    [SKIP_LIST_PATH]: [
      ".gitleaks.toml",
      "    The scanner's own config; gitleaks' default allowlist skips its path.",
      "docs/adr/.gitkeep",
      "    empty placeholder; zero bytes hold nothing.",
    ].join("\n"),
  });
  commitAll(repo, "review the gitkeep");
  const reviewedLines = [];
  const reviewedCode = await main([`--gitleaks=${gitleaks()}`], {
    repoRoot: repo,
    log: (line) => reviewedLines.push(line),
  });
  assert.equal(reviewedCode, 0);
  assert.ok(
    reviewedLines.some((line) =>
      /gitleaks skipped 2 path\(s\); all reviewed in gitleaks-skip-list/.test(line),
    ),
    reviewedLines.join("\n"),
  );
});

test("main --dir scans a directory and reports reviewed skips", async (t) => {
  const root = tempDir(t, "scan-secrets-main-dir-");
  writeTree(root, {
    "README.md": "clean\n",
    "docs/adr/.gitkeep": "",
    [SKIP_LIST_PATH]:
      "docs/adr/.gitkeep\n    empty placeholder; zero bytes hold nothing.\n",
  });
  const lines = [];
  const code = await main([`--dir=${root}`, `--gitleaks=${gitleaks()}`], {
    repoRoot,
    log: (line) => lines.push(line),
  });
  assert.equal(code, 0);
  assert.ok(
    lines.some((line) =>
      /^scan-secrets: Directory `.+`: 0 finding\(s\)$/.test(line),
    ),
    lines.join("\n"),
  );
  assert.ok(
    lines.some((line) =>
      /gitleaks skipped 1 path\(s\); all reviewed in gitleaks-skip-list/.test(line),
    ),
    lines.join("\n"),
  );
});

test("a lockfile credential added and removed again is caught in commit history", (t) => {
  const repo = initRepo(t);
  writeTree(repo, { "README.md": "fixture\n" });
  commitAll(repo, "base");
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const digest = createHash("sha256").update("commit-pat").digest();
  const pat = `ghp_${Array.from({ length: 36 }, (_, i) => alphabet[digest[i % 32] % 32]).join("")}`;
  writeTree(repo, {
    "package-lock.json": JSON.stringify({
      name: "fixture",
      packages: { "node_modules/pkg": { resolved: "https://registry.example/pkg.tgz" } },
      note: pat,
    }),
    "nested dir/package-lock.json": JSON.stringify({ note: pat }),
    "we\tird/package-lock.json": JSON.stringify({ note: pat }),
  });
  commitAll(repo, "add a lockfile with a credential");
  rmSync(join(repo, "package-lock.json"));
  rmSync(join(repo, "nested dir/package-lock.json"), { force: true });
  rmSync(join(repo, "we\tird/package-lock.json"), { force: true });
  const head = commitAll(repo, "remove the lockfile");
  copyFileSync(configPath, join(repo, CONFIG_PATH));

  // The HEAD tree holds no lockfile, so only the commit scan can see it.
  const tree = scanTree({
    gitleaks: gitleaks(),
    repoRoot: repo,
    rev: "HEAD",
    config: configPath,
  });
  assert.deepEqual(tree.findings, []);

  const commits = scanCommits({
    gitleaks: gitleaks(),
    repoRoot: repo,
    logOpts: `${git(repo, "rev-list", "--max-parents=0", "HEAD")}..${head}`,
    label: "fixture range",
    config: configPath,
  });
  const blobFindings = commits.findings.filter(
    ({ RuleID }) => RuleID === "github-pat",
  );
  assert.equal(blobFindings.length, 2, JSON.stringify(blobFindings.map(({ File }) => File)));
  const rootFinding = blobFindings.find(({ File }) =>
    File.startsWith("package-lock.json (blob "),
  );
  assert.ok(rootFinding, JSON.stringify(blobFindings.map(({ File }) => File)));
  const sharedFinding = blobFindings.find(({ File }) =>
    File.startsWith("nested dir/package-lock.json"),
  );
  assert.match(
    sharedFinding.File,
    /^nested dir\/package-lock\.json, we\tird\/package-lock\.json \(blob [0-9a-f]{12}\)$/,
  );
});

test("Windows resolves gitleaks through the PowerShell dispatcher", (t) => {
  if (spawnSync("pwsh", ["-NoProfile", "-Command", "exit 0"]).error) {
    t.skip("pwsh is not installed");
    return;
  }
  assert.equal(resolveGitleaks(repoRoot, "win32"), gitleaks());
});
