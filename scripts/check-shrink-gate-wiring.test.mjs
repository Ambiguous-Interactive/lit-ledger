#!/usr/bin/env node
// Tests for scripts/check-shrink-gate-wiring.mjs.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  DEFAULT_WORKFLOW_PATH,
  GATE_JOB,
  GATE_STEP_NAME,
  SHRINK_JOB,
  inspectWorkflow,
  main,
  parseArgs,
} from "./check-shrink-gate-wiring.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const scriptPath = join(repoRoot, "scripts", "check-shrink-gate-wiring.mjs");
const realWorkflow = readFileSync(
  join(repoRoot, ".github", "workflows", "ci.yml"),
  "utf8",
);

const MISSING_JOB = `the ${SHRINK_JOB} job is missing from jobs:`;
const MISSING_NEEDS = `jobs.${GATE_JOB}.needs must include ${SHRINK_JOB}`;
const GUTTED_STEP = `the ${SHRINK_JOB} gate step must still extract and run the checker from the base revision`;
const shape = (what) => `unexpected shape in the workflow: ${what}`;

// Fixtures live under the OS temp dir, outside the repo, so an interrupted
// run cannot poison preflights.
const tempDir = (t, prefix) => {
  const dir = mkdtempSync(join(tmpdir(), prefix));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
};

const runVerifier = async (args, { repoRoot: root = repoRoot } = {}) => {
  const out = [];
  const err = [];
  const code = await main(args, {
    repoRoot: root,
    log: (line) => out.push(line),
    error: (line) => err.push(line),
  });
  return { code, out: out.join("\n"), err: err.join("\n") };
};

// Fixtures are surgeries of the real workflow, so they keep the exact shape
// the scanner is scoped to.
const reworkWorkflow = (...changes) => {
  let lines = realWorkflow.split("\n");
  for (const change of changes) lines = change(lines);
  return lines.join("\n");
};

const dropLine = (needle) => (lines) => lines.filter((line) => line !== needle);

const dropShrinkJob = (lines) => {
  const start = lines.indexOf(`  ${SHRINK_JOB}:`);
  const end = lines.indexOf("  export-verification:");
  assert.ok(start !== -1 && end !== -1 && start < end, "fixture anchors");
  return [...lines.slice(0, start), ...lines.slice(end)];
};

// The gate step reduced to a plain head-checkout invocation: no git archive
// extraction and no git show bootstrap fallback survive.
const gutGateStep = (lines) => {
  const step = lines.indexOf(`      - name: ${GATE_STEP_NAME}`);
  const run = lines.indexOf("        run: |", step);
  const next = lines.indexOf("      - name: Test allowlist shrink guard");
  assert.ok(step !== -1 && run !== -1 && next !== -1, "fixture anchors");
  return [
    ...lines.slice(0, run),
    '        run: node scripts/check-openapi-allowlist-shrink-only.mjs --base="HEAD^"',
    ...lines.slice(next),
  ];
};

// --- Pure helpers -----------------------------------------------------------

test("parseArgs reads --repo and --workflow and rejects unknown or empty flags", () => {
  assert.deepEqual(parseArgs([]), {});
  assert.deepEqual(parseArgs([`--repo=/somewhere`]), { repo: "/somewhere" });
  assert.deepEqual(parseArgs([`--workflow=ci.yml`]), { workflow: "ci.yml" });
  assert.deepEqual(parseArgs(["--help"]), { help: true });
  for (const [argv, want] of [
    [["--base=HEAD"], /unknown argument --base=HEAD/],
    [["--repo="], /--repo needs a value/],
    [["--workflow="], /--workflow needs a value/],
  ]) {
    assert.throws(() => parseArgs(argv), want, argv.join(" "));
  }
});

test("inspectWorkflow passes the repository's wired workflow", () => {
  assert.deepEqual(inspectWorkflow(realWorkflow).failures, []);
});

test("inspectWorkflow is indifferent to CRLF line endings", () => {
  assert.deepEqual(
    inspectWorkflow(realWorkflow.replace(/\n/g, "\r\n")).failures,
    [],
  );
});

test("a workflow without the shrink job fails naming it", () => {
  assert.deepEqual(inspectWorkflow(reworkWorkflow(dropShrinkJob)).failures, [
    MISSING_JOB,
  ]);
});

test("a workflow that drops the job from CI Success's needs fails naming the invariant", () => {
  assert.deepEqual(
    inspectWorkflow(reworkWorkflow(dropLine(`      - ${SHRINK_JOB}`))).failures,
    [MISSING_NEEDS],
  );
});

test("a gutted gate step fails the base-ownership invariant", () => {
  assert.deepEqual(inspectWorkflow(reworkWorkflow(gutGateStep)).failures, [
    GUTTED_STEP,
  ]);
});

