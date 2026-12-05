#!/usr/bin/env node
// Secret-scan gate: runs gitleaks (pinned in scripts/tools/registry.json)
// with .gitleaks.toml over
//   - a `git archive` export of a revision (--tree, default HEAD): exactly
//     the files a public export would hold, without history; and
//   - a commit range (--commits=<base>..<head>, or --commits=event to read
//     the range from the GitHub Actions event): secrets added and then
//     removed inside a branch never reach the tree but stay in history.
//
// Exit codes: 0 no findings, 1 findings or a scan error, 2 bad arguments.
//
// Output never includes secret material: findings print as file, line,
// rule and commit only, because CI logs and the step summary are public
// once the repository is.
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

export const CONFIG_PATH = ".gitleaks.toml";
// gitleaks exits with this code when it finds leaks. Any other non-zero
// code is a scanner error, so the two cannot be confused.
const LEAKS_EXIT_CODE = 77;
const COMMIT_ID = /^[0-9a-f]{40}(?:[0-9a-f]{24})?$/;
const ZERO_COMMIT = /^0+$/;
const IGNORE_FILE = ".gitleaksignore";

const defaultRepoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

// Flags shared by every scan.
// --ignore-gitleaks-allow: inline allow comments would skip a finding
//   without a reason; exceptions live in .gitleaks.toml.
// --max-decode-depth: look inside base64, hex and percent encodings. 5 is
//   gitleaks 8.30's default (its README still says 0); pinning it keeps an
//   upstream default change from weakening the gate.
// --max-archive-depth: look inside .zip and .tar fixtures; the default, 0,
//   skips them. gitleaks picks archives by extension, so it does not open
//   .epub files.
const scanFlags = (config, ignoreDir) => [
  `--config=${config}`,
  `--gitleaks-ignore-path=${ignoreDir}`,
  "--ignore-gitleaks-allow",
  "--max-decode-depth=5",
  "--max-archive-depth=2",
  "--no-banner",
  "--redact=100",
  `--exit-code=${LEAKS_EXIT_CODE}`,
  "--report-format=json",
];

const usage =
  "usage: node scripts/scan-secrets.mjs [--tree=<rev> | --dir=<path>] [--commits=<base>..<head> | --commits=event] [--report=<file.md>] [--gitleaks=<path>]";

export const parseArgs = (argv) => {
  const options = {};
  for (const arg of argv) {
    const match = /^--(tree|dir|commits|report|gitleaks)=(.*)$/s.exec(arg);
    if (!match) throw new Error(`unknown argument ${arg}\n${usage}`);
    const [, key, value] = match;
    if (value === "") throw new Error(`--${key} needs a value`);
    options[key] = value;
  }
  if (options.tree !== undefined && options.dir !== undefined) {
    throw new Error("--tree and --dir cannot be combined");
  }
  if (options.tree !== undefined && !/^[^\s-]\S*$/.test(options.tree)) {
    throw new Error(`--tree must be a revision, got ${options.tree}`);
  }
  if (
    options.commits !== undefined &&
    options.commits !== "event" &&
    !/^[^\s-]\S*$/.test(options.commits)
  ) {
    throw new Error(
      `--commits must be a revision range such as origin/main..HEAD, got ${options.commits}`,
    );
  }
  if (
    options.tree === undefined &&
    options.dir === undefined &&
    options.commits === undefined
  ) {
    options.tree = "HEAD";
  }
  return options;
};

const commitId = (value, what) => {
  if (typeof value !== "string" || !COMMIT_ID.test(value)) {
    throw new Error(`${what} SHA is not a commit id: ${String(value)}`);
  }
  return value;
};

const short = (sha) => sha.slice(0, 7);

// The commits a CI run must scan, from the event payload.
export const commitRangeFromEvent = (eventName, payload) => {
  let base;
  let head;
  switch (eventName) {
    case "pull_request":
      base = commitId(payload?.pull_request?.base?.sha, "pull_request base");
      head = commitId(payload?.pull_request?.head?.sha, "pull_request head");
      break;
    case "merge_group":
      base = commitId(payload?.merge_group?.base_sha, "merge_group base");
      head = commitId(payload?.merge_group?.head_sha, "merge_group head");
      break;
    case "push":
      head = commitId(payload?.after, "push after");
      // A push that creates the branch has no base, so scan everything
      // the tip reaches; a key added earlier and removed at the tip is
      // still in the pushed history.
      if (ZERO_COMMIT.test(payload?.before ?? "")) {
        return { logOpts: head, label: `${short(head)} and its history` };
      }
      base = commitId(payload?.before, "push before");
      break;
    default:
      throw new Error(`no commit range for event ${eventName}`);
  }
  return {
    logOpts: `${base}..${head}`,
    label: `${short(base)}..${short(head)}`,
  };
};

