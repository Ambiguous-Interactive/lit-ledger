#!/usr/bin/env node
// Tests for scripts/check-dco-signoff.mjs.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  DEFAULT_API_BASE,
  commitsFromGitLog,
  commitViolation,
  evaluateSignoffs,
  fetchPullCommits,
  formatAuthor,
  isBotAuthor,
  main,
  parseArgs,
  parseSignedOffBy,
  pullCommitQuery,
} from "./check-dco-signoff.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const scriptPath = join(repoRoot, "scripts", "check-dco-signoff.mjs");

const AUTHOR = { name: "Jane Doe", email: "jane@example.invalid" };

const commit = (overrides = {}) => ({
  sha: "abc1234def5678",
  authorName: AUTHOR.name,
  authorEmail: AUTHOR.email,
  message: `Fix the thing\n\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\n`,
  ...overrides,
});

// Fixtures live under the OS temp dir, outside the repo, so an interrupted
// run cannot poison preflights.
const tempDir = (t, prefix) => {
  const dir = mkdtempSync(join(tmpdir(), prefix));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
};

const git = (cwd, ...args) => {
  const result = spawnSync("git", args, { cwd, encoding: "utf8" });
  assert.equal(result.status, 0, `git ${args.join(" ")}: ${result.stderr}`);
  return result.stdout.trim();
};

const initRepo = (t) => {
  const dir = tempDir(t, "dco-signoff-repo-");
  git(dir, "init", "--quiet", "--initial-branch=main");
  git(dir, "config", "user.email", AUTHOR.email);
  git(dir, "config", "user.name", AUTHOR.name);
  git(dir, "config", "commit.gpgsign", "false");
  git(dir, "commit", "--quiet", "--allow-empty", "-m", "base");
  return dir;
};

// An empty commit carries only its message, which is all the gate reads.
const commitIn = (dir, message, { sign = false, author } = {}) => {
  const args = [
    "commit",
    "--quiet",
    "--allow-empty",
    "-m",
    message,
    ...(sign ? ["-s"] : []),
    ...(author ? ["--author", author] : []),
  ];
  git(dir, ...args);
  return git(dir, "rev-parse", "HEAD");
};

const runCheck = async (args = [], deps = {}) => {
  const out = [];
  const err = [];
  const code = await main(args, {
    log: (line) => out.push(line),
    error: (line) => err.push(line),
    ...deps,
  });
  return { code, out: out.join("\n"), err: err.join("\n") };
};

// --- Pure helpers -----------------------------------------------------------

test("parseSignedOffBy reads the last trailer, tolerating key case and spacing", () => {
  assert.deepEqual(
    parseSignedOffBy(
      `Work\n\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\n`,
    ),
    { name: AUTHOR.name, email: AUTHOR.email },
  );
  assert.deepEqual(
    parseSignedOffBy(`Work\n\nsigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>`),
    { name: AUTHOR.name, email: AUTHOR.email },
  );
  assert.deepEqual(
    parseSignedOffBy(
      `Work\n\nSIGNED-OFF-BY:\t  ${AUTHOR.name} <${AUTHOR.email}>  `,
    ),
    { name: AUTHOR.name, email: AUTHOR.email },
  );
  assert.deepEqual(
    parseSignedOffBy("Work\n\nSigned-off-by:Jane <jane@example.invalid>"),
    { name: "Jane", email: "jane@example.invalid" },
  );
  // The most recent trailer is the contributor's latest certification.
  assert.deepEqual(
    parseSignedOffBy(
      `Work\n\nSigned-off-by: Old <old@example.invalid>\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>`,
    ),
    { name: AUTHOR.name, email: AUTHOR.email },
  );
  // CRLF bodies parse like LF bodies.
  assert.deepEqual(
    parseSignedOffBy(
      `Work\r\n\r\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\r\n`,
    ),
    { name: AUTHOR.name, email: AUTHOR.email },
  );
});