test("a workflow the scanner cannot recognize fails loudly", () => {
  const noJobs = ["name: CI", "on:", "  push:", ""].join("\n");
  assert.deepEqual(inspectWorkflow(noJobs).failures, [
    shape("no top-level jobs: key"),
  ]);

  // A minimal workflow with the shrink job but no CI Success job: the shape
  // error fires and the gate step's plain invocation fails the base rule.
  const noGateJob = [
    "name: CI",
    "jobs:",
    `  ${SHRINK_JOB}:`,
    "    steps:",
    `      - name: ${GATE_STEP_NAME}`,
    '        run: git archive "$BASE" -- scripts | tar -x -C "$RUNNER_TEMP/x"',
  ].join("\n");
  assert.deepEqual(inspectWorkflow(noGateJob).failures, [
    shape(`no ${GATE_JOB}: job`),
  ]);

  // An inline needs list is not the block shape the scanner reads.
  const inlineNeeds = reworkWorkflow((lines) =>
    lines.map((line) =>
      line === "    needs:" ? `    needs: [${SHRINK_JOB}]` : line,
    ),
  );
  assert.deepEqual(inspectWorkflow(inlineNeeds).failures, [
    shape(`no needs: list under jobs.${GATE_JOB}`),
  ]);

  // A missing or runless gate step cannot be verified.
  assert.deepEqual(
    inspectWorkflow(reworkWorkflow(dropLine(`      - name: ${GATE_STEP_NAME}`)))
      .failures,
    [shape(`no gate step '${GATE_STEP_NAME}' under jobs.${SHRINK_JOB}`)],
  );
  assert.deepEqual(
    inspectWorkflow(reworkWorkflow(dropLine("        run: |"))).failures,
    [shape(`no run scalar under the ${SHRINK_JOB} gate step`)],
  );
});

// --- main, against files ----------------------------------------------------

test("main passes on the repository's own workflow", async () => {
  const run = await runVerifier([]);
  assert.equal(run.code, 0);
  assert.match(run.out, /gate is wired into ci-success/);
});

test("main lists one line per broken invariant and exits non-zero", async (t) => {
  const dir = tempDir(t, "shrink-wiring-broken-");
  const broken = join(dir, "ci.yml");
  writeFileSync(
    broken,
    reworkWorkflow(dropShrinkJob, dropLine(`      - ${SHRINK_JOB}`)),
  );
  const run = await runVerifier([`--workflow=${broken}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /the shrink-gate wiring in .*ci\.yml is broken:/);
  assert.match(run.err, /missing from jobs:/);
  assert.match(run.err, /needs must include openapi-allowlist-shrink-only/);
});

test("main fails loudly when the workflow cannot be read", async (t) => {
  const dir = tempDir(t, "shrink-wiring-empty-");
  const run = await runVerifier([`--repo=${dir}`]);
  assert.equal(run.code, 2);
  assert.match(run.err, /cannot read the workflow at .*ci\.yml/);
});

test("main prefers --workflow over the repo-derived default", async (t) => {
  const dir = tempDir(t, "shrink-wiring-pick-");
  const broken = join(dir, "broken.yml");
  writeFileSync(broken, reworkWorkflow(dropLine(`      - ${SHRINK_JOB}`)));
  const run = await runVerifier([`--repo=${dir}`, `--workflow=${broken}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /needs must include/);
});

// --- The real script, on the real repository --------------------------------

test("the CLI passes on the repository checkout", () => {
  const result = spawnSync(process.execPath, [scriptPath], {
    cwd: repoRoot,
    encoding: "utf8",
  });
  assert.equal(result.status, 0);
  assert.match(result.stdout, /gate is wired into ci-success/);
});

test("a copy of the verifier extracted to another tree runs standalone against --repo", (t) => {
  const repo = tempDir(t, "shrink-wiring-repo-");
  // The gate step extracts the base's verifier together with its ./lib
  // imports; reproduce that shape and point the copy at the fixture repo.
  mkdirSync(join(repo, "scripts", "lib"), { recursive: true });
  mkdirSync(join(repo, ".github", "workflows"), { recursive: true });
  copyFileSync(
    scriptPath,
    join(repo, "scripts", "check-shrink-gate-wiring.mjs"),
  );
  for (const lib of ["cli-argv.mjs", "esm-entrypoint.mjs"]) {
    copyFileSync(
      join(repoRoot, "scripts", "lib", lib),
      join(repo, "scripts", "lib", lib),
    );
  }
  writeFileSync(join(repo, DEFAULT_WORKFLOW_PATH), realWorkflow);
  const extracted = join(repo, "scripts", "check-shrink-gate-wiring.mjs");
  const passing = spawnSync(process.execPath, [extracted, `--repo=${repo}`], {
    cwd: tmpdir(),
    encoding: "utf8",
  });
  assert.equal(passing.status, 0, `${passing.stdout}\n${passing.stderr}`);

  writeFileSync(
    join(repo, DEFAULT_WORKFLOW_PATH),
    reworkWorkflow(dropLine(`      - ${SHRINK_JOB}`)),
  );
  const failing = spawnSync(process.execPath, [extracted, `--repo=${repo}`], {
    cwd: tmpdir(),
    encoding: "utf8",
  });
  assert.equal(failing.status, 1);
  assert.match(
    failing.stderr,
    /needs must include openapi-allowlist-shrink-only/,
  );
});