const walk = (root, dir = root, found = []) => {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) walk(root, path, found);
    else if (entry.isFile() || entry.isSymbolicLink()) {
      found.push(relative(root, path).split("\\").join("/"));
    }
  }
  return found;
};

export const findIgnoreFiles = (root) =>
  walk(root).filter(
    (path) => path === IGNORE_FILE || path.endsWith(`/${IGNORE_FILE}`),
  );

const refuseIgnoreFiles = (paths) => {
  if (paths.length > 0) {
    throw new Error(
      `${paths.join(", ")}: ${IGNORE_FILE} suppresses findings without a reason; add a scoped [[allowlists]] entry to ${CONFIG_PATH} instead`,
    );
  }
};

const run = (command, args, options = {}) => {
  const result = spawnSync(command, args, {
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
    ...options,
  });
  if (result.error) {
    throw new Error(`${command} ${args.join(" ")}: ${result.error.message}`);
  }
  return result;
};

// Windows runs the PowerShell dispatcher (PowerShell 7+), as
// scripts/install-hooks.mjs does; elsewhere the bash one. The PowerShell
// dispatcher writes its progress to stdout too, so the path is the last
// line.
export const resolveGitleaks = (
  repoRoot = defaultRepoRoot,
  platform = process.platform,
) => {
  const [shell, args] =
    platform === "win32"
      ? [
          "pwsh",
          [
            "-NoProfile",
            "-NonInteractive",
            "-File",
            join(repoRoot, "scripts/tools/tool-dispatch.ps1"),
          ],
        ]
      : ["bash", [join(repoRoot, "scripts/tools/tool-dispatch.sh")]];
  const result = run(shell, [...args, "path", "gitleaks"], {
    stdio: ["ignore", "pipe", "inherit"],
  });
  const path = result.stdout.trim().split(/\r?\n/).at(-1)?.trim() ?? "";
  if (result.status !== 0 || path === "") {
    throw new Error(
      `tool-dispatch could not resolve gitleaks with ${shell} (exit ${result.status})`,
    );
  }
  return path;
};

