#!/usr/bin/env node
// PLAN.md leanness contract.
//
// PLAN.md is a forward-looking backlog, not a work log. Completed work belongs
// in progress/session-NNN-*.md and CHANGELOG.md; durable how-we-build-things
// context belongs in .llm/context.md and .llm/skills/*.md. This contract keeps
// PLAN.md from re-accumulating either one.
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";
import { exportNotApplicableMessage, isPublicExportRun } from "./lib/public-export-context.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

export const DEFAULT_MAX_LINES = 800;

// A backlog item states intent and acceptance, not an implementation report.
// Ten continuation lines is generous for that; the pre-cleanup PLAN.md had
// single bullets running past 400 lines of implementation prose.
export const MAX_BULLET_BODY_LINES = 10;

const HELP = `Usage: check-plan-leanness.mjs [--file=PATH] [--max-lines=N]

Verifies that PLAN.md stays a lean forward-looking backlog:

  - no completed '- [x]' items (completed work moves to progress/ + CHANGELOG)
  - no '✅' completion-evidence markers
  - no bullet body longer than ${String(MAX_BULLET_BODY_LINES)} continuation lines
  - no retrospective session-log sections
  - delegation pointers to progress/, .llm/, and CHANGELOG.md are present
  - total length within the line budget

Exit codes:
  0  contract passes
  1  contract findings
  2  argument or I/O error
`;

const MAX_REPORTED_PER_RULE = 8;

const FORBIDDEN_SECTIONS = [
  {
    label: "retrospective session-log section",
    re: /^##+\s+Current Milestone Progress\s*$/i,
  },
  {
    label: "retrospective session-log section",
    re: /^##+\s+(?:Completed|Recently Completed|Done|Changelog|Session Log|Work Log)\b.*$/i,
  },
];

const REQUIRED_POINTERS = [
  {
    label: "pointer to progress/ session logs",
    re: /progress\/session-/,
  },
  {
    label: "pointer to .llm agent context/skills",
    re: /\.llm\//,
  },
  {
    label: "pointer to CHANGELOG.md",
    re: /CHANGELOG\.md/,
  },
];

const BULLET_RE = /^(\s*)[-*+]\s+/;
const HEADING_RE = /^#{1,6}\s/;
const TABLE_ROW_RE = /^\s*\|/;