test("parseSignedOffBy reports absence and email-less trailers", () => {
  assert.equal(parseSignedOffBy("Just a message, no trailer\n"), undefined);
  assert.equal(parseSignedOffBy(""), undefined);
  assert.equal(parseSignedOffBy(undefined), undefined);
  assert.deepEqual(parseSignedOffBy("Signed-off-by: just a name"), {
    name: "just a name",
    email: "",
  });
});

test("isBotAuthor exempts exactly the GitHub bot identities", () => {
  for (const email of [
    "dependabot[bot]@users.noreply.github.com",
    "49699333+dependabot[bot]@users.noreply.github.com",
    " renovate[bot]@users.noreply.github.com ",
  ]) {
    assert.equal(isBotAuthor(email), true, email);
  }
  for (const email of [
    "jane@users.noreply.github.com",
    "jane[bot]@example.invalid",
    "jane@example.invalid",
    "bot@users.noreply.github.com",
    "",
    undefined,
  ]) {
    assert.equal(isBotAuthor(email), false, email);
  }
});

test("a signed commit passes and an unsigned one fails", () => {
  assert.equal(commitViolation(commit()), undefined);
  assert.deepEqual(evaluateSignoffs([commit()]), {
    ok: true,
    violations: [],
  });
  assert.equal(
    commitViolation(commit({ message: "Fix the thing\n" })),
    "missing Signed-off-by trailer",
  );
});

test("a trailer naming or mailing someone else fails with the exact mismatch", () => {
  assert.match(
    commitViolation(
      commit({
        message: "Fix\n\nSigned-off-by: John Doe <jane@example.invalid>",
      }),
    ),
    /Signed-off-by name "John Doe" does not match commit author "Jane Doe"/,
  );
  assert.match(
    commitViolation(
      commit({
        message: "Fix\n\nSigned-off-by: Jane Doe <john@example.invalid>",
      }),
    ),
    /Signed-off-by email "john@example.invalid" does not match commit author "jane@example.invalid"/,
  );
  // Exact means case-included: a case-derailed email is not the author.
  assert.match(
    commitViolation(
      commit({
        message: "Fix\n\nSigned-off-by: Jane Doe <JANE@EXAMPLE.INVALID>",
      }),
    ),
    /does not match commit author/,
  );
  assert.equal(
    commitViolation(commit({ message: "Fix\n\nSigned-off-by: just a name" })),
    'malformed Signed-off-by trailer (expected "Name <email>")',
  );
});

test("bot commits are exempt whether signed or not", () => {
  const bot = commit({
    authorName: "dependabot[bot]",
    authorEmail: "49699333+dependabot[bot]@users.noreply.github.com",
    message: "Bump vite from 5 to 6\n",
  });
  assert.equal(commitViolation(bot), undefined);
  assert.deepEqual(evaluateSignoffs([bot]), { ok: true, violations: [] });
});

test("mixed commits report every violation and keep the passing ones quiet", () => {
  const unsigned = commit({
    sha: "aaaa1111",
    message: "First fix\n",
  });
  const signed = commit({ sha: "bbbb2222" });
  const bot = commit({
    sha: "cccc3333",
    authorName: "dependabot[bot]",
    authorEmail: "dependabot[bot]@users.noreply.github.com",
    message: "Bump\n",
  });
  const renamed = commit({
    sha: "dddd4444",
    message: "Fix\n\nSigned-off-by: Someone Else <jane@example.invalid>",
  });
  const result = evaluateSignoffs([unsigned, signed, bot, renamed]);
  assert.equal(result.ok, false);
  assert.deepEqual(
    result.violations.map((violation) => violation.sha),
    ["aaaa1111", "dddd4444"],
  );
  assert.match(result.violations[0].reason, /missing Signed-off-by/);
  assert.match(result.violations[1].reason, /name "Someone Else"/);
  assert.deepEqual(formatAuthor(unsigned), "Jane Doe <jane@example.invalid>");
});

test("an empty commit list passes", () => {
  assert.deepEqual(evaluateSignoffs([]), { ok: true, violations: [] });
});

// --- The CLI on fixture repositories (no network) ---------------------------

