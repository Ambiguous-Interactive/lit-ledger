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
  parseSignoffTrailers,
  pullCommitQuery,
  pullQuery,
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

test("parseSignoffTrailers reads the trailer block, tolerating key case and spacing", () => {
  assert.deepEqual(
    parseSignoffTrailers(
      `Work\n\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\n`,
    ),
    [{ name: AUTHOR.name, email: AUTHOR.email }],
  );
  assert.deepEqual(
    parseSignoffTrailers(`Work\n\nsigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>`),
    [{ name: AUTHOR.name, email: AUTHOR.email }],
  );
  assert.deepEqual(
    parseSignoffTrailers(
      `Work\n\nSIGNED-OFF-BY:\t  ${AUTHOR.name} <${AUTHOR.email}>  `,
    ),
    [{ name: AUTHOR.name, email: AUTHOR.email }],
  );
  assert.deepEqual(
    parseSignoffTrailers("Work\n\nSigned-off-by:Jane <jane@example.invalid>"),
    [{ name: "Jane", email: "jane@example.invalid" }],
  );
  // Every trailer in the block is collected, in order.
  assert.deepEqual(
    parseSignoffTrailers(
      `Work\n\nSigned-off-by: Old <old@example.invalid>\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>`,
    ),
    [
      { name: "Old", email: "old@example.invalid" },
      { name: AUTHOR.name, email: AUTHOR.email },
    ],
  );
  // CRLF bodies parse like LF bodies.
  assert.deepEqual(
    parseSignoffTrailers(
      `Work\r\n\r\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\r\n`,
    ),
    [{ name: AUTHOR.name, email: AUTHOR.email }],
  );
});

test("parseSignoffTrailers ignores sign-off lines outside the final paragraph", () => {
  // Body prose (even a well-formed trailer line) is not a certification
  // when a later paragraph follows it.
  assert.deepEqual(
    parseSignoffTrailers(
      `Work\n\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\n\nNotes on the fix.\n`,
    ),
    [],
  );
  // Only the final paragraph is the trailer block; trailing blank lines do
  // not create one.
  assert.deepEqual(parseSignoffTrailers("Just a message, no trailer\n"), []);
  assert.deepEqual(parseSignoffTrailers(""), []);
  assert.deepEqual(parseSignoffTrailers(undefined), []);
  assert.deepEqual(parseSignoffTrailers("Signed-off-by: just a name"), [
    { name: "just a name", email: "" },
  ]);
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
    /no Signed-off-by trailer matches the commit author "Jane Doe <jane@example.invalid>" \(found: John Doe <jane@example.invalid>\)/,
  );
  assert.match(
    commitViolation(
      commit({
        message: "Fix\n\nSigned-off-by: Jane Doe <john@example.invalid>",
      }),
    ),
    /no Signed-off-by trailer matches the commit author/,
  );
  // Exact means case-included: a case-derailed email is not the author.
  assert.match(
    commitViolation(
      commit({
        message: "Fix\n\nSigned-off-by: Jane Doe <JANE@EXAMPLE.INVALID>",
      }),
    ),
    /no Signed-off-by trailer matches the commit author/,
  );
  assert.equal(
    commitViolation(commit({ message: "Fix\n\nSigned-off-by: just a name" })),
    'malformed Signed-off-by trailer (expected "Name <email>")',
  );
});

test("any trailer in the block matching the author passes, even with later co-signers", () => {
  // A maintainer appending a trailer (`git commit --amend -s`, `git
  // cherry-pick -s`) must not invalidate the author's own certification.
  assert.equal(
    commitViolation(
      commit({
        message: `Fix\n\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\nSigned-off-by: Maintainer <maintainer@example.invalid>`,
      }),
    ),
    undefined,
  );
  // The author's trailer anywhere in the block counts, not just the last.
  assert.equal(
    commitViolation(
      commit({
        message: `Fix\n\nSigned-off-by: Maintainer <maintainer@example.invalid>\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>`,
      }),
    ),
    undefined,
  );
  // A prose line in an earlier paragraph is not a certification even when
  // the trailer block later carries someone else's sign-off.
  assert.match(
    commitViolation(
      commit({
        message: `Fix\n\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\n\nCo-authored-by examples below.\n\nSigned-off-by: Maintainer <maintainer@example.invalid>`,
      }),
    ),
    /no Signed-off-by trailer matches the commit author/,
  );
});

