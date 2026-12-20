#!/usr/bin/env node
// Shrink-only gate for the OpenAPI undocumented-route allowlist (#8).
//
// internal/api/testdata/openapi-undocumented-routes.txt lists registered
// /api routes that docs/openapi.yaml does not document yet, under the
// shrink-only policy its header states: documenting a route deletes its
// line, and a new route ships with its OpenAPI operation instead of an
// allowlist line. TestRegisteredAPIRoutesAreDocumented refuses a stale
// entry or a wrong "# Count:" line, but a PR under test can edit any
// in-repo check, so no in-repo test can refuse an ADDED line. This gate
// diffs the file against a revision the PR cannot rewrite — the event's
// base commit in CI (BASE_SHA, selected in the gate step's env) or HEAD^
// on a push, where a squash merge makes each merge one commit — and fails
// when the head allowlist holds an entry line the base lacks.
//
// Exit codes: 0 no entry line was added, 1 entry lines were added, 2 bad
// arguments or a git failure (a diff the gate cannot read must fail it,
// not pass it, the way scan-secrets fails on an unreadable blob).
import { spawnSync } from "node:child_process";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

export const ALLOWLIST_PATH =
  "internal/api/testdata/openapi-undocumented-routes.txt";
export const DEFAULT_BASE = "HEAD^";

const HELP = `Usage: check-openapi-allowlist-shrink-only.mjs [--base=TREE-ISH] [--file=PATH]

Fails when the git diff against --base (default ${DEFAULT_BASE}) leaves the
OpenAPI undocumented-route allowlist holding an entry line the base lacks.
Deleting lines, editing comments (including "# Count:") and no-op diffs
pass; a file that is new relative to the base adds every entry it holds.

  --base=TREE-ISH  the revision the allowlist must have shrunk from; an
                   empty value falls back to the default, so a CI event
                   without a base commit can pass "" through
  --file=PATH      the allowlist path relative to the repository root
                   (default ${ALLOWLIST_PATH})

Exit codes:
  0  the allowlist did not grow
  1  the head allowlist holds added entry lines
  2  argument or git error
`;

class UsageError extends Error {}

export const parseArgs = (argv) => {
  const options = {};
  for (const arg of argv) {
    if (arg === "--help" || arg === "-h") {
      options.help = true;
      continue;
    }
    const match = /^--(base|file)=(.*)$/s.exec(arg);
    if (!match) throw new UsageError(`unknown argument ${arg}\n${HELP}`);
    const [, key, value] = match;
    if (key === "file") {
      if (value === "") throw new UsageError("--file needs a value");
      options.file = value;
      continue;
    }
    // An empty --base= is the push-event shape of the CI wiring: fall back
    // to the default rather than failing the run.
    if (value.trim() === "") continue;
    if (!/^[^\s-]\S*$/.test(value)) {
      throw new UsageError(
        `--base must be a revision such as a commit sha or ${DEFAULT_BASE}, got ${value}\n${HELP}`,
      );
    }
    options.base = value;
  }
  return options;
};

// An allowlist line is an entry when it holds anything but a comment or a
// blank. The classification is intentionally loose: entries are documented
// as "METHOD /api/path", but anything else a contributor plants must fail
// the gate too. Comments start with "#" wherever the "#" sits, so the
// header's "# Count:" line is a comment like the rest.
export const classifyLine = (line) => {
  const text = line.replace(/\r$/, "").trim();
  if (text === "") return "blank";
  if (text.startsWith("#")) return "comment";
  return "entry";
};

// Collects the entry lines of a unified diff, split into added and removed.
// Only lines inside @@ hunks are candidates, so the file-header block
// ("new file mode", "--- /dev/null", "+++ b/...") can never contribute an
// entry and an added line that itself begins with "+++" can never read as
// a header.
export const diffEntries = (diffText) => {
  const added = [];
  const removed = [];
  let inHunk = false;
  for (const line of diffText.split("\n")) {
    if (line.startsWith("diff --git")) {
      inHunk = false;
      continue;
    }
    if (line.startsWith("@@")) {
      inHunk = true;
      continue;
    }
    if (!inHunk) continue;
    if (line.startsWith("+") || line.startsWith("-")) {
      const content = line.slice(1).replace(/\r$/, "");
      if (classifyLine(content) === "entry") {
        (line.startsWith("+") ? added : removed).push(content);
      }
    }
  }
  return { added, removed };
};

// The entry lines the head allowlist holds beyond the base: added entries
// net of identical removed ones. A line the diff both removes and adds —
// a reorder, or an end-of-file newline flip — is not a line the head holds
// beyond the base, while a surplus copy is growth, so the net is counted
// per occurrence. Sorted for a stable diagnostic.
export const netAddedEntries = (diffText) => {
  const { added, removed } = diffEntries(diffText);
  const surplus = new Map();
  for (const entry of added) {
    surplus.set(entry, (surplus.get(entry) ?? 0) + 1);
  }
  for (const entry of removed) {
    surplus.set(entry, (surplus.get(entry) ?? 0) - 1);
  }
  const net = [];
  for (const [entry, count] of surplus) {
    for (let copies = 0; copies < count; copies += 1) net.push(entry);
  }
  return net.sort();
};

export const evaluateDiff = (diffText) => {
  const added = netAddedEntries(diffText);
  return { ok: added.length === 0, added };
};

const defaultRepoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

// git diff <base> -- <file> compares the base tree with the working tree,
// which in CI is exactly the commit under test.
const runGitDiff = ({ repoRoot, base, file }) => {
  const result = spawnSync("git", ["diff", base, "--", file], {
    cwd: repoRoot,
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
  });
  if (result.error) {
    throw new Error(
      `git diff ${base} -- ${file} could not run: ${result.error.message}`,
    );
  }
  if (result.status !== 0) {
    // A base the clone cannot resolve (a shallow checkout, a typo) must
    // fail the gate rather than diff to an empty pass.
    throw new Error(
      `git diff ${base} -- ${file} failed (exit ${result.status}):\n${result.stderr.trim()}`,
    );
  }
  return result.stdout;
};

export const main = async (
  argv = cliArgs(),
  { repoRoot = defaultRepoRoot, log = console.log, error = console.error } = {},
) => {
  let options;
  try {
    options = parseArgs(argv);
  } catch (err) {
    error(`check-openapi-allowlist-shrink-only: ${err.message}`);
    return 2;
  }
  if (options.help) {
    log(HELP);
    return 0;
  }
  const base = options.base ?? DEFAULT_BASE;
  const file = options.file ?? ALLOWLIST_PATH;
  let result;
  try {
    result = evaluateDiff(runGitDiff({ repoRoot, base, file }));
  } catch (err) {
    error(`check-openapi-allowlist-shrink-only: ${err.message}`);
    return 2;
  }
  if (result.ok) {
    log(
      `check-openapi-allowlist-shrink-only: no allowlist line was added since ${base}; the shrink-only policy holds for ${file}`,
    );
    return 0;
  }
  error(
    [
      `check-openapi-allowlist-shrink-only: ${result.added.length} allowlist line(s) added since ${base} in ${file}.`,
      "The undocumented-route allowlist is shrink-only: document the route in docs/openapi.yaml and delete its line here; never add one. Added lines:",
      ...result.added.map((entry) => `  + ${entry}`),
    ].join("\n"),
  );
  return 1;
};

if (isMainModule(import.meta.url)) {
  process.exitCode = await main();
}
