#!/usr/bin/env node
// Tests for scripts/check-shrink-gate-wiring.mjs.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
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

const MISSING_JOB = `the ${SHRINK_JOB} job is missing from jobs:`;
const MISSING_NEEDS = `jobs.${GATE_JOB}.needs must include ${SHRINK_JOB}`;
const GUTTED_STEP = `the ${SHRINK_JOB} gate step must still extract and run the checker from the base revision`;
const MASKING = `the ${SHRINK_JOB} gate step must not mask gate failures (no "||" on a node invocation line, no "set +e")`;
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

// A synthetic WIRED workflow: the smallest ci.yml that satisfies every
// invariant, with the exact shape the scanner reads (two-space job keys,
// four-space job children, six-space step dashes, eight-space step keys,
// ten-space run bodies). Positive-path tests surgery this fixture, never
// the repository's own ci.yml.
const wiredWorkflow = () => `name: CI
on:
  push:
    branches:
      - main
jobs:
  lint:
    runs-on: ubuntu-latest
    steps:
      - run: true
  ${SHRINK_JOB}:
    runs-on: ubuntu-slim
    timeout-minutes: 10
    steps:
      - name: Checkout
        uses: actions/checkout@v7
        with:
          fetch-depth: 0
      - name: Setup Node.js
        uses: actions/setup-node@v7.2.0
      - name: ${GATE_STEP_NAME}
        env:
          BASE_SHA: \${{ github.event.pull_request.base.sha || '' }}
        run: |
          BASE="\${BASE_SHA:-HEAD^}"
          mkdir -p "$RUNNER_TEMP/shrink-guard-base"
          git show "$BASE":scripts/check-openapi-allowlist-shrink-only.mjs >/dev/null
          git show "$BASE":scripts/check-shrink-gate-wiring.mjs >/dev/null
          git archive "$BASE" -- scripts/check-openapi-allowlist-shrink-only.mjs scripts/check-shrink-gate-wiring.mjs scripts/lib | tar -x -C "$RUNNER_TEMP/shrink-guard-base"
          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs" --repo="$GITHUB_WORKSPACE" --base="$BASE" --head=HEAD
          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs" --repo="$GITHUB_WORKSPACE"
      - name: Test allowlist shrink guard
        run: node --test scripts/check-openapi-allowlist-shrink-only.test.mjs
  ${GATE_JOB}:
    needs:
      - lint
      - ${SHRINK_JOB}
    steps:
      - name: Verify all CI jobs succeeded
        run: true
`;

const workflowFixture = (...changes) => {
  let lines = wiredWorkflow().split("\n");
  for (const change of changes) lines = change(lines);
  return lines.join("\n");
};

const dropLine = (needle) => (lines) => lines.filter((line) => line !== needle);