const isFenceLine = (line) => /^\s*(?:```|~~~)/.test(line);

/**
 * Split content into lines, tracking which lines sit inside a fenced code
 * block. Fenced content is exempt from prose rules: an example block may
 * legitimately show '- [x]' or a long body.
 */
export function annotateLines(content) {
  const lines = content.split(/\r?\n/);
  const annotated = [];
  let fence = null;

  for (const [index, line] of lines.entries()) {
    if (fence === null && isFenceLine(line)) {
      fence = line.trim().slice(0, 3);
      annotated.push({ number: index + 1, text: line, fenced: true });
      continue;
    }
    if (fence !== null) {
      annotated.push({ number: index + 1, text: line, fenced: true });
      if (line.trim().startsWith(fence)) {
        fence = null;
      }
      continue;
    }
    annotated.push({ number: index + 1, text: line, fenced: false });
  }

  return annotated;
}

function completedItemFindings(lines) {
  return lines
    .filter(({ text, fenced }) => !fenced && /^\s*[-*+]\s+\[x\]/i.test(text))
    .map(
      ({ number }) =>
        `line ${number}: completed '- [x]' item; record it in progress/ and CHANGELOG.md, then delete it from PLAN.md`,
    );
}

function evidenceMarkerFindings(lines) {
  return lines
    .filter(({ text, fenced }) => !fenced && text.includes("✅"))
    .map(
      ({ number }) =>
        `line ${number}: '✅' completion evidence; PLAN.md tracks remaining work, not proof of finished work`,
    );
}

function forbiddenSectionFindings(lines) {
  const findings = [];
  for (const { number, text, fenced } of lines) {
    if (fenced) {
      continue;
    }
    for (const { label, re } of FORBIDDEN_SECTIONS) {
      if (re.test(text)) {
        findings.push(
          `line ${number}: ${label} '${text.trim()}'; move it to progress/session-NNN-*.md`,
        );
        break;
      }
    }
  }
  return findings;
}

/**
 * Measure each bullet's continuation body: the lines that belong to a bullet
 * but are not themselves a new bullet, heading, blank line, or table row.
 */
export function bulletBodies(lines) {
  const bodies = [];
  let current = null;

  const close = () => {
    if (current) {
      bodies.push(current);
      current = null;
    }
  };

  for (const { number, text, fenced } of lines) {
    if (fenced) {
      close();
      continue;
    }
    if (HEADING_RE.test(text) || text.trim() === "") {
      close();
      continue;
    }
    if (BULLET_RE.test(text)) {
      close();
      current = { startLine: number, text: text.trim(), bodyLines: 0 };
      continue;
    }
    if (TABLE_ROW_RE.test(text)) {
      close();
      continue;
    }
    if (current) {
      current.bodyLines += 1;
    }
  }

  close();
  return bodies;
}

function bulletBodyFindings(lines) {
  return bulletBodies(lines)
    .filter(({ bodyLines }) => bodyLines > MAX_BULLET_BODY_LINES)
    .map(
      ({ startLine, bodyLines }) =>
        `line ${startLine}: bullet body is ${bodyLines} lines (max ${MAX_BULLET_BODY_LINES}); summarize the intent here and move the detail to .llm/skills/ or progress/`,
    );
}

function pointerFindings(content) {
  return REQUIRED_POINTERS.filter(({ re }) => !re.test(content)).map(
    ({ label }) => `PLAN.md missing: ${label}`,
  );
}

function lineBudgetFindings(lines, maxLines) {
  // A trailing newline yields one empty final element; do not count it.
  const count =
    lines.length > 0 && lines[lines.length - 1].text === ""
      ? lines.length - 1
      : lines.length;
  if (count <= maxLines) {
    return [];
  }
  return [
    `PLAN.md is ${count} lines, over the ${maxLines}-line budget; archive finished phases into progress/ and delegate durable context to .llm/`,
  ];
}

function truncate(findings) {
  if (findings.length <= MAX_REPORTED_PER_RULE) {
    return findings;
  }
  return [
    ...findings.slice(0, MAX_REPORTED_PER_RULE),
    `... and ${findings.length - MAX_REPORTED_PER_RULE} more`,
  ];
}

export function validatePlan(content, { maxLines = DEFAULT_MAX_LINES } = {}) {
  const lines = annotateLines(content);

  return [
    ...truncate(completedItemFindings(lines)),
    ...truncate(evidenceMarkerFindings(lines)),
    ...truncate(forbiddenSectionFindings(lines)),
    ...truncate(bulletBodyFindings(lines)),
    ...pointerFindings(content),
    ...lineBudgetFindings(lines, maxLines),
  ];
}

export function parseArgs(args) {
  const opts = { file: "PLAN.md", maxLines: DEFAULT_MAX_LINES };
  for (const arg of args) {
    if (arg === "--help" || arg === "-h") {
      opts.help = true;
    } else if (arg.startsWith("--file=")) {
      opts.file = arg.slice("--file=".length);
    } else if (arg.startsWith("--max-lines=")) {
      const raw = arg.slice("--max-lines=".length);
      const parsed = Number.parseInt(raw, 10);
      if (!Number.isInteger(parsed) || parsed <= 0 || String(parsed) !== raw) {
        throw new Error(`invalid --max-lines value: ${raw}`);
      }
      opts.maxLines = parsed;
    } else {
      throw new Error(`unknown argument: ${arg}`);
    }
  }
  return opts;
}

async function main() {
  let opts;
  try {
    opts = parseArgs(cliArgs());
  } catch (err) {
    console.error(err.message);
    console.error(HELP);
    process.exitCode = 2;
    return;
  }

  if (opts.help) {
    console.log(HELP);
    return;
  }

  const targetPath = resolve(repoRoot, opts.file);
  let content;
  try {
    content = await readFile(targetPath, "utf8");
  } catch (err) {
    if (isPublicExportRun() && err.code === "ENOENT" && opts.file === "PLAN.md") {
      // The public export excludes PLAN.md entirely (public-export
      // manifest), so the source-repo leanness contract has no target.
      // scripts/export-public-tree.sh sets the export variable for the
      // whole gate suite; without it the missing file still fails below.
      // Only the manifest-excluded default target qualifies: any other
      // --file path must keep reporting its read error.
      console.log(exportNotApplicableMessage(opts.file));
      return;
    }
    console.error(`unable to read ${opts.file}: ${err.message}`);
    process.exitCode = 2;
    return;
  }

  const findings = validatePlan(content, { maxLines: opts.maxLines });
  if (findings.length === 0) {
    console.log(`PLAN.md leanness contract passed (${opts.file})`);
    return;
  }

  console.error(`PLAN.md leanness contract found ${findings.length} issue(s):`);
  for (const finding of findings) {
    console.error(`- ${finding}`);
  }
  process.exitCode = 1;
}

if (isMainModule(import.meta.url)) {
  main();
}