// Runs one gitleaks scan and returns its findings. Throws when gitleaks
// fails, or when its exit code and report disagree.
const runGitleaks = ({ gitleaks, args, cwd, config }) => {
  const scratch = mkdtempSync(join(tmpdir(), "scan-secrets-"));
  try {
    const report = join(scratch, "report.json");
    const ignoreDir = join(scratch, "no-ignore");
    mkdirSync(ignoreDir);
    const result = run(
      gitleaks,
      [...args, ...scanFlags(config, ignoreDir), `--report-path=${report}`],
      { cwd, stdio: ["ignore", "pipe", "pipe"] },
    );
    let findings;
    try {
      findings = JSON.parse(readFileSync(report, "utf8"));
    } catch {
      findings = undefined;
    }
    const expected =
      result.status === 0
        ? Array.isArray(findings) && findings.length === 0
        : result.status === LEAKS_EXIT_CODE &&
          Array.isArray(findings) &&
          findings.length > 0;
    if (!expected) {
      throw new Error(
        `gitleaks ${args[0]} failed (exit ${result.status}):\n${result.stderr.trim()}`,
      );
    }
    return findings;
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
};

export const scanDirectory = ({ gitleaks, dir, config }) => {
  refuseIgnoreFiles(findIgnoreFiles(dir));
  return runGitleaks({ gitleaks, args: ["dir", "."], cwd: dir, config });
};

export const scanTree = ({ gitleaks, repoRoot, rev, config }) => {
  const scratch = mkdtempSync(join(tmpdir(), "scan-secrets-export-"));
  try {
    const archive = join(scratch, "export.tar");
    const tree = join(scratch, "tree");
    const exported = run(
      "git",
      ["archive", "--format=tar", `--output=${archive}`, rev],
      { cwd: repoRoot },
    );
    if (exported.status !== 0) {
      throw new Error(`git archive ${rev} failed:\n${exported.stderr.trim()}`);
    }
    mkdirSync(tree);
    const extracted = run("tar", ["-xf", archive, "-C", tree]);
    if (extracted.status !== 0) {
      throw new Error(
        `tar could not extract the export:\n${extracted.stderr.trim()}`,
      );
    }
    const files = walk(tree).length;
    if (files === 0) throw new Error(`the export of ${rev} holds no files`);
    const findings = scanDirectory({ gitleaks, dir: tree, config });
    return {
      label: `Tree \`${rev}\` export (${files} ${files === 1 ? "file" : "files"})`,
      findings,
    };
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
};

// gitleaks scans zero commits and passes when the range names a commit the
// clone lacks (a shallow checkout, say), so git resolves the range first.
// A CI event always pushes at least one commit, so minCommits is 1 there.
//
// gitleaks reads `git log -p -U0 <log-opts>`. By default git prints no diff
// for a merge commit, and "Binary files differ" for content with NUL bytes
// or a -diff/binary attribute, so a key added there and removed later
// would never be read. --text prints binary content, and
// --diff-merges=first-parent diffs each merge against its first parent, so
// everything a merge brings in is read. remerge printed nothing for a
// merge with three or more parents.
const HISTORY_LOG_OPTS = "--text --diff-merges=first-parent";

export const scanCommits = ({
  gitleaks,
  repoRoot,
  logOpts,
  label,
  config,
  minCommits = 0,
}) => {
  if (existsSync(join(repoRoot, IGNORE_FILE))) refuseIgnoreFiles([IGNORE_FILE]);
  const counted = run("git", ["rev-list", "--count", ...logOpts.split(" ")], {
    cwd: repoRoot,
  });
  if (counted.status !== 0) {
    throw new Error(
      `git cannot resolve ${logOpts}; fetch full history (fetch-depth: 0):\n${counted.stderr.trim()}`,
    );
  }
  const commits = Number(counted.stdout.trim());
  if (commits < minCommits) {
    throw new Error(
      `${logOpts} holds ${commits} commits; expected at least ${minCommits}`,
    );
  }
  const findings = runGitleaks({
    gitleaks,
    args: ["git", ".", `--log-opts=${HISTORY_LOG_OPTS} ${logOpts}`],
    cwd: repoRoot,
    config,
  });
  return {
    label: `Commits \`${label}\` (${commits} ${commits === 1 ? "commit" : "commits"})`,
    findings,
  };
};

const location = (finding) => `${finding.File}:${finding.StartLine}`;

// Markdown for the job summary. Deliberately omits Secret, Match and Line.
export const renderReport = (scans) => {
  const lines = [
    "## Secret scan",
    "",
    "| Scan | Findings |",
    "| --- | ---: |",
    ...scans.map(({ label, findings }) => `| ${label} | ${findings.length} |`),
  ];
  const all = scans.flatMap(({ label, findings }) =>
    findings.map((finding) => ({ label, finding })),
  );
  if (all.length > 0) {
    lines.push(
      "",
      "| Scan | Location | Rule | Commit |",
      "| --- | --- | --- | --- |",
      ...all.map(
        ({ label, finding }) =>
          `| ${label} | \`${location(finding)}\` | ${finding.RuleID} | ${finding.Commit ? short(finding.Commit) : "-"} |`,
      ),
      "",
      "Remove each credential and rotate it; a pushed secret stays in the branch history until the branch is rewritten.",
      `If a finding is a test fixture, add an [[allowlists]] entry to ${CONFIG_PATH} that names its rule, path and exact value, with a reason.`,
    );
  }
  return `${lines.join("\n")}\n`;
};

export const main = async (
  argv = cliArgs(),
  { repoRoot = defaultRepoRoot, env = process.env, log = console.log } = {},
) => {
  let options;
  try {
    options = parseArgs(argv);
  } catch (error) {
    log(`scan-secrets: ${error.message}`);
    return 2;
  }
  const scans = [];
  let failed = false;
  try {
    const gitleaks = options.gitleaks ?? resolveGitleaks(repoRoot);
    const config = join(repoRoot, CONFIG_PATH);
    if (options.tree !== undefined) {
      scans.push(scanTree({ gitleaks, repoRoot, rev: options.tree, config }));
    }
    if (options.dir !== undefined) {
      const dir = resolve(options.dir);
      scans.push({
        label: `Directory \`${options.dir}\``,
        findings: scanDirectory({ gitleaks, dir, config }),
      });
    }
    if (options.commits !== undefined) {
      const range =
        options.commits === "event"
          ? {
              ...commitRangeFromEvent(
                env.GITHUB_EVENT_NAME,
                JSON.parse(readFileSync(env.GITHUB_EVENT_PATH, "utf8")),
              ),
              minCommits: 1,
            }
          : { logOpts: options.commits, label: options.commits };
      scans.push(scanCommits({ gitleaks, repoRoot, config, ...range }));
    }
  } catch (error) {
    log(`scan-secrets: ${error.message}`);
    failed = true;
  }
  for (const { label, findings } of scans) {
    log(`scan-secrets: ${label}: ${findings.length} finding(s)`);
    for (const finding of findings) {
      const commit = finding.Commit ? ` (${short(finding.Commit)})` : "";
      log(`  ${location(finding)} ${finding.RuleID}${commit}`);
    }
  }
  if (options.report !== undefined) {
    writeFileSync(options.report, renderReport(scans));
  }
  const total = scans.reduce((sum, { findings }) => sum + findings.length, 0);
  return failed || total > 0 ? 1 : 0;
};

if (isMainModule(import.meta.url)) {
  process.exitCode = await main();
}
