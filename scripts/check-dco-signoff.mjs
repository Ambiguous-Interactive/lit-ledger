#!/usr/bin/env node
// DCO sign-off gate for pull request commits (#5).
//
// CONTRIBUTING.md asks every contributor to certify the Developer
// Certificate of Origin 1.1 with a `Signed-off-by:` trailer (`git commit
// -s`) and states there is no CLA. Nothing verified that until now. This
// check reads a pull request's commits and fails when none of them
// carries a `Signed-off-by:` trailer whose name and email exactly match
// the commit author, or when the only trailers carry no `<email>` at
// all. Only the message's final paragraph — git's trailer block — is
// parsed, so a sign-off line quoted in body prose certifies nothing.
// Exact, case-included matching is deliberate: `git commit -s` copies the
// author identity into the trailer, so a mismatch means the trailer
// certifies someone other than the person who wrote the change.
//
// Recorded deviation beyond the issue text — GitHub bot commits are
// exempt. Bots cannot sign the DCO: there is no legal identity behind the
// account to certify with, so a required trailer would block every
// automated dependency and security PR indefinitely, and the ecosystem's
// DCO checks exempt the same accounts. In API mode the exemption
// requires GitHub's VERIFIED author identity (the commit's associated
// account reports `type: "Bot"`); a contributor-controlled author email
// shaped like a bot's never exempts anything. Only the git-range mode —
// fixtures and the checker's bootstrap window, where no API exists —
// falls back to the `...[bot]@users.noreply.github.com` email shape.
//
// Fork safety / trust model: on a pull_request event the checked-out
// merge ref contains PR-controlled code, so CI must not execute this
// checkout's copy of the script with the workflow GITHUB_TOKEN. The
// `dco-signoff` job extracts this file from the event's BASE revision
// (`git archive | tar`, the mechanism the OpenAPI shrink gate arms) and
// runs only that base-owned copy, pointed at the PR by number through
// step env. A PR cannot weaken the checker that judges it, and the
// checker executes nothing from the PR — it reads commit metadata through
// the GitHub API only. While the base revision predates this checker
// (its own landing window), the job falls back to the PR's copy run
// WITHOUT any token, in git-range mode over the merge ref's second
// parent; that window ends once the checker is on the default branch.
// Events without a pull request (push, merge_group) pass as a documented
// no-op: squash merges and merge-queue merge commits are GitHub-authored
// and cannot carry contributor sign-offs, and the source commits were
// already checked while the PR was open.
//
// Exit codes: 0 every checked commit is signed (or there was nothing to
// check), 1 at least one commit violates the policy, 2 usage or
// environment error — an API or git failure must fail the gate, never
// read as a pass.
import { spawnSync } from "node:child_process";
import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

export const DEFAULT_API_BASE = "https://api.github.com";
export const PER_PAGE = 100;
// A PR larger than 5000 commits would page forever against a hostile or
// misbehaving API; refusing at the cap fails the gate instead of spinning.
export const MAX_PAGES = 50;

const HELP = `Usage: check-dco-signoff.mjs [--pr=NUMBER] [--repo=OWNER/NAME]
                         [--api=URL] [--base=SHA --head=SHA] [--git=PATH]

Fails when a commit in the checked range has no Signed-off-by trailer
block entry matching its author. GitHub bot commits are exempt: bots
cannot sign the DCO. API mode exempts only GitHub-verified bot authors;
git-range mode (fixtures) falls back to the bot-shaped noreply email.

  --pr=NUMBER      check the commits of that pull request, fetched from the
                   GitHub API with GITHUB_TOKEN (or GH_TOKEN); the empty
                   value a non-pull_request CI event passes is a documented
                   no-op pass, so the job always reports a verdict
  --repo=OWNER/NAME the repository the pull request lives in (default:
                   the GITHUB_REPOSITORY environment variable)
  --api=URL        the GitHub API base (default: GITHUB_API_URL, then
                   GH_API, then ${DEFAULT_API_BASE})
  --base=SHA --head=SHA  check the local git range base..head instead of
                   the API (fixtures and local testing; no network)
  --git=PATH       the repository the git range is read in (default: the
                   working directory)

Exit codes:
  0  every commit is signed, or no pull request context was given
  1  at least one commit violates the sign-off policy
  2  usage or environment error (a failed lookup is 2, never a pass)
`;

