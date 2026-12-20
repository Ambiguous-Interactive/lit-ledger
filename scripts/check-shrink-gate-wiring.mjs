#!/usr/bin/env node
// Base-owned wiring verifier for the OpenAPI allowlist shrink gate (#8).
//
// The general workflow guard (check-ci-workflow-guards.mjs) pins the gate
// job's exact shape, but it runs from the PR checkout, so the PR under test
// could weaken it — or edit ci.yml to drop the gate from CI Success — in
// the same change that adds allowlist lines. The arming change therefore
// gives the shrink-gate step a run block that extracts THIS verifier from
// the BASE revision and points it at the head workflow, where it fails once
// ci.yml no longer wires the gate. Stage 1 (this change) lands the verifier
// and the checker ahead of arming, so both exist at the base the arming
// change diffs against; until then the repository's own ci.yml
// intentionally fails the first invariant below.
//
// It uses only node builtins and the repo's ./lib helpers — no npm
// dependency, so the extracted copy runs standalone — and it reads only the
// stable shape of this repository's ci.yml: a top-level `jobs:` key, job
// keys at two-space indent, ci-success's block `needs:` list, and the gate
// step's `run:` scalar. Anything else reads as "unexpected shape" and fails
// loudly rather than passing.
//
// Exit codes: 0 the shrink gate is wired, 1 the wiring is broken or the
// workflow's shape is unrecognizable, 2 argument or read error.
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

export const SHRINK_JOB = "openapi-allowlist-shrink-only";
export const GATE_JOB = "ci-success";
export const GATE_STEP_NAME = "Refuse added undocumented-route allowlist lines";
export const DEFAULT_WORKFLOW_PATH = ".github/workflows/ci.yml";

const HELP = `Usage: check-shrink-gate-wiring.mjs [--repo=PATH] [--workflow=PATH]

Fails while the workflow no longer wires the OpenAPI allowlist shrink
gate: the ${SHRINK_JOB} job must exist, the ${GATE_JOB} gate must need
it, and its gate step must still extract the checker from the base
revision. The default workflow is <repo>/${DEFAULT_WORKFLOW_PATH}.

  --repo=PATH      repository whose default workflow is inspected, for a
                   copy of this script extracted from another revision
  --workflow=PATH  the workflow file to inspect instead of the default

Exit codes:
  0  the shrink gate is wired
  1  wiring broken or the workflow's shape is unrecognizable
  2  argument or read error
`;

class UsageError extends Error {}

export const parseArgs = (argv) => {
  const options = {};
  for (const arg of argv) {
    if (arg === "--help" || arg === "-h") {
      options.help = true;
      continue;
    }
    const match = /^--(repo|workflow)=(.*)$/s.exec(arg);
    if (!match) throw new UsageError(`unknown argument ${arg}\n${HELP}`);
    const [, key, value] = match;
    if (value === "") throw new UsageError(`--${key} needs a value`);
    options[key] = value;
  }
  return options;
};

const indentationOf = (line) => line.length - line.trimStart().length;

const findLine = (lines, matches) => {
  const index = lines.findIndex(matches);
  return index === -1 ? undefined : index;
};

// The half-open range of the block a header opens: every line until the
// next non-blank line indented no deeper than the header. Blank lines never
// end a block; any other line does, by its indentation.
const blockRange = (lines, headerIndex) => {
  const indent = indentationOf(lines[headerIndex]);
  for (let i = headerIndex + 1; i < lines.length; i += 1) {
    const line = lines[i];
    if (line.trim() === "") continue;
    if (indentationOf(line) <= indent) return [headerIndex + 1, i];
  }
  return [headerIndex + 1, lines.length];
};

const blockOf = (lines, headerIndex) =>
  lines.slice(...blockRange(lines, headerIndex));

// The block-list items under a `key:` header ("      - lint-workflows"
// under ci-success's "    needs:"), or undefined when the block holds
// anything but list items.
const blockListItems = (lines, headerIndex) => {
  const items = [];
  for (const line of blockOf(lines, headerIndex)) {
    const item = /^-\s+(.+)$/.exec(line.trim());
    if (!item) return undefined;
    items.push(item[1].trim());
  }
  return items;
};

// The text a `run:` header holds: a block scalar's indented lines joined,
// or the inline value.
const runHeaderMatches = (line) => /^run:\s*\S/.test(line.trim());

// The gate's scripts must be invoked by node on their own effective lines.
// The invocation boundary accepts any non-word character before "node" —
// "$(node …)", "`node …`" and "x=node …" are all invocations a wrapper can
// hide behind — while a bare script-name mention (a git show probe, an
// archive argument) is not an invocation.
const CHECKER_INVOCATION =
  /(?:^|[^\w])node\s+\S*check-openapi-allowlist-shrink-only\.mjs\b/;
