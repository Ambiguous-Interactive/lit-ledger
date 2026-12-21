#!/usr/bin/env node
// Base-owned wiring verifier for the OpenAPI allowlist shrink gate (#8).
//
// The general workflow guard (check-ci-workflow-guards.mjs) pins the gate
// job's exact shape, but it runs from the PR checkout, so the PR under test
// could weaken it — or edit ci.yml to drop the gate from CI Success — in
// the same change that adds allowlist lines. The shrink-gate step therefore
// extracts THIS verifier from the BASE revision and points it at the head
// workflow, where it fails once ci.yml no longer wires the gate. The
// repository's own ci.yml satisfies this verifier: the arming change and
// this allowlisted contract land together, so any later drift fails both
// the head-owned guard and the base-owned copy that the gate step runs.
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
// anything but list items. Blank lines never end a block and never unread
// the list: a ci.yml trailing newline must not blank out the last item.
const blockListItems = (lines, headerIndex) => {
  const items = [];
  for (const line of blockOf(lines, headerIndex)) {
    if (line.trim() === "") continue;
    const item = /^-\s+(.+)$/.exec(line.trim());
    if (!item) return undefined;
    items.push(item[1].trim());
  }
  return items;
};

// The text a `run:` header holds: a block scalar's indented lines joined,
// or the inline value.
const runHeaderMatches = (line) => /^run:\s*\S/.test(line.trim());

// The fail-closed arming run block, allowlisted line by line: clear the
// extracted directory, extract both scripts (all of tracked scripts/, so
// the lib helpers come along) from the base revision into it, then invoke
// only those base-extracted copies, verifier last — a base-missing script
// fails its node invocation. The exact sequence is the base-owned contract
// for the arming block — evolving the block requires updating this verifier
// in the same reviewed change.
const EXTRACTED_DIR = "$RUNNER_TEMP/shrink-guard-base";
export const ARMING_SEQUENCE = [
  'BASE="${BASE_SHA:-HEAD^}"',
  `rm -rf "${EXTRACTED_DIR}"`,
  `mkdir -p "${EXTRACTED_DIR}"`,
  // The archive line stays under yamllint's 160-column limit: archiving all
  // of tracked scripts/ extracts the same checker, verifier and lib layout
  // the invocations reference, still fail-closed on a base-missing script.
  `git archive "$BASE" -- scripts | tar -x -C "${EXTRACTED_DIR}"`,
  `node "${EXTRACTED_DIR}/scripts/check-openapi-allowlist-shrink-only.mjs" --repo="$GITHUB_WORKSPACE" --base="$BASE" --head=HEAD`,
  `node "${EXTRACTED_DIR}/scripts/check-shrink-gate-wiring.mjs" --repo="$GITHUB_WORKSPACE"`,
];

// Effective lines are compared after trimming and collapsing internal
// whitespace, so a benign re-indentation or line-wrapping edit passes while
// anything else — an extra command, a missing line, a wrong order,
// different arguments or quoting, substitutions, control structures,
// redirections — is a mismatch.
const normalizeLine = (line) => line.trim().replace(/\s+/g, " ");

const display = (line, absent) =>
  line === undefined
    ? absent
    : `"${line.length > 100 ? `${line.slice(0, 100)}…` : line}"`;

export const mismatchMessage = (index, expected, got) =>
  `the ${SHRINK_JOB} gate step's run block must be exactly the arming sequence — first mismatch at line index ${index}: expected ${display(expected, "(the arming sequence ends here)")}, got ${display(got, "(the run block ended)")}`;

// Folded (">") and inline run scalars change the shell's view of the arming
// sequence — ">" folds the block into one command — so only a literal block
// scalar carries it as separate lines.
const runStyle = (headerLine) =>
  /^\s*run:\s*(.*)$/.exec(headerLine)?.[1]?.trim() ?? "";
const isLiteralBlock = (style) => /^\|[+-]?$/.test(style);

const runScalar = (lines, headerIndex) => {
  const style = runStyle(lines[headerIndex]);
  if (!isLiteralBlock(style)) return undefined;
  return blockOf(lines, headerIndex).join("\n");
};

// BASE_SHA must come from the event's base revision, never a checkout-controlled
// value: "HEAD" would make the archive extract this PR's own checker copies.
const BASE_SHA_EXPRESSION =
  "${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}";