class UsageError extends Error {}

export const parseArgs = (argv) => {
  const options = {};
  for (const arg of argv) {
    if (arg === "--help" || arg === "-h") {
      options.help = true;
      continue;
    }
    const match = /^--(pr|repo|api|base|head|git)=(.*)$/s.exec(arg);
    if (!match) throw new UsageError(`unknown argument ${arg}\n${HELP}`);
    const [, key, value] = match;
    // An empty --pr= is the non-pull_request CI shape: fall through to the
    // documented no-op rather than failing the run.
    if (value.trim() === "") continue;
    if (key === "pr" && !/^\d+$/.test(value)) {
      throw new UsageError(`--pr must be a pull request number, got ${value}`);
    }
    if (key === "repo" && !/^[\w.-]+\/[\w.-]+$/.test(value)) {
      throw new UsageError(
        `--repo must be OWNER/NAME such as octo/hello-world, got ${value}`,
      );
    }
    options[key] = value;
  }
  if (options.pr !== undefined && (options.base || options.head)) {
    throw new UsageError(
      "--pr checks a pull request through the API; --base/--head check a\nlocal git range. Give one mode, not both.\n" +
        HELP,
    );
  }
  if (Boolean(options.base) !== Boolean(options.head)) {
    throw new UsageError(
      "--base and --head select a git range together; give both or neither\n" +
        HELP,
    );
  }
  return options;
};

// The commit's sign-off trailers, parsed from the message's final
// paragraph — git's trailer block, where `git commit -s` appends. Only
// that block counts: a `Signed-off-by:` line in body prose, or in an
// earlier paragraph, certifies nothing. Every trailer line in the block
// is collected and a commit passes when ANY of them matches the author,
// so a maintainer's later `git commit --amend -s` never invalidates the
// author's own certification. The KEY is matched case-insensitively with
// optional whitespace after the colon — git and the DCO app accept those
// spellings — while the VALUE comparison stays exact.
export const parseSignoffTrailers = (message) => {
  const lines = String(message ?? "")
    .replace(/\r\n?/g, "\n")
    .split("\n");
  let end = lines.length;
  while (end > 0 && lines[end - 1].trim() === "") end -= 1;
  let start = end;
  while (start > 0 && lines[start - 1].trim() !== "") start -= 1;
  const trailers = [];
  for (let index = start; index < end; index += 1) {
    const match = /^signed-off-by:[ \t]*(.+?)[ \t]*$/i.exec(lines[index]);
    if (!match) continue;
    const withEmail = /^(.*)<([^<>]*)>$/.exec(match[1]);
    trailers.push(
      withEmail
        ? { name: withEmail[1].trim(), email: withEmail[2].trim() }
        : { name: match[1].trim(), email: "" },
    );
  }
  return trailers;
};

// Git-mode identity heuristic: GitHub renders App-authored commits with a
// noreply email whose local part ends in "[bot]", optionally behind a
// numeric namespacing prefix (`49699333+dependabot[bot]@...`). Commit
// metadata alone cannot prove the account is a bot, so the API mode never
// uses this — it exempts only GitHub-verified bot authors (see
// fetchPullCommits). The heuristic serves the git-range mode that
// fixtures and the checker's bootstrap window run in, where no API is
// available.
export const isBotAuthor = (authorEmail) => {
  const email = String(authorEmail ?? "")
    .trim()
    .toLowerCase();
  const at = email.lastIndexOf("@");
  if (at === -1) return false;
  return (
    email.slice(at + 1) === "users.noreply.github.com" &&
    email.slice(0, at).endsWith("[bot]")
  );
};

export const formatAuthor = (commit) =>
  `${commit.authorName ?? ""} <${commit.authorEmail ?? ""}>`;

// The reason one commit violates the policy, or undefined when it passes:
// a verified bot author, or a trailer block containing a sign-off whose
// name and email equal the author's.
export const commitViolation = (commit) => {
  if (commit.authorIsBot === true) return undefined;
  const trailers = parseSignoffTrailers(commit.message);
  if (trailers.length === 0) return "missing Signed-off-by trailer";
  const matches = trailers.some(
    (trailer) =>
      trailer.email !== "" &&
      trailer.name === commit.authorName &&
      trailer.email === commit.authorEmail,
  );
  if (matches) return undefined;
  if (trailers.every((trailer) => trailer.email === "")) {
    return 'malformed Signed-off-by trailer (expected "Name <email>")';
  }
  const found = trailers
    .map((trailer) => `${trailer.name} <${trailer.email}>`)
    .join(", ");
  return `no Signed-off-by trailer matches the commit author ${JSON.stringify(formatAuthor(commit))} (found: ${found})`;
};