const VERIFIER_INVOCATION =
  /(?:^|[^\w])node\s+\S*check-shrink-gate-wiring\.mjs\b/;
const checkerInvocation = (line) => CHECKER_INVOCATION.test(line);
const verifierInvocation = (line) => VERIFIER_INVOCATION.test(line);
const gateScriptInvocation = (line) =>
  checkerInvocation(line) || verifierInvocation(line);

// The fail-closed arming run block extracts both scripts from the base
// revision into one directory and invokes ONLY those extracted copies —
// there is no head-copy fallback — so a head-checkout invocation cannot
// dodge a base-owned verdict.
const EXTRACTED_DIR = "$RUNNER_TEMP/shrink-guard-base";
const EXTRACTED_CHECKER = `${EXTRACTED_DIR}/scripts/check-openapi-allowlist-shrink-only.mjs`;
const EXTRACTED_VERIFIER = `${EXTRACTED_DIR}/scripts/check-shrink-gate-wiring.mjs`;
const EXTRACTION_MESSAGE = `the ${SHRINK_JOB} gate step must extract the gate scripts with "git archive \\"$BASE\\" … tar -x -C \\"${EXTRACTED_DIR}\\""`;
const CHECKER_PATH_MESSAGE = `the ${SHRINK_JOB} gate step must invoke the checker from the base-extracted copy (${EXTRACTED_CHECKER})`;
const VERIFIER_PATH_MESSAGE = `the ${SHRINK_JOB} gate step must invoke the wiring verifier from the base-extracted copy (${EXTRACTED_VERIFIER})`;

// An invocation wrapped in echo, a substitution, time, env or an assignment
// reports the wrapper's status, not the script's: the line must be a bare
// node command, first word on the line, with no command substitution
// anywhere on it.
const NODE_FIRST_MESSAGE = `every gate-script invocation in the ${SHRINK_JOB} gate step must be a bare node command (the line must start with "node" and hold no command substitution)`;
const bareNodeInvocation = (line) => {
  const trimmed = line.trim();
  return (
    /^node\s/.test(trimmed) && !trimmed.includes("$(") && !trimmed.includes("`")
  );
};

// An invocation chained with ";", "&&", "||" or "|" — or backgrounded with
// "&" — reports the chain's status, not the script's, so a failure could
// hide behind a trailing true. Once armed, the BASE-owned copy of this
// verifier enforces this against the head workflow.
const STANDALONE_MESSAGE = `the ${SHRINK_JOB} gate step's gate-script invocations must be standalone (no ";", "&&", "||" or "|" on an invocation line)`;
const chainCharacters = (line) => /[;&|]/.test(line);

// GitHub runs steps under bash -e, so the LAST effective line decides the
// step's result: the verifier invocation must be it, with nothing
// executable after it.
const LAST_LINE_MESSAGE = `the ${SHRINK_JOB} gate step must end with the wiring-verifier invocation (nothing executable may follow it)`;

// A negated invocation inverts its exit status, and one inside an if/while/
// until condition cannot stop the step — either way a red gate goes green.
const CONDITION_MESSAGE = `the ${SHRINK_JOB} gate step must not run gate scripts negated or inside an if/while/until condition`;
const conditionContext = (line) => {
  const at =
    line.search(CHECKER_INVOCATION) === -1
      ? line.search(VERIFIER_INVOCATION)
      : line.search(CHECKER_INVOCATION);
  if (at === -1) return false;
  return (
    /^\s*!/.test(line) ||
    /^\s*(?:if|while|until)\s/.test(line) ||
    (/\b(?:if|while|until)\s/.test(line.slice(0, at)) &&
      /;\s*(?:then|do)\b/.test(line.slice(at)))
  );
};

// errexit can be disabled in more spellings than "set +e": catch the whole
// family before the invocations run.
const SET_PLUS_E_MESSAGE = `the ${SHRINK_JOB} gate step must not disable errexit (no "set +e", "set +E" or "set +o errexit")`;
const errexitReset = (line) =>
  /\bset\s+\+e/i.test(line) || /\bset\s+\+\s*o\s+erre/i.test(line);

// The arming block's checker arguments are load-bearing: --base="$BASE"
// --head=HEAD diffs the base revision against the committed head, so a
// --base=HEAD --head=HEAD rewrite would diff nothing and pass.
const CHECKER_ARGS_MESSAGE = `the ${SHRINK_JOB} gate step must invoke the checker with --repo="$GITHUB_WORKSPACE" --base="$BASE" --head=HEAD`;
const VERIFIER_ARGS_MESSAGE = `the ${SHRINK_JOB} gate step must invoke the wiring verifier with --repo="$GITHUB_WORKSPACE"`;