const dropShrinkJob = (lines) => {
  const start = lines.indexOf(`  ${SHRINK_JOB}:`);
  const end = lines.indexOf(`  ${GATE_JOB}:`);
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

// Appends a failure-masking fallback to the extracted checker invocation.
const maskCheckerInvocation = (mask) => (lines) =>
  lines.map((line) =>
    line.startsWith(
      `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs"`,
    )
      ? `${line} ${mask}`
      : line,
  );

const withSetPlusE = (lines) => {
  const run = lines.indexOf("        run: |");
  return [
    ...lines.slice(0, run + 1),
    "          set +e",
    ...lines.slice(run + 1),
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

test("inspectWorkflow passes a wired workflow", () => {
  assert.deepEqual(inspectWorkflow(workflowFixture()).failures, []);
});

test("inspectWorkflow is indifferent to CRLF line endings", () => {
  assert.deepEqual(
    inspectWorkflow(workflowFixture().replace(/\n/g, "\r\n")).failures,
    [],
  );
});

test("a workflow without the shrink job fails naming it", () => {
  assert.deepEqual(inspectWorkflow(workflowFixture(dropShrinkJob)).failures, [
    MISSING_JOB,
  ]);
});

test("a workflow that drops the job from CI Success's needs fails naming the invariant", () => {
  assert.deepEqual(
    inspectWorkflow(workflowFixture(dropLine(`      - ${SHRINK_JOB}`)))
      .failures,
    [MISSING_NEEDS],
  );
});

test("a gutted gate step fails the base-ownership invariant", () => {
  assert.deepEqual(inspectWorkflow(workflowFixture(gutGateStep)).failures, [
    GUTTED_STEP,
  ]);
});

test("a gate step that masks gate failures fails the masking invariant", () => {
  // The required extraction strings can all survive while a trailing
  // fallback turns a red gate green, so any `||` on a node invocation line
  // fails: || true, || :, || echo ..., || exit 0, and a bare ||.
  for (const mask of ["|| true", "|| :", "|| echo broken", "|| exit 0", "||"]) {
    assert.deepEqual(
      inspectWorkflow(workflowFixture(maskCheckerInvocation(mask))).failures,
      [MASKING],
      mask,
    );
  }
  assert.deepEqual(inspectWorkflow(workflowFixture(withSetPlusE)).failures, [
    MASKING,
  ]);
});

test("an || outside a node invocation line is not masking", () => {
  // The workflow-level expression syntax and the probe's own fallbacks are
  // not verdict masking; only node invocation lines and set +e are.
  const envFallback = workflowFixture((lines) =>
    lines.map((line) =>
      line ===
      `          BASE_SHA: \${{ github.event.pull_request.base.sha || '' }}`
        ? `          BASE_SHA: \${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}`
        : line,
    ),
  );
  assert.deepEqual(inspectWorkflow(envFallback).failures, []);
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
  const inlineNeeds = workflowFixture((lines) =>
    lines.map((line) =>
      line === "    needs:" ? `    needs: [${SHRINK_JOB}]` : line,
    ),
  );
  assert.deepEqual(inspectWorkflow(inlineNeeds).failures, [
    shape(`no needs: list under jobs.${GATE_JOB}`),
  ]);

  // A missing or runless gate step cannot be verified.
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(dropLine(`      - name: ${GATE_STEP_NAME}`)),
    ).failures,
    [shape(`no gate step '${GATE_STEP_NAME}' under jobs.${SHRINK_JOB}`)],
  );
  assert.deepEqual(
    inspectWorkflow(workflowFixture(dropLine("        run: |"))).failures,
    [shape(`no run scalar under the ${SHRINK_JOB} gate step`)],
  );
});

// --- main, against files ----------------------------------------------------

test("main passes on a wired fixture workflow", async (t) => {
  const dir = tempDir(t, "shrink-wiring-pass-");
  const wired = join(dir, "ci.yml");
  writeFileSync(wired, workflowFixture());
  const run = await runVerifier([`--workflow=${wired}`]);
  assert.equal(run.code, 0);
  assert.match(run.out, /gate is wired into ci-success/);
});

test("main lists one line per broken invariant and exits non-zero", async (t) => {
  const dir = tempDir(t, "shrink-wiring-broken-");
  const broken = join(dir, "ci.yml");
  writeFileSync(
    broken,
    workflowFixture(dropShrinkJob, dropLine(`      - ${SHRINK_JOB}`)),
  );
  const run = await runVerifier([`--workflow=${broken}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /the shrink-gate wiring in .*ci\.yml is broken:/);
  assert.match(run.err, /missing from jobs:/);
  assert.match(run.err, /needs must include openapi-allowlist-shrink-only/);
});

test("main reports masking next to a passing base-ownership invariant", async (t) => {
  const dir = tempDir(t, "shrink-wiring-masked-");
  const masked = join(dir, "ci.yml");
  writeFileSync(masked, workflowFixture(maskCheckerInvocation("|| true")));
  const run = await runVerifier([`--workflow=${masked}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /must not mask gate failures/);
  assert.doesNotMatch(
    run.err,
    /extract and run the checker from the base revision/,
  );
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
  writeFileSync(broken, workflowFixture(dropLine(`      - ${SHRINK_JOB}`)));
  const run = await runVerifier([`--repo=${dir}`, `--workflow=${broken}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /needs must include/);
});

// --- The real script, on the real repository --------------------------------

// Stage 1 of the two-stage enable: the repository's own ci.yml does not yet
// wire the gate — the arming change adds that step once these scripts exist
// at base — so the real workflow failing invariant (a) here is the PINNED
// pre-arming state. The arming change flips this assertion to the pass.
test("the CLI reports the real workflow's expected pre-arming state", () => {
  const result = spawnSync(process.execPath, [scriptPath], {
    cwd: repoRoot,
    encoding: "utf8",
  });
  assert.equal(result.status, 1);
  assert.match(result.stderr, /the shrink-gate wiring in .*ci\.yml is broken:/);
  assert.match(result.stderr, /missing from jobs:/);
});

test("a copy of the verifier extracted to another tree runs standalone against --repo", (t) => {
  // The extraction lives in a second temp dir OUTSIDE the fixture repo, as
  // the arming change's extracted copy will: a broken --repo override must
  // be detectable, not hidden by the copy defaulting to the inspected repo.
  const repo = tempDir(t, "shrink-wiring-repo-");
  const extracted = tempDir(t, "shrink-wiring-extracted-");
  mkdirSync(join(extracted, "scripts", "lib"), { recursive: true });
  mkdirSync(join(repo, ".github", "workflows"), { recursive: true });
  copyFileSync(
    scriptPath,
    join(extracted, "scripts", "check-shrink-gate-wiring.mjs"),
  );
  for (const lib of ["cli-argv.mjs", "esm-entrypoint.mjs"]) {
    copyFileSync(
      join(repoRoot, "scripts", "lib", lib),
      join(extracted, "scripts", "lib", lib),
    );
  }
  writeFileSync(join(repo, DEFAULT_WORKFLOW_PATH), workflowFixture());
  const copy = join(extracted, "scripts", "check-shrink-gate-wiring.mjs");
  const overriding = spawnSync(process.execPath, [copy, `--repo=${repo}`], {
    cwd: tmpdir(),
    encoding: "utf8",
  });
  assert.equal(
    overriding.status,
    0,
    `${overriding.stdout}\n${overriding.stderr}`,
  );

  writeFileSync(
    join(repo, DEFAULT_WORKFLOW_PATH),
    workflowFixture(dropLine(`      - ${SHRINK_JOB}`)),
  );
  const failing = spawnSync(process.execPath, [copy, `--repo=${repo}`], {
    cwd: tmpdir(),
    encoding: "utf8",
  });
  assert.equal(failing.status, 1);
  assert.match(
    failing.stderr,
    /needs must include openapi-allowlist-shrink-only/,
  );

  // Without the override the copy would read its own tree, which holds no
  // workflow: the loud failure proves --repo is what selected the fixture.
  const unoverridden = spawnSync(process.execPath, [copy], {
    cwd: tmpdir(),
    encoding: "utf8",
  });
  assert.equal(unoverridden.status, 2);
  assert.match(unoverridden.stderr, /cannot read the workflow/);
});