test("a fully signed range exits 0", async (t) => {
  const dir = initRepo(t);
  const base = git(dir, "rev-parse", "HEAD");
  const head = commitIn(dir, "Signed work\n", { sign: true });
  const run = await runCheck([
    `--base=${base}`,
    `--head=${head}`,
    `--git=${dir}`,
  ]);
  assert.equal(run.code, 0);
  assert.match(run.out, /all 1 commit\(s\)/);
  assert.match(run.out, /bot commits are exempt/);
});

test("an unsigned commit in the range exits 1 and names the sha and reason", async (t) => {
  const dir = initRepo(t);
  const base = git(dir, "rev-parse", "HEAD");
  commitIn(dir, "Signed work\n", { sign: true });
  const unsigned = commitIn(dir, "Unsigned work\n");
  const run = await runCheck([
    `--base=${base}`,
    `--head=${unsigned}`,
    `--git=${dir}`,
  ]);
  assert.equal(run.code, 1);
  assert.match(run.err, /1 of 2 commit\(s\)/);
  assert.match(
    run.err,
    new RegExp(
      `${unsigned} Jane Doe <jane@example.invalid>: missing Signed-off-by trailer`,
    ),
  );
  assert.match(run.err, /git rebase --signoff/);
});

test("a bot-authored unsigned commit in the range passes", async (t) => {
  const dir = initRepo(t);
  const base = git(dir, "rev-parse", "HEAD");
  const head = commitIn(dir, "Bump dependency\n", {
    author:
      "dependabot[bot] <49699333+dependabot[bot]@users.noreply.github.com>",
  });
  const run = await runCheck([
    `--base=${base}`,
    `--head=${head}`,
    `--git=${dir}`,
  ]);
  assert.equal(run.code, 0);
  assert.equal(commitsFromGitLog({ gitRoot: dir, base, head }).length, 1);
});

test("an unreadable range is an environment error, not a pass", async (t) => {
  const dir = initRepo(t);
  const run = await runCheck([
    "--base=definitely-not-a-commit",
    "--head=HEAD",
    `--git=${dir}`,
  ]);
  assert.equal(run.code, 2);
  assert.match(run.err, /git log definitely-not-a-commit..HEAD failed/);
});

test("no pull request context is the documented no-op pass", async () => {
  const run = await runCheck([]);
  assert.equal(run.code, 0);
  assert.match(run.out, /no pull request context/);
});

test("--pr mode fails closed on an API error", async () => {
  const run = await runCheck(["--pr=7", "--repo=octo/hello-world"], {
    env: {},
    fetchImpl: async () => ({
      ok: false,
      status: 403,
      statusText: "Forbidden",
    }),
  });
  assert.equal(run.code, 2);
  assert.match(run.err, /HTTP 403 Forbidden/);
});

test("--pr mode paginates the commits API and evaluates each page", async () => {
  // A full first page is what sends the fetcher to page 2.
  const signedMessage = `work\n\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\n`;
  const pages = [
    Array.from({ length: 100 }, (_, index) => ({
      sha: `signed-${index}`,
      commit: { author: { ...AUTHOR }, message: signedMessage },
    })),
    [
      {
        sha: "sha-3",
        commit: {
          author: { name: "John Doe", email: "john@example.invalid" },
          message: "c\n\nSigned-off-by: John Doe <jane@example.invalid>\n",
        },
      },
    ],
  ];
  const requested = [];
  const fetchImpl = async (url) => {
    requested.push(String(url));
    const page = Number(new URL(url).searchParams.get("page"));
    return {
      ok: true,
      status: 200,
      statusText: "OK",
      json: async () => pages[page - 1],
    };
  };
  const run = await runCheck(["--pr=7", "--repo=octo/hello-world"], {
    env: {},
    fetchImpl,
  });
  assert.equal(run.code, 1);
  assert.deepEqual(requested, [
    pullCommitQuery({
      apiBase: DEFAULT_API_BASE,
      repository: "octo/hello-world",
      pr: "7",
      page: 1,
    }),
    pullCommitQuery({
      apiBase: DEFAULT_API_BASE,
      repository: "octo/hello-world",
      pr: "7",
      page: 2,
    }),
  ]);
  assert.match(
    run.err,
    /sha-3 John Doe <john@example.invalid>: Signed-off-by email "jane@example.invalid" does not match commit author "john@example.invalid"/,
  );
});