// The fail-closed arming block is a flat sequence of simple commands: no
// control structure can skip the checker, and a heredoc could hide one.
const FLAT_MESSAGE = `the ${SHRINK_JOB} gate step must be a flat sequence of simple commands (no if/while/until/for/case, no heredocs)`;
const flatStructureViolation = (line) =>
  /\b(?:if|while|until|for|case)\b/.test(line) ||
  /^(?:fi|done|esac)\b/.test(line.trim()) ||
  /;\s*(?:fi|done|esac)\b/.test(line) ||
  line.includes("<<");

// A previous step could prepopulate the extracted directory with
// head-controlled scripts, so the block must clear it (rm -rf, then
// mkdir -p) before the archive line extracts over it.
const CLEAR_MESSAGE = `the ${SHRINK_JOB} gate step must clear the extracted directory before extracting (rm -rf "${EXTRACTED_DIR}", then mkdir -p "${EXTRACTED_DIR}", before the git archive)`;
// The extraction line may pipe into tar — that chain is pinned — but a
// ";" or "&&"/"||" around it would mask a failed extraction.
const EXTRACTION_CHAIN_MESSAGE = `the ${SHRINK_JOB} gate step's extraction line must not chain or mask commands (no ";" and no "&&"/"||"; only the pipe into tar is allowed)`;
const extractionChains = (line) =>
  line.includes(";") || line.includes("&&") || line.includes("||");

const runScalar = (lines, headerIndex) => {
  const inline = /^run:\s*(.+)$/.exec(lines[headerIndex].trim());
  if (!inline) return undefined;
  const style = inline[1].trim();
  if (!["|", ">", "|-", ">-", "|+", ">+"].includes(style)) return style;
  return blockOf(lines, headerIndex).join("\n");
};