// The pure core: commit descriptors in, violations out. A descriptor is
// { sha, authorName, authorEmail, message }.
export const evaluateSignoffs = (commits) => {
  const violations = [];
  for (const commit of commits ?? []) {
    const reason = commitViolation(commit);
    if (reason) {
      violations.push({
        sha: commit.sha ?? "?",
        author: formatAuthor(commit),
        reason,
      });
    }
  }
  return { ok: violations.length === 0, violations };
};

// One record per commit: sha, author name, author email, full body, framed
// by unit and record separators a commit message cannot practically carry.
const GIT_LOG_FORMAT = ["%H", "%an", "%ae", "%B"].join("%x1f") + "%x1e";

export const commitsFromGitLog = ({ gitRoot, base, head }) => {
  const result = spawnSync(
    "git",
    ["log", `--format=${GIT_LOG_FORMAT}`, `${base}..${head}`],
    { cwd: gitRoot, encoding: "utf8", maxBuffer: 64 * 1024 * 1024 },
  );
  if (result.error) {
    throw new Error(`git log could not run: ${result.error.message}`);
  }
  if (result.status !== 0) {
    throw new Error(
      `git log ${base}..${head} failed (exit ${result.status}):\n${result.stderr.trim()}`,
    );
  }
  return result.stdout
    .split("\x1e")
    .filter((record) => record.trim() !== "")
    .map((record) => {
      const [sha, authorName, authorEmail, ...message] = record.split("\x1f");
      return {
        sha,
        authorName,
        authorEmail,
        // Git metadata cannot verify the account behind the commit, so the
        // email heuristic marks the exemption here; the API mode replaces
        // it with GitHub's verified author identity.
        authorIsBot: isBotAuthor(authorEmail),
        message: message.join("\x1f").replace(/^\n/, ""),
      };
    });
};

export const pullCommitQuery = ({ apiBase, repository, pr, page }) =>
  `${apiBase}/repos/${repository}/pulls/${pr}/commits?per_page=${PER_PAGE}&page=${page}`;

export const pullQuery = ({ apiBase, repository, pr }) =>
  `${apiBase}/repos/${repository}/pulls/${pr}`;

// The commit descriptors of a pull request, following pagination until a
// short page ends the list. Accepts `fetchImpl` so tests never touch the
// network.
//
// Completeness: the commits endpoint caps what it returns (250 commits)
// regardless of pagination, so a short page alone does not prove the end
// of the list. The pull request's `commits` count is fetched first and the
// verdict is refused (exit 2, never a pass) unless every reported commit
// came back — a gate that cannot see all commits must fail, not guess.
//
// Bot identity: the API's associated `author` object is GitHub's verified
// account for the commit, so `type === "Bot"` is the only exemption
// signal here. A contributor-controlled author email shaped like a bot's
// never exempts a commit on this path.
export const fetchPullCommits = async ({
  pr,
  repository,
  apiBase = DEFAULT_API_BASE,
  token,
  fetchImpl = fetch,
  maxPages = MAX_PAGES,
}) => {
  const commits = [];
  const headers = {
    Accept: "application/vnd.github+json",
    "X-GitHub-Api-Version": "2022-11-28",
  };
  if (token) headers.Authorization = `Bearer ${token}`;
  const pullUrl = pullQuery({ apiBase, repository, pr });
  const pullResponse = await fetchImpl(pullUrl, { headers });
  if (!pullResponse.ok) {
    throw new Error(
      `GET ${pullUrl} failed with HTTP ${pullResponse.status} ${pullResponse.statusText}`,
    );
  }
  const pull = await pullResponse.json();
  const expectedCommits = pull?.commits;
  if (!Number.isInteger(expectedCommits) || expectedCommits < 0) {
    throw new Error(
      `GET ${pullUrl} returned no usable commits count; refusing an incomplete verdict`,
    );
  }
  for (let page = 1; page <= maxPages; page += 1) {
    const url = pullCommitQuery({ apiBase, repository, pr, page });
    const response = await fetchImpl(url, { headers });
    if (!response.ok) {
      throw new Error(
        `GET ${url} failed with HTTP ${response.status} ${response.statusText}`,
      );
    }
    const batch = await response.json();
    if (!Array.isArray(batch)) {
      throw new Error(`GET ${url} returned a non-array payload`);
    }
    for (const entry of batch) {
      commits.push({
        sha: entry.sha,
        authorName: entry.commit?.author?.name,
        authorEmail: entry.commit?.author?.email,
        authorIsBot: entry.author?.type === "Bot",
        message: entry.commit?.message,
      });
    }
    if (commits.length >= expectedCommits) return commits;
    if (batch.length < PER_PAGE) break;
  }
  if (commits.length < expectedCommits) {
    throw new Error(
      `pull request #${pr} reports ${expectedCommits} commits but the commits API returned ${commits.length}; the endpoint caps its results, and the gate refuses a verdict over an incomplete list`,
    );
  }
  return commits;
};

