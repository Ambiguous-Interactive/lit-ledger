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
//
// Tree and directory scans also fail closed on files gitleaks never
// reads (the default config's global allowlist, binary content, empty
// files): each skipped path must be covered by a reasoned entry in
// gitleaks-skip-list in the scanned tree (O6b, #396).
import {
  existsSync,
  lstatSync,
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
// The reviewed skip list (O6b, #396): gitleaks never reads some files —
// the default config's global allowlist skips whole paths, the type
// sniffer skips binary content, empty files carry nothing to scan — so a
// key planted there would produce zero findings. Every path gitleaks
// reports as skipped must be covered by a reasoned entry in this file,
// which lives in the scanned tree itself: the public export carries its
// own reviewed copy, and the --tree scan reads it from the extracted
// archive.
export const SKIP_LIST_PATH = "gitleaks-skip-list";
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

// The skip-enumeration scan (O6b, #396) reads which paths gitleaks does
// NOT read, from --log-level=debug output. It must not use trace: trace
// prints allowlisted finding values even with --redact. Debug also prints
// every decoded segment ("segment found"), which with the gate's decode
// depth of 5 is gigabytes of file content — so the enumeration scan runs
// with decoding off. File-level skips do not depend on the decode depth
// (gitleaks decides allowlist, binary, empty, symlink and archive skips
// before decoding), so the enumerated skips match the gate scan's.
// --exit-code=0 keeps findings (the gate scan reports those) from
// reading as an enumeration error.
const skipEnumFlags = (config, ignoreDir) => [
  `--config=${config}`,
  `--gitleaks-ignore-path=${ignoreDir}`,
  "--ignore-gitleaks-allow",
  "--max-decode-depth=0",
  "--max-archive-depth=2",
  "--no-banner",
  "--redact=100",
  "--log-level=debug",
  "--exit-code=0",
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

// Runs the skip-enumeration scan and returns its stderr. Findings are
// irrelevant here (the gate scan above reports them), so any non-zero
// exit is an enumeration error.
const runSkipEnumeration = ({ gitleaks, args, cwd, config }) => {
  const scratch = mkdtempSync(join(tmpdir(), "scan-secrets-enum-"));
  try {
    const ignoreDir = join(scratch, "no-ignore");
    mkdirSync(ignoreDir);
    const result = run(gitleaks, [...args, ...skipEnumFlags(config, ignoreDir)], {
      cwd,
      stdio: ["ignore", "ignore", "pipe"],
    });
    if (result.status !== 0) {
      throw new Error(
        `gitleaks ${args[0]} skip enumeration failed (exit ${result.status}):\n${result.stderr.trim()}`,
      );
    }
    return result.stderr;
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
};

// gitleaks 8.30.1 logs each skipped path once, with the path as a
// structured field. The pinned format (zerolog's console writer):
//
//   <time> DBG skipping binary file mime_type=application/vnd.sqlite3 path=dev.db
//   <time> DBG skipping directory: global allowlist path=node_modules
//   <time> DBG skipping file: global allowlist path="sub dir/inner.go.mod"
//   <time> DBG skipping symlink: follow symlinks disabled path=link.txt
//
// Field order varies by call site and the coloring appears even when
// stderr is a file, so the parser strips ANSI escapes, then takes the
// path field's value (quoted when it contains spaces or control
// characters) up to the next field or the end of the line. Quoted values
// use Go strconv.Quote escaping, so \t in the log is a tab byte in the
// filename and must decode back before matching a reviewed entry. A
// skipping message without a parseable path is unattributable: the gate
// fails closed on it rather than guessing what went unread.
const ANSI_ESCAPE = /\x1b\[[0-9;]*m/g;
const SKIP_MESSAGE = /\s(?:TRC|DBG|INF|WRN|ERR|FTL)\s+skipping\b/;
const PATH_FIELD = /(?:^|\s)path=(?:"((?:[^"\\]|\\.)*)"|(\S+?))(?=\s+\S+=\S|\s*$)/;

// zerolog quotes with Go strconv.Quote semantics; decode the escapes a
// filename can carry. An unknown escape stays literal, so the coverage
// check fails loudly instead of matching the wrong path.
const QUOTE_ESCAPES = {
  '"': '"',
  "\\": "\\",
  a: "\x07",
  b: "\b",
  f: "\f",
  n: "\n",
  r: "\r",
  t: "\t",
  v: "\v",
};

const decodeQuotedPath = (raw) =>
  raw.replace(
    /\\(?:(u[0-9a-fA-F]{4})|(U[0-9a-fA-F]{8})|(x[0-9a-fA-F]{2})|(.))/gs,
    (match, unicode, astral, hex, char) => {
      if (unicode !== undefined) {
        return String.fromCharCode(parseInt(unicode.slice(1), 16));
      }
      if (astral !== undefined) {
        return String.fromCodePoint(parseInt(astral.slice(1), 16));
      }
      if (hex !== undefined) {
        return String.fromCharCode(parseInt(hex.slice(1), 16));
      }
      if (char in QUOTE_ESCAPES) {
        return QUOTE_ESCAPES[char];
      }
      return match;
    },
  );

export const parseSkipLines = (stderr, platform = process.platform) => {
  const skips = [];
  const unattributable = [];
  for (const rawLine of stderr.split("\n")) {
    const line = rawLine.replace(ANSI_ESCAPE, "");
    if (!SKIP_MESSAGE.test(line)) continue;
    const match = PATH_FIELD.exec(line);
    if (!match) {
      unattributable.push(line.trim());
      continue;
    }
    const decoded =
      match[1] !== undefined ? decodeQuotedPath(match[1]) : match[2];
    // gitleaks logs native separators; reviewed entries use "/". A POSIX
    // path keeps its backslashes, so a literal backslash in a filename
    // still matches.
    const path =
      platform === "win32" ? decoded.replaceAll("\\", "/") : decoded;
    skips.push({ path, detail: line.trim() });
  }
  return { skips, unattributable };
};

// The reviewed skip list shares public-export.manifest's block format: a
// path line at column 0 (a whole directory ends with a trailing slash),
// indented reason lines under it, and comment lines. A comment starts
// with "# " (or is exactly "#"), so a path whose name begins with "#" —
// such as "#credentials" — stays reviewable as a path line.
export const parseSkipList = (text) => {
  const entries = [];
  const errors = [];
  const seen = new Set();
  let current = null;
  for (const [index, rawLine] of text.split("\n").entries()) {
    const line = rawLine.replace(/\r$/, "");
    const where = `${SKIP_LIST_PATH}:${index + 1}`;
    if (line === "" || line === "#" || line.startsWith("# ")) continue;
    if (/^\s/.test(line)) {
      const reason = line.trim();
      if (reason === "") {
        // An indented blank line records no review, so it must not
        // satisfy the reasonless check below.
        continue;
      }
      if (!current) {
        errors.push(`${where}: reason line before any path line`);
        continue;
      }
      current.reasons.push(reason);
      continue;
    }
    if (current && current.reasons.length === 0) {
      errors.push(
        `${SKIP_LIST_PATH}: entry '${current.path}' has no indented reason line`,
      );
    }
    // A column-0 line is one literal path, spaces included: gitleaks
    // quotes skipped paths that contain spaces, and a filename such as
    // "sub dir/inner.go.mod" must stay reviewable. Indented lines are
    // reason lines, so the block format stays unambiguous.
    current = { path: line, isDir: line.endsWith("/"), reasons: [] };
    if (line.startsWith("/") || line.split("/").some((part) => part === "..")) {
      errors.push(
        `${where}: entry '${line}' must be a scanned-tree-relative path without '..'`,
      );
      current = null;
      continue;
    }
    if (seen.has(line)) {
      errors.push(`${where}: duplicate entry '${line}'`);
      current = null;
      continue;
    }
    seen.add(line);
    entries.push(current);
  }
  if (current && current.reasons.length === 0) {
    errors.push(
      `${SKIP_LIST_PATH}: entry '${current.path}' has no indented reason line`,
    );
  }
  return { entries, errors };
};

// coversSkip reports whether one reviewed entry covers a skipped path.
// A directory entry covers the directory itself (gitleaks reports the
// path without a trailing slash) and everything under it; a file entry
// matches exactly, including compound archive-inner paths such as
// outer.zip!inner.zip.
const coversSkip = (entry, path) => {
  if (!entry.isDir) return entry.path === path;
  const base = entry.path.replace(/\/+$/, "");
  return path === base || path.startsWith(`${base}/`);
};

// throwMissingSkipList names the skipped paths that need review when the
// scanned tree carries no skip list to cover them.
const throwMissingSkipList = (root, skips) => {
  throw new Error(
    `gitleaks skipped ${skips.length} path(s) and ${SKIP_LIST_PATH} does not exist in the scanned tree (root ${root}) — a key there would never be read:\n` +
      skips.map(({ path }) => `  ${path}`).join("\n") +
      `\nreview every skipped path with a reasoned entry in ${SKIP_LIST_PATH}`,
  );
};

// The default allowlist skips package-lock.json, so its text is never
// secret-scanned and no reviewed entry can change that. npm ci checksums
// verify package tarballs, not the lockfile's own URLs, so the reviewed
// skip only holds while no resolved URL carries credentials: a password
// component in the userinfo (https://user:token@host) or a
// credential-bearing query parameter (?token=... , Azure SAS sig=...)
// fails the scan, and the diagnostic never prints the value.
const LOCKFILE_NAME = "package-lock.json";
const URL_USERINFO = /^[a-z][a-z0-9+.-]*:\/\/([^/@\s]*)@/i;
// A username that itself looks like a token: GitHub, GitLab, Slack and
// AWS credential shapes, or an implausibly long opaque user. A bare
// username such as git stays legal; anything with a password component
// is already rejected.
const CREDENTIAL_USERNAME =
  /(?:gh[pousr]_[A-Za-z0-9]{6,}|github_pat_[A-Za-z0-9_]{10,}|glpat-[A-Za-z0-9_-]{8,}|xox[baprs]-[A-Za-z0-9-]{5,}|AKIA[0-9A-Z]{16}|sk-[A-Za-z0-9]{16,}|[A-Za-z0-9]{40,})/;
const CREDENTIAL_QUERY_PARAM =
  /^(?:x-amz-(?:signature|credential|security-token|token)|x-goog-signature|signature|sig|googleaccessid|token|access[-_]?token|auth[-_]?token|api[-_]?key|secret[-_]?key|client[-_]?secret|secret[-_]?key|access[-_]?key|password|passwd|pwd|credential|credentials|key|auth)$/i;

// The default config's global allowlist skips package-lock.json by path,
// so the lockfile's text never reaches the rules, and no reviewed entry
// can change that. Structured checks (URLs, query parameters) cannot
// equal real secret scanning, so the scan gives the skipped content
// equivalent coverage: it copies the lockfile bytes under names the
// allowlist does not skip, runs the same rules over the copies, and maps
// the findings back onto the original paths (same bytes, so line numbers
// carry over).
const runLockfileCopies = ({ gitleaks, config, copies }) => {
  if (copies.length === 0) return [];
  const scratch = mkdtempSync(join(tmpdir(), "scan-secrets-lockfile-"));
  try {
    const originalByScanName = new Map();
    copies.forEach(({ original, content }, index) => {
      const scanName = `scan-${index}.txt`;
      writeFileSync(join(scratch, scanName), content);
      originalByScanName.set(scanName, original);
    });
    const findings = runGitleaks({
      gitleaks,
      args: ["dir", "."],
      cwd: scratch,
      config,
    });
    return findings.map((finding) => ({
      ...finding,
      File: originalByScanName.get(finding.File) ?? finding.File,
    }));
  } finally {
    rmSync(scratch, { recursive: true, force: true });
  }
};

const scanLockfiles = ({ gitleaks, dir, config }) =>
  runLockfileCopies({
    gitleaks,
    config,
    copies: walk(dir)
      .filter(
        (file) =>
          file === LOCKFILE_NAME || file.endsWith(`/${LOCKFILE_NAME}`),
      )
      .map((path) => ({
        original: path,
        content: readFileSync(join(dir, path)),
      })),
  });

// A credential added to a lockfile and removed again never reaches the
// tree scan, and the commit scan skips the path through the same global
// allowlist. Scan every distinct lockfile blob the commit range changes
// instead: git log --raw reports each changed path with its blob id, so
// a value that sat in twenty commits is scanned once, and identical
// bytes at several paths still name every path in the finding. The raw
// entry is ":<old-mode> <new-mode> <old-oid> <new-oid> <status>\t<path>"
// — tab-separated on both sides — and git C-quotes the path when it
// holds special characters.
// git C-quotes paths holding special characters with strconv.Quote-like
// escapes plus octal byte escapes.
const C_ESCAPES = {
  '"': '"',
  "\\": "\\",
  a: "\x07",
  b: "\b",
  f: "\f",
  n: "\n",
  r: "\r",
  t: "\t",
  v: "\v",
};

const decodeGitPath = (raw) => {
  if (!raw.startsWith('"') || !raw.endsWith('"')) return raw;
  return raw
    .slice(1, -1)
    .replace(
      /\\(?:(u[0-9a-fA-F]{4})|([0-7]{1,3})|(.))/gs,
      (match, unicode, octal, char) => {
        if (unicode !== undefined) {
          return String.fromCharCode(parseInt(unicode, 16));
        }
        if (octal !== undefined) {
          return String.fromCharCode(parseInt(octal, 8));
        }
        if (char in C_ESCAPES) {
          return C_ESCAPES[char];
        }
        return match;
      },
    );
};

const scanLockfileBlobs = ({ gitleaks, repoRoot, config, logOpts }) => {
  const listed = run(
    "git",
    [
      "log",
      "--raw",
      "--no-abbrev",
      "--diff-merges=first-parent",
      "--format=%x00%H",
      ...logOpts.split(" "),
    ],
    { cwd: repoRoot },
  );
  if (listed.status !== 0) {
    throw new Error(
      `git log could not list the lockfile blobs in ${logOpts}:\n${listed.stderr.trim()}`,
    );
  }
  const blobs = new Map();
  let commit = null;
  for (const line of listed.stdout.split("\n")) {
    if (line.startsWith("\0")) {
      commit = line.slice(1);
      continue;
    }
    if (!commit || !line.startsWith(":")) continue;
    const tab = line.indexOf("\t");
    if (tab === -1) continue;
    const newOid = line.slice(0, tab).split(" ")[3];
    // A deletion carries the zero oid: nothing to scan.
    if (!/^[0-9a-f]{40}$/.test(newOid) || ZERO_COMMIT.test(newOid)) continue;
    const path = decodeGitPath(line.slice(tab + 1));
    // Only blobs hold text to scan, and a directory that happens to
    // share the name must not reach the blob reader below.
    if (!path.endsWith(LOCKFILE_NAME)) continue;
    if (!blobs.has(newOid)) blobs.set(newOid, new Set());
    blobs.get(newOid).add(path);
  }
  return runLockfileCopies({
    gitleaks,
    config,
    copies: [...blobs.entries()].flatMap(([oid, paths]) => {
      const blob = run("git", ["cat-file", "blob", oid], { cwd: repoRoot });
      if (blob.status !== 0) {
        // An unreadable blob must fail the scan, not pass as an empty
        // copy that was never really read.
        throw new Error(
          `git cat-file could not read ${[...paths].join(", ")} (blob ${oid.slice(0, 12)}):\n${blob.stderr.trim()}`,
        );
      }
      // Identical lockfile bytes at several paths share one blob id and
      // one scan; the finding names every path the blob sits at.
      return [
        {
          original: `${[...paths].join(", ")} (blob ${oid.slice(0, 12)})`,
          content: blob.stdout,
        },
      ];
    }),
  });
};

export const checkLockfileCredentials = (root) => {
  const failures = [];
  for (const path of walk(root).filter(
    (file) => file === LOCKFILE_NAME || file.endsWith(`/${LOCKFILE_NAME}`),
  )) {
    let parsed;
    try {
      parsed = JSON.parse(readFileSync(join(root, path), "utf8"));
    } catch {
      // JSON.parse messages can echo a snippet of the malformed input, so
      // the diagnostic carries no error text: npm ci would fail on this
      // file too, and the value must never reach the log.
      failures.push(`${path}: cannot parse the lockfile (malformed JSON)`);
      continue;
    }
    const visit = (node) => {
      if (Array.isArray(node)) {
        node.forEach(visit);
        return;
      }
      if (node === null || typeof node !== "object") return;
      for (const [key, value] of Object.entries(node)) {
        if (typeof value !== "string" || (key !== "resolved" && key !== "url")) {
          if (value && typeof value === "object") visit(value);
          continue;
        }
        if (URL_USERINFO.test(value)) {
          const cred = URL_USERINFO.exec(value)[1];
          if (cred.includes(":")) {
            failures.push(
              `${path}: "${key}" holds a URL with a password component`,
            );
            continue;
          }
          if (CREDENTIAL_USERNAME.test(cred)) {
            failures.push(
              `${path}: "${key}" holds a credential-bearing URL username`,
            );
            continue;
          }
        }
        try {
          const url = new URL(value);
          for (const [param] of url.searchParams) {
            if (CREDENTIAL_QUERY_PARAM.test(param)) {
              failures.push(
                `${path}: "${key}" holds a credential-bearing query parameter (?${param}=...)`,
              );
              break;
            }
          }
        } catch {
          // Not an absolute URL (a file: path, say): the raw password
          // check above already applied.
        }
      }
    };
    visit(parsed);
  }
  if (failures.length > 0) {
    throw new Error(
      `credential-bearing URLs in ${LOCKFILE_NAME} — npm ci checksums do not cover the lockfile's own URLs:\n${failures.join("\n")}`,
    );
  }
};

// verifySkippedPaths turns the enumeration scan's stderr into the reviewed
// skip set. It throws when a skip is unattributable, the list is missing
// or malformed, or a skipped path is not covered, and returns the skips
// for reporting otherwise. A scan with no skips needs no list.
export const verifySkippedPaths = (root, stderr) => {
  const { skips, unattributable } = parseSkipLines(stderr);
  if (unattributable.length > 0) {
    throw new Error(
      `gitleaks reported an unattributable skip, so the gate cannot tell what went unread: ${unattributable[0]}`,
    );
  }
  if (skips.length === 0) return [];
  const listPath = join(root, SKIP_LIST_PATH);
  // The reviewed list must be part of the scanned tree itself: a symlink
  // at the root would let a `--dir` scan read an external file whose
  // entries were never part of the reviewed content.
  let stats;
  try {
    stats = lstatSync(listPath);
  } catch (error) {
    if (error?.code === "ENOENT") {
      throwMissingSkipList(root, skips);
    }
    throw error;
  }
  if (stats.isSymbolicLink() || !stats.isFile()) {
    throw new Error(
      `${SKIP_LIST_PATH} must be a regular file in the scanned tree; ${listPath} is ${stats.isSymbolicLink() ? "a symlink" : "not a regular file"}`,
    );
  }
  let text;
  try {
    text = readFileSync(listPath, "utf8");
  } catch {
    throwMissingSkipList(root, skips);
  }
  const { entries, errors } = parseSkipList(text);
  if (errors.length > 0) {
    throw new Error(
      `${SKIP_LIST_PATH} is malformed; the scan fails closed until it is fixed:\n${errors.join("\n")}`,
    );
  }
  const uncovered = skips.filter(
    ({ path }) => !entries.some((entry) => coversSkip(entry, path)),
  );
  if (uncovered.length > 0) {
    throw new Error(
      `gitleaks skipped path(s) missing from ${SKIP_LIST_PATH} — a key there would never be read:\n` +
        uncovered
          .map(({ path, detail }) => `  ${path} (${detail})`)
          .join("\n") +
        `\nadd a reasoned entry to ${SKIP_LIST_PATH}, or remove the path from the tree`,
    );
  }
  return skips;
};

export const scanDirectory = ({ gitleaks, dir, config }) => {
  refuseIgnoreFiles(findIgnoreFiles(dir));
  const findings = runGitleaks({
    gitleaks,
    args: ["dir", "."],
    cwd: dir,
    config,
  });
  // The commit scan reads binary diffs (--text), so the unread-file gap
  // this verification closes is a tree/directory-scan gap only. A
  // verification failure does not drop the findings: both reach the log
  // and the report, and the run still exits non-zero.
  let skipped;
  let skipError;
  try {
    skipped = verifySkippedPaths(
      dir,
      runSkipEnumeration({ gitleaks, args: ["dir", "."], cwd: dir, config }),
    );
    checkLockfileCredentials(dir);
    const lockfileFindings = scanLockfiles({ gitleaks, dir, config });
    findings.push(...lockfileFindings);
  } catch (error) {
    skipError = error;
  }
  return { findings, skipped, skipError };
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
    const { findings, skipped, skipError } = scanDirectory({
      gitleaks,
      dir: tree,
      config,
    });
    return {
      label: `Tree \`${rev}\` export (${files} ${files === 1 ? "file" : "files"})`,
      findings,
      skipped,
      skipError,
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
  findings.push(...scanLockfileBlobs({ gitleaks, repoRoot, config, logOpts }));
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
    "| Scan | Findings | Skipped |",
    "| --- | ---: | ---: |",
    ...scans.map(({ label, findings, skipped }) =>
      skipped === undefined
        ? `| ${label} | ${findings.length} | - |`
        : `| ${label} | ${findings.length} | ${skipped.length} |`,
    ),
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
      const { findings, skipped, skipError } = scanDirectory({
        gitleaks,
        dir,
        config,
      });
      scans.push({
        label: `Directory \`${options.dir}\``,
        findings,
        skipped,
        skipError,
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
  for (const { label, findings, skipped, skipError } of scans) {
    log(`scan-secrets: ${label}: ${findings.length} finding(s)`);
    if (skipped !== undefined) {
      log(
        skipped.length === 0
          ? `scan-secrets: ${label}: gitleaks skipped no paths`
          : `scan-secrets: ${label}: gitleaks skipped ${skipped.length} path(s); all reviewed in ${SKIP_LIST_PATH}`,
      );
    }
    if (skipError !== undefined) {
      log(`scan-secrets: ${label}: ${skipError.message}`);
      failed = true;
    }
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
