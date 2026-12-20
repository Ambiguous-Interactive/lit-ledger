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
const CHECKER_INVOCATION =
  /(?:^|\s)node\s+\S*check-openapi-allowlist-shrink-only\.mjs\b/;
const VERIFIER_INVOCATION = /(?:^|\s)node\s+\S*check-shrink-gate-wiring\.mjs\b/;
const checkerInvocation = (line) => CHECKER_INVOCATION.test(line);
const verifierInvocation = (line) => VERIFIER_INVOCATION.test(line);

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

// "set +e" would let every later failure through.
const SET_PLUS_E_MESSAGE = `the ${SHRINK_JOB} gate step must not mask gate failures (no "set +e")`;
// Both scripts must be extracted from the base revision and actually invoked.
const EXTRACTION_MESSAGE = `the ${SHRINK_JOB} gate step must still extract and run the checker from the base revision`;
const INVOCATIONS_MESSAGE = `the ${SHRINK_JOB} gate step must invoke the checker and the wiring verifier`;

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
      const extracted = effective.some((line) => line.includes("git archive"));
      const baseOwned =
        effective.some((line) =>
          line.includes(
            `git show "$BASE":scripts/check-openapi-allowlist-shrink-only.mjs`,
          ),
        ) || effective.some((line) => line.includes(`git archive "$BASE"`));
      if (!extracted || !baseOwned) {
        failures.push(EXTRACTION_MESSAGE);
      }
      const checkerLines = effective.filter(checkerInvocation);
      const verifierLines = effective.filter(verifierInvocation);
      const invocationLines = [...checkerLines, ...verifierLines];
      if (checkerLines.length === 0 || verifierLines.length === 0) {
        failures.push(INVOCATIONS_MESSAGE);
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
      if (effective.some((line) => line.includes("set +e"))) {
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