const report = (result, { commits, label, log, error }) => {
  if (result.ok) {
    log(
      `check-dco-signoff: all ${commits.length} commit(s) in ${label} carry a Signed-off-by trailer matching their author (GitHub bot commits are exempt)`,
    );
    return 0;
  }
  error(
    [
      `check-dco-signoff: ${result.violations.length} of ${commits.length} commit(s) in ${label} violate the DCO policy.`,
      "CONTRIBUTING.md requires every commit to certify the Developer Certificate of Origin with a",
      "`Signed-off-by:` trailer matching its author (sign off with `git commit -s`; bots are exempt).",
      ...result.violations.map(
        (violation) =>
          `  ${violation.sha} ${violation.author}: ${violation.reason}`,
      ),
      "To add the missing sign-offs, run `git rebase --signoff <base>` and force-push the branch.",
    ].join("\n"),
  );
  return 1;
};

const defaultGitRoot = () => process.cwd();

export const main = async (
  argv = cliArgs(),
  {
    log = console.log,
    error = console.error,
    env = process.env,
    fetchImpl = fetch,
  } = {},
) => {
  let options;
  try {
    options = parseArgs(argv);
  } catch (err) {
    error(`check-dco-signoff: ${err.message}`);
    return 2;
  }
  if (options.help) {
    log(HELP);
    return 0;
  }
  try {
    if (options.pr !== undefined) {
      const repository = options.repo ?? env.GITHUB_REPOSITORY;
      if (!repository || !/^[\w.-]+\/[\w.-]+$/.test(repository)) {
        throw new Error(
          `no repository to query: pass --repo=OWNER/NAME or set GITHUB_REPOSITORY, got ${JSON.stringify(repository ?? null)}`,
        );
      }
      const apiBase =
        options.api ?? env.GITHUB_API_URL ?? env.GH_API ?? DEFAULT_API_BASE;
      const token = env.GITHUB_TOKEN ?? env.GH_TOKEN;
      const commits = await fetchPullCommits({
        pr: options.pr,
        repository,
        apiBase,
        token,
        fetchImpl,
      });
      return report(evaluateSignoffs(commits), {
        commits,
        label: `pull request #${options.pr}`,
        log,
        error,
      });
    }
    if (options.base !== undefined) {
      const commits = commitsFromGitLog({
        gitRoot: options.git ?? defaultGitRoot(),
        base: options.base,
        head: options.head,
      });
      return report(evaluateSignoffs(commits), {
        commits,
        label: `${options.base}..${options.head}`,
        log,
        error,
      });
    }
    // No pull request and no range: the push and merge_group events yield
    // an empty --pr= from the workflow's step env. Their squash and
    // merge-queue commits are GitHub-authored and cannot carry contributor
    // sign-offs, and the source commits were checked while the PR was
    // open, so the documented verdict is a pass. The job still reports it.
    log(
      "check-dco-signoff: no pull request context (--pr is empty); nothing to check — passing. Pull request commits are checked by pull_request events.",
    );
    return 0;
  } catch (err) {
    error(`check-dco-signoff: ${err.message}`);
    return 2;
  }
};

if (isMainModule(import.meta.url)) {
  process.exitCode = await main();
}