// The wiring invariants, evaluated against the workflow's stable shape.
// Every broken invariant is one entry; an unrecognizable shape is itself a
// failure, because a workflow this verifier cannot read must not pass it.
export const inspectWorkflow = (text) => {
  const lines = text.split(/\r?\n/);
  const failures = [];
  const unexpectedShape = (what) => `unexpected shape in the workflow: ${what}`;

  const jobsHeader = findLine(lines, (line) => line === "jobs:");
  if (jobsHeader === undefined) {
    return { failures: [unexpectedShape("no top-level jobs: key")] };
  }
  const jobs = blockOf(lines, jobsHeader);

  // (a) the shrink job exists
  const shrinkHeader = findLine(jobs, (line) => line === `  ${SHRINK_JOB}:`);
  if (shrinkHeader === undefined) {
    failures.push(`the ${SHRINK_JOB} job is missing from jobs:`);
  }

  // (b) CI Success needs the shrink job
  const gateJobHeader = findLine(jobs, (line) => line === `  ${GATE_JOB}:`);
  if (gateJobHeader === undefined) {
    failures.push(unexpectedShape(`no ${GATE_JOB}: job`));
  } else {
    const gateJob = blockOf(jobs, gateJobHeader);
    const needsHeader = findLine(gateJob, (line) => line === "    needs:");
    if (needsHeader === undefined) {
      failures.push(unexpectedShape(`no needs: list under jobs.${GATE_JOB}`));
    } else {
      const needs = blockListItems(gateJob, needsHeader);
      if (needs === undefined || !needs.includes(SHRINK_JOB)) {
        failures.push(`jobs.${GATE_JOB}.needs must include ${SHRINK_JOB}`);
      }
    }
  }

  // (c) the gate step still extracts and runs the checker from the base
  // revision, recognizable by its git archive extraction with the git show
  // bootstrap fallback. Presence-based, so benign cosmetic edits pass and a
  // gutted step fails.
  if (shrinkHeader !== undefined) {
    const shrinkJob = blockOf(jobs, shrinkHeader);
    const stepHeader = findLine(
      shrinkJob,
      (line) => line.trim() === `- name: ${GATE_STEP_NAME}`,
    );
    const step =
      stepHeader !== undefined ? blockOf(shrinkJob, stepHeader) : undefined;
    const runHeader = step ? findLine(step, runHeaderMatches) : undefined;
    const run =
      step && runHeader !== undefined ? runScalar(step, runHeader) : undefined;
    if (stepHeader === undefined) {
      failures.push(
        unexpectedShape(
          `no gate step '${GATE_STEP_NAME}' under jobs.${SHRINK_JOB}`,
        ),
      );
    } else if (run === undefined || run === "") {
      failures.push(
        unexpectedShape(`no run scalar under the ${SHRINK_JOB} gate step`),
      );
    } else {
      // Effective lines only: comment lines can never satisfy an invariant.
      const effective = run
        .split("\n")
        .filter(
          (line) => line.trim() !== "" && !line.trimStart().startsWith("#"),
        );
      // Extraction and invocations are judged together: the archive line
      // must target the extracted directory, and both scripts must be
      // invoked from it — head-checkout copies prove nothing.
      const archiveIndex = effective.findIndex(
        (line) =>
          line.includes(`git archive "$BASE"`) &&
          line.includes(`-C "${EXTRACTED_DIR}"`),
      );
      if (archiveIndex === -1) {
        failures.push(EXTRACTION_MESSAGE);
      } else {
        if (
          !effective
            .slice(0, archiveIndex)
            .some((line) => line.includes(`rm -rf "${EXTRACTED_DIR}"`)) ||
          !effective
            .slice(0, archiveIndex)
            .some((line) => line.includes(`mkdir -p "${EXTRACTED_DIR}"`)) ||
          effective.findIndex((line) =>
            line.includes(`rm -rf "${EXTRACTED_DIR}"`),
          ) >
            effective.findIndex((line) =>
              line.includes(`mkdir -p "${EXTRACTED_DIR}"`),
            )
        ) {
          failures.push(CLEAR_MESSAGE);
        }
        if (extractionChains(effective[archiveIndex])) {
          failures.push(EXTRACTION_CHAIN_MESSAGE);
        }
      }
      if (
        !effective.some(
          (line) => checkerInvocation(line) && line.includes(EXTRACTED_CHECKER),
        )
      ) {
        failures.push(CHECKER_PATH_MESSAGE);
      }
      if (
        !effective.some(
          (line) =>
            verifierInvocation(line) && line.includes(EXTRACTED_VERIFIER),
        )
      ) {
        failures.push(VERIFIER_PATH_MESSAGE);
      }
      if (
        !effective.some(
          (line) =>
            checkerInvocation(line) &&
            line.includes(EXTRACTED_CHECKER) &&
            line.includes(`--repo="$GITHUB_WORKSPACE"`) &&
            line.includes(`--base="$BASE"`) &&
            line.includes("--head=HEAD"),
        )
      ) {
        failures.push(CHECKER_ARGS_MESSAGE);
      }
      if (
        !effective.some(
          (line) =>
            verifierInvocation(line) &&
            line.includes(EXTRACTED_VERIFIER) &&
            line.includes(`--repo="$GITHUB_WORKSPACE"`),
        )
      ) {
        failures.push(VERIFIER_ARGS_MESSAGE);
      }
      const invocationLines = effective.filter(gateScriptInvocation);
      if (invocationLines.some((line) => !bareNodeInvocation(line))) {
        failures.push(NODE_FIRST_MESSAGE);
      }
      if (invocationLines.some(chainCharacters)) {
        failures.push(STANDALONE_MESSAGE);
      }
      const last = effective.at(-1);
      if (!verifierInvocation(last)) {
        failures.push(LAST_LINE_MESSAGE);
      }
      if (invocationLines.some(conditionContext)) {
        failures.push(CONDITION_MESSAGE);
      }
      if (effective.some(flatStructureViolation)) {
        failures.push(FLAT_MESSAGE);
      }
      if (effective.some(errexitReset)) {
        failures.push(SET_PLUS_E_MESSAGE);
      }
    }
  }

  return { failures };
};

const defaultRepoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

export const main = async (
  argv = cliArgs(),
  { repoRoot = defaultRepoRoot, log = console.log, error = console.error } = {},
) => {
  let options;
  try {
    options = parseArgs(argv);
  } catch (err) {
    error(`check-shrink-gate-wiring: ${err.message}`);
    return 2;
  }
  if (options.help) {
    log(HELP);
    return 0;
  }
  // --repo serves a copy of this script extracted from another revision (the
  // gate step extracts the base's copy into a temp dir, where this script's
  // own URL-derived checkout would be meaningless).
  const root = options.repo !== undefined ? resolve(options.repo) : repoRoot;
  const workflowPath =
    options.workflow !== undefined
      ? resolve(options.workflow)
      : resolve(root, DEFAULT_WORKFLOW_PATH);
  let text;
  try {
    text = readFileSync(workflowPath, "utf8");
  } catch (err) {
    error(
      `check-shrink-gate-wiring: cannot read the workflow at ${workflowPath}: ${err.message}`,
    );
    return 2;
  }
  const { failures } = inspectWorkflow(text);
  if (failures.length === 0) {
    log(
      `check-shrink-gate-wiring: the ${SHRINK_JOB} gate is wired into ${GATE_JOB} and runs the base-owned checker (${workflowPath})`,
    );
    return 0;
  }
  error(
    [
      `check-shrink-gate-wiring: the shrink-gate wiring in ${workflowPath} is broken:`,
      ...failures.map((failure) => `  - ${failure}`),
    ].join("\n"),
  );
  return 1;
};

if (isMainModule(import.meta.url)) {
  process.exitCode = await main();
}