// The wiring invariants, evaluated against the workflow's stable shape.
// Every broken invariant is one entry; an unrecognizable shape is itself a
// failure, because a workflow this verifier cannot read must not pass it.
export const inspectWorkflow = (text) => {
  const lines = text.split(/\r?\n/);
  const failures = [];
  const unexpectedShape = (what) => `unexpected shape in the workflow: ${what}`;

  // A workflow-level defaults.run.shell such as `true {0}` turns every run
  // step into a no-op that exits 0 — the gate's steps included — so no
  // defaults: block may exist anywhere in the workflow the gate runs in —
  // quoted key spellings included, since YAML reads "defaults": as defaults:.
  const workflowDefaults = lines.find((line) =>
    /^\s*["']?defaults["']?:/.test(line),
  );
  if (workflowDefaults !== undefined) {
    failures.push(
      `the workflow must not set defaults:; a workflow-level default shell would turn the ${SHRINK_JOB} gate steps into no-ops`,
    );
  }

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

  // (c) the gate step's run block must be the EXACT arming sequence, judged
  // on effective lines only — comment lines can never satisfy an invariant.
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
    const unconditional = shrinkJob.every(
      (line) =>
        !/^\s*(?:(?:if|continue-on-error)|["'](?:if|continue-on-error)["']):/.test(
          line,
        ),
    );
    if (!unconditional) {
      failures.push(
        `the ${SHRINK_JOB} job and its steps must run unconditionally (no "if:" or "continue-on-error:", quoted or not)`,
      );
    }
    // A job-level default shell such as `true {0}` turns every run step into
    // a no-op that exits 0, and a step-level shell override runs the arming
    // block without errexit — neither may re-shape how the gate executes.
    const defaultShell = shrinkJob.some((line) =>
      /^\s*["']?defaults["']?:/.test(line),
    );
    if (defaultShell) {
      failures.push(
        `the ${SHRINK_JOB} job must not set defaults:; it would change how the gate steps run`,
      );
    }
    const shellOverride = (step ?? []).some((line) =>
      /^\s*["']?(?:shell|working-directory)["']?:/.test(line),
    );
    if (shellOverride) {
      failures.push(
        `the ${SHRINK_JOB} gate step must not set shell: or working-directory:; the arming block runs under bash -e as written`,
      );
    }
    if (stepHeader === undefined) {
      failures.push(
        unexpectedShape(
          `no gate step '${GATE_STEP_NAME}' under jobs.${SHRINK_JOB}`,
        ),
      );
    } else if (runHeader === undefined) {
      failures.push(
        unexpectedShape(`no run scalar under the ${SHRINK_JOB} gate step`),
      );
    } else if (!isLiteralBlock(runStyle(step[runHeader]))) {
      failures.push(
        `the ${SHRINK_JOB} gate step's run must be a literal block scalar ("run: |"), not folded or inline`,
      );
    } else if (run === undefined || run === "") {
      failures.push(
        unexpectedShape(`no run scalar under the ${SHRINK_JOB} gate step`),
      );
    } else {
      const effective = run
        .split("\n")
        .filter(
          (line) => line.trim() !== "" && !line.trimStart().startsWith("#"),
        )
        .map(normalizeLine);
      const limit = Math.max(effective.length, ARMING_SEQUENCE.length);
      for (let index = 0; index < limit; index += 1) {
        const expected = ARMING_SEQUENCE[index];
        const got = effective[index];
        if (expected !== got) {
          failures.push(mismatchMessage(index, expected, got));
          break;
        }
      }
      // BASE_SHA must come from the event's base revision; a checkout-controlled
      // value would make the archive extract this PR's own checker copies. The
      // check runs on a well-formed step: shape defects are the chain's verdict.
      const envHeader = findLine(step, (line) => line.trim() === "env:");
      const env =
        envHeader !== undefined ? blockOf(step, envHeader) : undefined;
      const envKeys = (env ?? [])
        .filter((line) => line.trim() !== "")
        .map((line) => normalizeLine(line));
      const expectedEnv = `BASE_SHA: ${BASE_SHA_EXPRESSION}`;
      if (envKeys.length !== 1 || envKeys[0] !== expectedEnv) {
        failures.push(
          `the ${SHRINK_JOB} gate step must set exactly env ${expectedEnv} — got ${envKeys.length === 0 ? "no env" : envKeys.map((line) => `"${line}"`).join(", ")}`,
        );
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