test("--pr mode falls back to GITHUB_REPOSITORY and env API overrides", async () => {
  const requested = [];
  const fetchImpl = async (url) => {
    requested.push(String(url));
    return { ok: true, status: 200, statusText: "OK", json: async () => [] };
  };
  const run = await runCheck(["--pr=42"], {
    env: {
      GITHUB_REPOSITORY: "octo/hello-world",
      GITHUB_API_URL: "https://github.example.invalid/api",
      GITHUB_TOKEN: "token-from-env",
    },
    fetchImpl,
  });
  assert.equal(run.code, 0);
  assert.equal(
    requested[0],
    pullCommitQuery({
      apiBase: "https://github.example.invalid/api",
      repository: "octo/hello-world",
      pr: "42",
      page: 1,
    }),
  );
});

test("--pr mode with an empty PR number (a non-pull_request event) no-ops", async () => {
  const fetchImpl = async () => {
    throw new Error("must not touch the network");
  };
  const run = await runCheck(["--pr="], { env: {}, fetchImpl });
  assert.equal(run.code, 0);
  assert.match(run.out, /nothing to check/);
});

test("--pr mode without any repository fails closed", async () => {
  const run = await runCheck(["--pr=7"], {
    env: {},
    fetchImpl: async () => {
      throw new Error("must not touch the network");
    },
  });
  assert.equal(run.code, 2);
  assert.match(run.err, /no repository to query/);
});

// --- Argument handling ------------------------------------------------------

test("parseArgs accepts the documented flags", () => {
  assert.deepEqual(parseArgs([]), {});
  assert.deepEqual(parseArgs(["--pr="]), {});
  assert.deepEqual(parseArgs(["--pr=42"]), { pr: "42" });
  assert.deepEqual(parseArgs(["--pr=42", "--repo=octo/hello-world"]), {
    pr: "42",
    repo: "octo/hello-world",
  });
  assert.deepEqual(
    parseArgs(["--base=abc123", "--head=HEAD", "--git=/tmp/repo"]),
    { base: "abc123", head: "HEAD", git: "/tmp/repo" },
  );
  assert.deepEqual(parseArgs(["--api=https://gh.example.invalid/api"]), {
    api: "https://gh.example.invalid/api",
  });
  assert.deepEqual(parseArgs(["--help"]), { help: true });
});

test("parseArgs rejects bad pull request numbers, repositories and modes", () => {
  for (const [argv, want] of [
    [["--pr"], /unknown argument --pr\b/],
    [["--pr=latest"], /--pr must be a pull request number/],
    [["--repo=octo"], /--repo must be OWNER\/NAME/],
    [["--pr=1", "--base=abc"], /one mode, not both/],
    [["--pr=1", "--head=HEAD"], /one mode, not both/],
    [["--base=abc"], /together; give both or neither/],
    [["--head=HEAD"], /together; give both or neither/],
    [["--frobnicate"], /unknown argument --frobnicate/],
  ]) {
    assert.throws(() => parseArgs(argv), want, argv.join(" "));
  }
});

// --- The real process (exit codes are the gate's interface) -----------------

test("the CLI process exits 2 on usage errors and 0 with no context", () => {
  const noContext = spawnSync("node", [scriptPath, "--pr="], {
    encoding: "utf8",
  });
  assert.equal(noContext.status, 0);
  assert.match(noContext.stdout, /no pull request context/);
  const usage = spawnSync(
    "node",
    [scriptPath, "--pr=1", "--base=abc", "--head=HEAD"],
    { encoding: "utf8" },
  );
  assert.equal(usage.status, 2);
  assert.match(usage.stderr, /one mode, not both/);
});
