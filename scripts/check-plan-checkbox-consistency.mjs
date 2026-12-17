#!/usr/bin/env node
// PLAN.md checkbox-consistency linter. See HELP below for full docs.
// Style mirrors scripts/check-permission-matrix.mjs.
import { appendFile, readFile, writeFile } from "node:fs/promises";
import { basename, dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";
import { exportNotApplicableMessage, isPublicExportRun } from "./lib/public-export-context.mjs";

const HELP = `Usage: check-plan-checkbox-consistency.mjs [--strict] [--report=PATH] [--file=PATH]

PLAN.md checkbox-consistency linter. Detects four defect classes:

  [A] A checked ancestor has an unfinished descendant (unchecked,
      no-checkbox, or with deferred-style body). Walks the full
      descendant subtree; each finding is attributed to the nearest
      checked ancestor.
  [B] A checked item's own body admits incompletion (e.g. "Deferred",
      "TODO(...)", "still needs/landing", "not yet wired", "is pending",
      "partially complete", "incomplete", "WIP", "doesn't yet",
      "follow-up needed").
  [C] A plain "-" parent whose descendant tree contains only checked
      bullets (no unchecked, no plain). Parent status is ambiguous.
  [D] A contiguous sibling group mixes "[x]"/"[ ]" with plain "-". Plain
      siblings are flagged. Contiguity is broken by a heading or any
      non-bullet/non-continuation/non-blank line. A plain bullet whose
      body ends with ":" and has children is excluded (group label).

Flags:
  --strict       exit 1 on findings (default is lenient: stderr + exit 0)
  --report=PATH  write a JSON report to PATH (relative to repo root).
                 Always emitted when --report is given — even for empty
                 or clean input — so CI consumers never hit ENOENT. The
                 stub for empty/clean input is
                 { file, exitCode: 0, counts: { A:0,B:0,C:0,D:0 }, findings: [] }.
  --file=PATH    scan PATH (default PLAN.md, repo-relative)
  --help, -h     print this help and exit 0

Environment:
  GITHUB_STEP_SUMMARY  When set, a Markdown summary of findings is
                       appended to that path (used by CI to surface
                       results in PR step summaries).

Exit codes:
  0  lenient run (with or without findings), or strict run with no findings.
  1  strict run with findings, or uncaught runtime error.
  2  argument or I/O error (unknown flag, missing input, unwritable report).

Examples:
  node scripts/check-plan-checkbox-consistency.mjs
      Default: scan PLAN.md, warn on findings, exit 0.
  node scripts/check-plan-checkbox-consistency.mjs --strict --report=plan-report.json
      Strict CI mode: write a JSON report and exit 1 on any finding.
  make lint-plan-checkboxes
      Wrapper target invoked locally and by the plan-doc-consistency CI job.

Class B caveat: heuristic. Body text that legitimately quotes deferral
language in a HISTORICAL or RESOLVED context may still trigger a warning;
in lenient mode this is informational. Wrap historical references in
backticks (code spans are stripped before matching) or rephrase to avoid
the trigger phrasing. For the canonical list of deferral phrases
recognized by Class B, see the DEFERRAL_PATTERNS constant in this file
(run \`grep -n '__DEFERRAL_PATTERNS__' scripts/check-plan-checkbox-consistency.mjs\`
to jump to it).
`;

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

// Heuristic regex set for Class B body-language checks.
// Each entry is a label + regex; the label is used by the parameterized
// pattern test to assert the pattern fires on a known-good sample.
// __DEFERRAL_PATTERNS__ (marker for `--help` grep hint)
const DEFERRAL_PATTERNS = [
  {
    name: "paren-deferred",
    re: /\(Deferred\b/,
    sample: "Foo (Deferred until later)",
  },
  {
    name: "leading-deferred",
    re: /^Deferred:/m,
    sample: "Deferred: see follow-up.",
  },
  {
    name: "deferred-to-phase-or-the",
    re: /\bdeferred to (Phase|the )/i,
    sample: "Body deferred to Phase 6.",
  },
  {
    name: "defer-until",
    re: /\bdefer(red|s|ring) until\b/i,
    sample: "Body deferred until OIDC lands.",
  },
  { name: "todo-paren", re: /\bTODO\(/, sample: "TODO(LATER) hook it up." },
  // todo-comment: matches "TODO:" anywhere on the line, but REQUIRES the
  // colon so a bare "this TODO statement" word usage does NOT trigger. The
  // sibling `todo-paren` entry covers `TODO(LATER)` callout style. \bTODO\b
  // semantics keep "ChinesetODO" / "TODOLATER" from false-matching.
  {
    name: "todo-comment",
    re: /\bTODO:\s/i,
    sample: "TODO: revisit later",
  },
  {
    name: "still-need",
    re: /\bstill (need|needs|requires?|landing|upstream)\b/i,
    sample: "Body still needs migration coverage.",
  },
  {
    // Tolerant form: an optional adverb is allowed between "yet" and the
    // verb so phrases like "not yet fully implemented" and "not yet quite
    // landed" trip Class B too.
    name: "not-yet",
    re: /\bnot yet (\w+ )?(wired|implemented|landed|done|supported|merged|finished)\b/i,
    sample: "OIDC not yet fully wired in.",
  },
  {
    name: "is-pending",
    re: /\bis (still )?pending\b/i,
    sample: "OIDC binding is pending.",
  },
  {
    // "partially X" matches as a deferral hint (partially complete / done /
    // shipped). Bare "partial" only matches when paired with the same
    // suffixes, otherwise "partial unique index" / "partial sum" trip the
    // pattern. Note: "partial coverage" or similar will NOT match — that's
    // the safer bias.
    name: "partial",
    re: /\b(partially\b|partial( complete| shipped| done))/i,
    sample: "Body partially complete.",
  },
  { name: "incomplete", re: /\bincomplete\b/i, sample: "Coverage incomplete." },
  { name: "wip", re: /\bWIP\b/, sample: "Body WIP — see PR." },
  {
    name: "work-in-progress",
    re: /\bwork in progress\b/i,
    sample: "Body work in progress.",
  },
  {
    name: "doesnt-yet",
    re: /\bdoes(n't| not) yet\b/i,
    sample: "Body does not yet cover refresh.",
  },
  {
    name: "followup-needed",
    re: /\bfollow[- ]?up needed\b/i,
    sample: "Body follow-up needed.",
  },
  {
    name: "remains-phase-deferred-upstream",
    re: /\bremains? (Phase|deferred|upstream)\b/i,
    sample: "Body remains Phase 7 work.",
  },
];

// Only run the CLI when invoked directly (not when this module is
// imported for its exported constants).
if (isMainModule(import.meta.url)) {
  await main();
}

async function main(argv = cliArgs()) {
  const args = parseArgs(argv);
  const targetPath = resolve(repoRoot, args.file ?? "PLAN.md");
  const relPath = relativeToRepo(targetPath);

  let raw;
  try {
    raw = await readFile(targetPath, "utf8");
  } catch (err) {
    const code = err && err.code ? err.code : "EIO";
    if (
      code === "ENOENT" &&
      isPublicExportRun() &&
      targetPath === resolve(repoRoot, "PLAN.md")
    ) {
      // The public export tree excludes the guarded file (O6a, #373); a
      // missing repo-root PLAN.md there is the expected shape, not a
      // broken input. The exemption covers that canonical target only:
      // a missing custom --file input stays an error even when its
      // basename is PLAN.md.
      process.stderr.write(
        `${exportNotApplicableMessage(basename(targetPath))}\n`,
      );
      if (args.report) {
        // The CLI promises a report for every successful run, including
        // this one; a consumer must not read a stale file from an
        // earlier run. Writing failure keeps the exit 2.
        try {
          await writeReport(
            args.report,
            relPath,
            [],
            {
              A: 0,
              B: 0,
              C: 0,
              D: 0,
            },
            args.strict,
          );
        } catch (err) {
          const reportCode = err && err.code ? err.code : "EIO";
          process.stderr.write(
            `error: cannot write report file '${args.report}': ${reportCode}\n`,
          );
          process.exit(2);
        }
      }
      process.exit(0);
    }
    process.stderr.write(
      `error: cannot read input file '${targetPath}': ${code}\n`,
    );
    process.exit(2);
  }

  // Empty input: emit a stub report (if --report was given) so downstream
  // consumers don't hit ENOENT, print the empty-file note, and exit 0.
  if (raw.length === 0) {
    process.stderr.write(`note: input file is empty: ${targetPath}\n`);
    if (args.report) {
      try {
        await writeReport(
          args.report,
          relPath,
          [],
          {
            A: 0,
            B: 0,
            C: 0,
            D: 0,
          },
          args.strict,
        );
      } catch (err) {
        const code = err && err.code ? err.code : "EIO";
        process.stderr.write(
          `error: cannot write report file '${args.report}': ${code}\n`,
        );
        process.exit(2);
      }
    }
    process.stdout.write(`${relPath} ok (0 checkbox-consistency warnings).\n`);
    process.exit(0);
  }

  // Normalize line endings up-front so the bullet regex doesn't silently
  // skip every line on a CRLF-encoded file.
  const normalized = raw.replace(/\r\n/g, "\n").replace(/\r/g, "\n");
  const findings = scan(normalized, relPath);

  const counts = { A: 0, B: 0, C: 0, D: 0 };
  for (const finding of findings) {
    counts[finding.class] = (counts[finding.class] ?? 0) + 1;
  }

  for (const finding of findings) {
    process.stderr.write(`${finding.message}\n`);
  }

  const summary = `Found ${findings.length} warning(s) (A=${counts.A} B=${counts.B} C=${counts.C} D=${counts.D}).`;

  if (args.report) {
    try {
      await writeReport(args.report, relPath, findings, counts, args.strict);
    } catch (err) {
      const code = err && err.code ? err.code : "EIO";
      process.stderr.write(
        `error: cannot write report file '${args.report}': ${code}\n`,
      );
      process.exit(2);
    }
  }

  if (process.env.GITHUB_STEP_SUMMARY) {
    try {
      await appendGitHubStepSummary(
        process.env.GITHUB_STEP_SUMMARY,
        relPath,
        findings,
        counts,
      );
    } catch (err) {
      const code = err && err.code ? err.code : "EIO";
      process.stderr.write(
        `error: cannot append GITHUB_STEP_SUMMARY '${process.env.GITHUB_STEP_SUMMARY}': ${code}\n`,
      );
      process.exit(2);
    }
  }

  if (findings.length === 0) {
    process.stdout.write(`${relPath} ok (0 checkbox-consistency warnings).\n`);
    process.exit(0);
  }

  if (args.strict) {
    process.stderr.write(`${summary} Exiting 1 (--strict).\n`);
    process.exit(1);
  }

  process.stderr.write(
    `${summary} Exiting 0 (lenient mode). Use --strict to fail.\n`,
  );
  process.exit(0);
}

// ---------------------------------------------------------------------------

function parseArgs(argv) {
  const out = { strict: false };
  for (const arg of argv) {
    if (arg === "--strict") {
      out.strict = true;
    } else if (arg.startsWith("--report=")) {
      out.report = arg.slice("--report=".length);
    } else if (arg.startsWith("--file=")) {
      out.file = arg.slice("--file=".length);
    } else if (arg === "--help" || arg === "-h") {
      process.stdout.write(HELP);
      process.exit(0);
    } else {
      process.stderr.write(
        `unknown argument: ${JSON.stringify(arg)} (try --help)\n`,
      );
      process.exit(2);
    }
  }
  return out;
}

function relativeToRepo(absolutePath) {
  if (absolutePath.startsWith(`${repoRoot}/`)) {
    return absolutePath.slice(repoRoot.length + 1);
  }
  return absolutePath;
}

// Strip Markdown code spans (backtick-delimited) so deferral matches inside
// `…` are ignored. Walks the string in a single pass, measuring each
// backtick run's length and dropping the span only when a closing run of
// equal length appears later. O(n) — no regex backtracking.
function stripCodeSpans(text) {
  let out = "";
  let i = 0;
  while (i < text.length) {
    if (text[i] !== "`") {
      out += text[i];
      i += 1;
      continue;
    }
    const open = runLengthAt(text, i);
    const close = findRunOfLen(text, i + open, open);
    if (close === -1) {
      // Unmatched opening run; drop it but keep the rest of the string.
      i += open;
      continue;
    }
    i = close + open;
  }
  return out;
}

function runLengthAt(text, start) {
  let n = 0;
  while (start + n < text.length && text[start + n] === "`") n += 1;
  return n;
}

function findRunOfLen(text, from, len) {
  let i = from;
  while (i < text.length) {
    if (text[i] !== "`") {
      i += 1;
      continue;
    }
    const n = runLengthAt(text, i);
    if (n === len) return i;
    i += n;
  }
  return -1;
}

function hasDeferralLanguage(body) {
  const cleaned = stripCodeSpans(body);
  for (const entry of DEFERRAL_PATTERNS) {
    if (entry.re.test(cleaned)) {
      return true;
    }
  }
  return false;
}

function firstDeferralMatch(body) {
  const cleaned = stripCodeSpans(body);
  for (const entry of DEFERRAL_PATTERNS) {
    const m = entry.re.exec(cleaned);
    if (m) {
      return { match: m[0], name: entry.name };
    }
  }
  return null;
}

// Parse one Markdown line. Returns null if not a bullet at all.
// Accepts `- `, `* `, `+ ` as list markers. Tabs in leading indent are
// counted as one character (we don't expand them; consistency matters,
// not absolute column width).
function parseBullet(line) {
  const match = /^([ \t]*)([-*+])\s+(\[[ xX]\]\s+)?(.*)$/.exec(line);
  if (!match) {
    return null;
  }
  const indent = match[1].length;
  const marker = match[2];
  const checkboxRaw = match[3];
  const body = match[4];
  let checkbox = null; // null | "checked" | "unchecked"
  if (checkboxRaw) {
    checkbox = /\[[xX]\]/.test(checkboxRaw) ? "checked" : "unchecked";
  }
  return { indent, marker, checkbox, body };
}

// Continuation lines belong to the most-recent bullet when they're indented
// at least to the bullet's body column or are blank. We use them to gather
// the full "body" of a bullet for deferral-language detection.
function isContinuationLine(line, bulletIndent) {
  if (line.trim() === "") {
    return false;
  }
  if (parseBullet(line) !== null) {
    return false;
  }
  // continuation if the line starts with more than `bulletIndent` whitespace.
  const leading = line.match(/^([ \t]*)/)[1].length;
  return leading > bulletIndent;
}

function scan(text, relPath) {
  const lines = text.split("\n");
  // Each entry includes runId — a synthetic id that groups contiguous list
  // runs. A blank line that doesn't qualify as a continuation, or a heading,
  // or a non-bullet/non-continuation line, ends the current run. Sibling
  // grouping for Classes C/D uses (parentIdx, indent, runId) so prose-style
  // bullets in separate sections aren't conflated with checkbox lists.
  const bullets = [];
  // Stack of indices into bullets (active ancestors by indent).
  const stack = [];
  let runId = 0;
  let inRun = false;

  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    const bullet = parseBullet(line);
    if (bullet) {
      if (!inRun) {
        runId += 1;
        inRun = true;
      }
      // Pop stack until top has lower indent than this bullet.
      while (
        stack.length > 0 &&
        bullets[stack[stack.length - 1]].indent >= bullet.indent
      ) {
        stack.pop();
      }
      const parentIdx = stack.length > 0 ? stack[stack.length - 1] : -1;
      const idx = bullets.length;
      const entry = {
        line: i + 1, // 1-based
        indent: bullet.indent,
        checkbox: bullet.checkbox,
        body: bullet.body,
        bodyLines: [bullet.body],
        parentIdx,
        childIdxs: [],
        runId,
      };
      bullets.push(entry);
      if (parentIdx >= 0) {
        bullets[parentIdx].childIdxs.push(idx);
      }
      stack.push(idx);
      continue;
    }
    // Non-bullet line. Check if it counts as a continuation of the active
    // top-of-stack bullet (indented further than that bullet's marker).
    if (stack.length > 0) {
      const topIdx = stack[stack.length - 1];
      const top = bullets[topIdx];
      if (isContinuationLine(line, top.indent)) {
        top.bodyLines.push(line);
        // continuation does NOT break the run
        continue;
      }
    }
    if (line.trim() === "") {
      // blank line: tentative — only breaks the run if the NEXT non-blank
      // line isn't a bullet at the same or deeper level. Simpler: do not
      // immediately end run on a single blank line. End run only when a
      // non-bullet, non-continuation, non-blank line appears.
      continue;
    }
    // any other content line (heading, paragraph, table, code) ends the run.
    if (inRun) {
      inRun = false;
      stack.length = 0;
    }
  }

  const findings = [];

  // Helper: is this descendant "unfinished" from a checked ancestor's POV?
  // `siblingsAreTaskList` controls whether a no-checkbox bullet at the same
  // level as its checked siblings counts as unfinished. We pass true when
  // ANY sibling carries a checkbox (because then the plain bullet sits in
  // a task list, not a prose group).
  const descendantIsUnfinished = (descendantIdx, siblingsAreTaskList) => {
    const d = bullets[descendantIdx];
    if (d.checkbox === "unchecked") {
      return { reason: "unchecked", body: d.body };
    }
    if (d.checkbox === null) {
      if (siblingsAreTaskList) {
        return { reason: "no-checkbox", body: d.body };
      }
      if (hasDeferralLanguage(d.bodyLines.join("\n"))) {
        return { reason: "deferred-body", body: d.body };
      }
      return null;
    }
    if (hasDeferralLanguage(d.bodyLines.join("\n"))) {
      return { reason: "deferred-body", body: d.body };
    }
    return null;
  };

  // Pre-compute, for each bullet, the index of its nearest checked
  // ancestor (or -1). We attribute Class A findings to that ancestor only,
  // so a chain `[x] → plain → [ ]` reports once against `[x]`, not against
  // every ancestor in between.
  const nearestCheckedAncestor = bullets.map(() => -1);
  for (let idx = 0; idx < bullets.length; idx += 1) {
    const b = bullets[idx];
    if (b.parentIdx < 0) {
      continue;
    }
    if (bullets[b.parentIdx].checkbox === "checked") {
      nearestCheckedAncestor[idx] = b.parentIdx;
    } else {
      nearestCheckedAncestor[idx] = nearestCheckedAncestor[b.parentIdx];
    }
  }

  for (let idx = 0; idx < bullets.length; idx += 1) {
    const b = bullets[idx];

    // Class A: walk every descendant. Report each descendant once, against
    // its nearest checked ancestor.
    if (b.checkbox === "checked" && b.childIdxs.length > 0) {
      const queue = [...b.childIdxs];
      while (queue.length > 0) {
        const childIdx = queue.pop();
        const child = bullets[childIdx];
        // Attribute the finding only if this is the nearest checked ancestor.
        if (nearestCheckedAncestor[childIdx] === idx) {
          // Build siblingsAreTaskList from the child's own sibling group.
          const siblings =
            child.parentIdx >= 0 ? bullets[child.parentIdx].childIdxs : [];
          const siblingsAreTaskList = siblings.some(
            (si) => bullets[si].checkbox !== null,
          );
          const unfinished = descendantIsUnfinished(
            childIdx,
            siblingsAreTaskList,
          );
          if (unfinished) {
            findings.push({
              class: "A",
              line: b.line,
              message: `WARN: ${relPath}:${b.line}  [A] parent [x] ${JSON.stringify(
                truncate(b.body),
              )} has unfinished descendant (${unfinished.reason}) ${JSON.stringify(
                truncate(unfinished.body),
              )} at line ${child.line}`,
              context: {
                parentLine: b.line,
                parentBody: b.body,
                childLine: child.line,
                childBody: child.body,
                reason: unfinished.reason,
              },
            });
          }
        }
        // continue BFS/DFS into this child's own descendants
        for (const grand of child.childIdxs) {
          queue.push(grand);
        }
      }
    }

    // Class B: checked item whose own body admits incompletion.
    if (b.checkbox === "checked") {
      const combined = b.bodyLines.join("\n");
      const hit = firstDeferralMatch(combined);
      if (hit) {
        findings.push({
          class: "B",
          line: b.line,
          message: `WARN: ${relPath}:${b.line}  [B] checked item body says ${JSON.stringify(
            hit.match,
          )} — ${JSON.stringify(truncate(b.body))}`,
          context: {
            parentLine: b.line,
            parentBody: b.body,
            match: hit.match,
            pattern: hit.name,
          },
        });
      }
    }
  }

  // Class C: a plain bullet (no checkbox) whose descendants include at
  // least one CHECKED bullet AND no UNCHECKED bullet AND no PLAIN child.
  const collectDescendantCheckboxes = (idx) => {
    let checked = 0;
    let unchecked = 0;
    let plain = 0;
    const stack2 = [...bullets[idx].childIdxs];
    while (stack2.length > 0) {
      const ci = stack2.pop();
      if (bullets[ci].checkbox === "checked") {
        checked += 1;
      } else if (bullets[ci].checkbox === "unchecked") {
        unchecked += 1;
      } else {
        plain += 1;
      }
      stack2.push(...bullets[ci].childIdxs);
    }
    return { checked, unchecked, plain };
  };

  for (let idx = 0; idx < bullets.length; idx += 1) {
    const b = bullets[idx];
    if (b.checkbox !== null) {
      continue;
    }
    const { checked, unchecked, plain } = collectDescendantCheckboxes(idx);
    if (checked === 0 || unchecked > 0 || plain > 0) {
      continue;
    }
    findings.push({
      class: "C",
      line: b.line,
      message: `WARN: ${relPath}:${b.line}  [C] plain bullet ${JSON.stringify(
        truncate(b.body),
      )} has ${checked} checked descendant(s) (no unchecked or plain) — make completion status explicit ("- [ ]" or "- [x]")`,
      context: {
        parentLine: b.line,
        parentBody: b.body,
        indent: b.indent,
        checkedDescendants: checked,
        uncheckedDescendants: unchecked,
        plainDescendants: plain,
      },
    });
  }

  // Class D: contiguous sibling-style mixing. For each (parentIdx, indent,
  // runId) sibling group, if at least one sibling has a checkbox AND at
  // least one has none, flag the plain ones.
  const siblingGroups = new Map();
  for (let idx = 0; idx < bullets.length; idx += 1) {
    const b = bullets[idx];
    const key = `${b.parentIdx}::${b.indent}::${b.runId}`;
    if (!siblingGroups.has(key)) {
      siblingGroups.set(key, []);
    }
    siblingGroups.get(key).push(idx);
  }

  for (const group of siblingGroups.values()) {
    if (group.length < 2) {
      continue;
    }
    let hasCheckbox = false;
    let hasPlain = false;
    for (const idx of group) {
      if (bullets[idx].checkbox === null) {
        hasPlain = true;
      } else {
        hasCheckbox = true;
      }
    }
    if (!hasCheckbox || !hasPlain) {
      continue;
    }
    for (const idx of group) {
      const b = bullets[idx];
      if (b.checkbox !== null) {
        continue;
      }
      // Group-label exclusion: a plain bullet whose body ends with ":" AND
      // has children acts as a labelled section, not a task. The label's
      // completion is encoded in its children's checkbox states. Without
      // this carve-out, every `Foo:` heading inside an `[x]/[ ]` task list
      // would be a false positive.
      const bodyTrim = b.body.replace(/\s+$/, "");
      if (bodyTrim.endsWith(":") && b.childIdxs.length > 0) {
        continue;
      }
      findings.push({
        class: "D",
        line: b.line,
        message: `WARN: ${relPath}:${b.line}  [D] sibling at indent=${b.indent} mixes checkbox-style with plain bullets; convert to "- [x]" if done or "- [ ]" if pending — ${JSON.stringify(truncate(b.body))}`,
        context: {
          line: b.line,
          body: b.body,
          indent: b.indent,
          parentLine: b.parentIdx >= 0 ? bullets[b.parentIdx].line : null,
        },
      });
    }
  }

  findings.sort(
    (a, b) => a.line - b.line || classOrder(a.class) - classOrder(b.class),
  );
  return findings;
}

function classOrder(c) {
  return c === "A" ? 0 : c === "B" ? 1 : c === "C" ? 2 : 3;
}

function truncate(s, limit = 80) {
  const collapsed = s.replace(/\s+/g, " ").trim();
  if (collapsed.length <= limit) {
    return collapsed;
  }
  return `${collapsed.slice(0, limit - 3)}...`;
}

// Writes a JSON report at `reportPath` (relative to repoRoot). The shape is
// always { file, exitCode, counts, findings[] }, including for empty/clean
// runs — downstream CI consumers can rely on the file existing.
async function writeReport(reportPath, relPath, findings, counts, strict) {
  const hasFindings = findings.length > 0;
  // exitCode mirrors process.exit(...) below: lenient runs are 0 even with
  // findings; strict runs become 1 when findings are present.
  const exitCode = hasFindings && strict ? 1 : 0;
  const body = `${JSON.stringify(
    {
      file: relPath,
      exitCode,
      counts,
      findings: findings.map((f) => ({
        class: f.class,
        line: f.line,
        message: f.message,
        context: f.context ?? null,
      })),
    },
    null,
    2,
  )}\n`;
  await writeFile(resolve(repoRoot, reportPath), body, "utf8");
}

async function appendGitHubStepSummary(path, relPath, findings, counts) {
  const lines = [];
  lines.push(`### PLAN.md checkbox-consistency linter (${relPath})`);
  lines.push("");
  lines.push(
    `Found **${findings.length}** warning(s): A=${counts.A} B=${counts.B} C=${counts.C} D=${counts.D}. (Lenient mode — exit 0.)`,
  );
  lines.push("");
  if (findings.length === 0) {
    lines.push("_No violations._");
    lines.push("");
    await appendFile(path, `${lines.join("\n")}\n`, "utf8");
    return;
  }
  for (const cls of ["A", "B", "C", "D"]) {
    const subset = findings.filter((f) => f.class === cls);
    if (subset.length === 0) {
      continue;
    }
    lines.push(`#### Class ${cls} (${subset.length})`);
    lines.push("");
    lines.push("| Line | Message |");
    lines.push("| ---: | --- |");
    for (const f of subset) {
      lines.push(`| ${f.line} | ${escapeTable(stripWarnPrefix(f.message))} |`);
    }
    lines.push("");
  }
  await appendFile(path, `${lines.join("\n")}\n`, "utf8");
}

function escapeTable(s) {
  return s.replace(/\|/g, "\\|").replace(/\n/g, " ");
}

function stripWarnPrefix(s) {
  return s.replace(/^WARN:\s*\S+:\d+\s*/, "");
}

// Exported for the parameterized pattern test. Node ESM consumers can
// `await import(...)` this module; the test reads __DEFERRAL_PATTERNS__
// to assert each entry's sample is matched by its regex.
export const __DEFERRAL_PATTERNS__ = DEFERRAL_PATTERNS;
