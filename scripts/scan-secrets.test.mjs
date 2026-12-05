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
  writeFileSync,
} from "node:fs";
import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  CONFIG_PATH,
  commitRangeFromEvent,
  findIgnoreFiles,
  main,
  parseArgs,
  renderReport,
  resolveGitleaks,
  scanCommits,
  scanDirectory,
  scanTree,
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
  const findings = scanFiles(t, {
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
  const findings = scanFiles(t, {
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
  const findings = scanFiles(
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
    const findings = scanFiles(t, { [path]: content, [moved]: content }).filter(
      ({ RuleID }) => RuleID === rule,
    );
    assert.ok(
      findings.length > 0,
      `${path}: the allowlist matches nothing; delete it`,
    );
    assert.deepEqual(
      [...new Set(findings.map(({ File }) => File))],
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

test("Windows resolves gitleaks through the PowerShell dispatcher", (t) => {
  if (spawnSync("pwsh", ["-NoProfile", "-Command", "exit 0"]).error) {
    t.skip("pwsh is not installed");
    return;
  }
  assert.equal(resolveGitleaks(repoRoot, "win32"), gitleaks());
});