test("verified bot commits are exempt whether signed or not; a bot-shaped email is not", () => {
  const bot = commit({
    authorName: "dependabot[bot]",
    authorEmail: "49699333+dependabot[bot]@users.noreply.github.com",
    message: "Bump vite from 5 to 6\n",
    authorIsBot: true,
  });
  assert.equal(commitViolation(bot), undefined);
  assert.deepEqual(evaluateSignoffs([bot]), { ok: true, violations: [] });
  // The API mode exempts only GitHub's verified identity: the same commit
  // WITHOUT the verified flag (a contributor-controlled bot-shaped email)
  // violates the policy.
  assert.match(
    commitViolation({ ...bot, authorIsBot: undefined }),
    /missing Signed-off-by trailer/,
  );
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
    authorIsBot: true,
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
  assert.match(result.violations[1].reason, /no Signed-off-by trailer matches/);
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

// A fetch stub that answers the pull request endpoint (its `commits` count)
// and hands the given pages to the commits endpoint in order.
const pullStub = ({ commits, pages }) => {
  const requested = [];
  const fetchImpl = async (url) => {
    requested.push(String(url));
    if (String(url) === pullQuery({ apiBase: DEFAULT_API_BASE, repository: "octo/hello-world", pr: "7" })) {
      return { ok: true, status: 200, statusText: "OK", json: async () => ({ commits }) };
    }
    const page = Number(new URL(url).searchParams.get("page"));
    return {
      ok: true,
      status: 200,
      statusText: "OK",
      json: async () => pages[page - 1] ?? [],
    };
  };
  return { requested, fetchImpl };
};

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
  const { requested, fetchImpl } = pullStub({ commits: 101, pages });
  const run = await runCheck(["--pr=7", "--repo=octo/hello-world"], {
    env: {},
    fetchImpl,
  });
  assert.equal(run.code, 1);
  assert.deepEqual(requested, [
    pullQuery({ apiBase: DEFAULT_API_BASE, repository: "octo/hello-world", pr: "7" }),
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
    /sha-3 John Doe <john@example.invalid>: no Signed-off-by trailer matches the commit author "John Doe <john@example.invalid>" \(found: John Doe <jane@example.invalid>\)/,
  );
});

test("--pr mode refuses a verdict when the API returned fewer commits than the pull request reports", async () => {
  // The commits endpoint caps its results; a short page alone does not
  // prove completeness, so the pull request's own count is the authority.
  const signedMessage = `work\n\nSigned-off-by: ${AUTHOR.name} <${AUTHOR.email}>\n`;
  const pages = [
    Array.from({ length: 100 }, (_, index) => ({
      sha: `signed-${index}`,
      commit: { author: { ...AUTHOR }, message: signedMessage },
    })),
    Array.from({ length: 100 }, (_, index) => ({
      sha: `signed-more-${index}`,
      commit: { author: { ...AUTHOR }, message: signedMessage },
    })),
    Array.from({ length: 50 }, (_, index) => ({
      sha: `signed-rest-${index}`,
      commit: { author: { ...AUTHOR }, message: signedMessage },
    })),
    [],
  ];
  const { fetchImpl } = pullStub({ commits: 300, pages });
  const run = await runCheck(["--pr=7", "--repo=octo/hello-world"], {
    env: {},
    fetchImpl,
  });
  assert.equal(run.code, 2);
  assert.match(
    run.err,
    /reports 300 commits but the commits API returned 250.*refuses a verdict over an incomplete list/s,
  );
});

test("--pr mode exempts only GitHub-verified bot authors", async () => {
  const pages = [
    [
      {
        sha: "verified-bot",
        author: { login: "dependabot[bot]", type: "Bot" },
        commit: {
          author: {
            name: "dependabot[bot]",
            email: "49699333+dependabot[bot]@users.noreply.github.com",
          },
          message: "Bump vite from 5 to 6\n",
        },
      },
      {
        // A contributor-controlled author email shaped like a bot's never
        // exempts the commit: only the verified identity does.
        sha: "forged-email",
        author: { login: "attacker", type: "User" },
        commit: {
          author: {
            name: "attacker",
            email: "attacker[bot]@users.noreply.github.com",
          },
          message: "Hostile change\n",
        },
      },
    ],
  ];
  const { fetchImpl } = pullStub({ commits: 2, pages });
  const run = await runCheck(["--pr=7", "--repo=octo/hello-world"], {
    env: {},
    fetchImpl,
  });
  assert.equal(run.code, 1);
  assert.match(run.err, /forged-email/);
  assert.doesNotMatch(run.err, /verified-bot/);
});

test("--pr mode falls back to GITHUB_REPOSITORY and env API overrides", async () => {
  const requested = [];
  const fetchImpl = async (url) => {
    requested.push(String(url));
    if (String(url) === pullQuery({ apiBase: "https://github.example.invalid/api", repository: "octo/hello-world", pr: "42" })) {
      return { ok: true, status: 200, statusText: "OK", json: async () => ({ commits: 0 }) };
    }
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
    pullQuery({
      apiBase: "https://github.example.invalid/api",
      repository: "octo/hello-world",
      pr: "42",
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
