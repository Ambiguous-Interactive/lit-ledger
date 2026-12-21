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
  ARMING_SEQUENCE,
  DEFAULT_WORKFLOW_PATH,
  GATE_JOB,
  GATE_STEP_NAME,
  SHRINK_JOB,
  inspectWorkflow,
  main,
  mismatchMessage,
  parseArgs,
} from "./check-shrink-gate-wiring.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const scriptPath = join(repoRoot, "scripts", "check-shrink-gate-wiring.mjs");

const MISSING_JOB = `the ${SHRINK_JOB} job is missing from jobs:`;
const MISSING_NEEDS = `jobs.${GATE_JOB}.needs must include ${SHRINK_JOB}`;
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
// invariant, with the exact shape the scanner reads. Its run block is the
// allowlisted arming sequence, so positive tests exercise the real
// contract and negative tests surgically drift one line at a time.
const runBody = (lines) =>
  ["        run: |", ...lines.map((line) => `          ${line}`)].join("\n");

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
          BASE_SHA: \${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}
${runBody(ARMING_SEQUENCE)}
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

// Run-body edits, addressed by arming-sequence index. Replacements and
// insertions are given WITHOUT indentation and gain the run body's
// indent here — a column-0 line would truncate the jobs block.
const runLineAt = (lines, index) => {
  const run = lines.indexOf("        run: |");
  return run + 1 + index;
};
const replaceRunLine = (index, replacement) => (lines) => {
  lines[runLineAt(lines, index)] = `          ${replacement}`;
  return lines;
};
const insertRunLine = (index, line) => (lines) => {
  lines.splice(runLineAt(lines, index), 0, `          ${line}`);
  return lines;
};
const dropRunLine = (index) => (lines) => {
  lines.splice(runLineAt(lines, index), 1);
  return lines;
};
const swapRunLines = (a, b) => (lines) => {
  const at = (i) => runLineAt(lines, i);
  [lines[at(a)], lines[at(b)]] = [lines[at(b)], lines[at(a)]];
  return lines;
};
const dropLine = (needle) => (lines) => lines.filter((line) => line !== needle);
const dropShrinkJob = (lines) => {
  const start = lines.indexOf(`  ${SHRINK_JOB}:`);
  const end = lines.indexOf(`  ${GATE_JOB}:`);
  assert.ok(start !== -1 && end !== -1 && start < end, "fixture anchors");
  return [...lines.slice(0, start), ...lines.slice(end)];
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

// --- The exact-sequence contract --------------------------------------------

test("inspectWorkflow passes the exact arming sequence", () => {
  assert.deepEqual(inspectWorkflow(workflowFixture()).failures, []);
});

test("comments, blank lines and whitespace runs are not part of the contract", () => {
  const padded = workflowFixture((lines) => {
    const run = lines.indexOf("        run: |");
    return [
      ...lines.slice(0, run + 1),
      "          # clearing the extracted directory first",
      "",
      ...ARMING_SEQUENCE.map((line) => `          \t${line}  `),
      "",
      "          # trailing note",
      ...lines.slice(run + 1 + ARMING_SEQUENCE.length),
    ];
  });
  assert.deepEqual(inspectWorkflow(padded).failures, []);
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

// The hardcoded message pins the diff format; the remaining cases build the
// expected message with the exported builder.
test("the mismatch message names the line index, expected and got", () => {
  assert.deepEqual(
    inspectWorkflow(workflowFixture(insertRunLine(6, "true"))).failures,
    [
      'the openapi-allowlist-shrink-only gate step\'s run block must be exactly the arming sequence — first mismatch at line index 6: expected (the arming sequence ends here), got "true"',
    ],
  );
});

test("a shell or working-directory override on the gate step fails, quoted or not", () => {
  const override = `the ${SHRINK_JOB} gate step must not set shell: or working-directory:; the arming block runs under bash -e as written`;
  const at = (lines) =>
    lines.indexOf(`      - name: ${GATE_STEP_NAME}`);
  const insertAfter = (line) => (lines) => {
    lines.splice(at(lines) + 1, 0, line);
    return lines;
  };
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(insertAfter(`        "shell": "bash {0}"`)),
    ).failures,
    [override],
  );
  assert.deepEqual(
    inspectWorkflow(workflowFixture(insertAfter(`        shell: bash {0}`)))
      .failures,
    [override],
  );
});

test("an extra or overwritten command mismatches the arming sequence", () => {
  const overwrite =
    'printf "%s" "$PWD" > "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs"';
  assert.deepEqual(
    inspectWorkflow(workflowFixture(insertRunLine(6, overwrite))).failures,
    [mismatchMessage(6, undefined, overwrite)],
  );
});

test("a comment cannot carry an invocation past the exact sequence", () => {
  const drifted = `node --version # node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs" --repo="$GITHUB_WORKSPACE" --base="$BASE" --head=HEAD`;
  assert.deepEqual(
    inspectWorkflow(workflowFixture(replaceRunLine(4, drifted))).failures,
    [mismatchMessage(4, ARMING_SEQUENCE[4], drifted)],
  );
});

test("an exit before the checker mismatches", () => {
  assert.deepEqual(
    inspectWorkflow(workflowFixture(insertRunLine(4, "exit 0"))).failures,
    [mismatchMessage(4, ARMING_SEQUENCE[4], "exit 0")],
  );
});

test("reordered or missing setup lines mismatch", () => {
  assert.deepEqual(
    inspectWorkflow(workflowFixture(swapRunLines(1, 2))).failures,
    [mismatchMessage(1, ARMING_SEQUENCE[1], ARMING_SEQUENCE[2])],
  );
  assert.deepEqual(inspectWorkflow(workflowFixture(dropRunLine(2))).failures, [
    mismatchMessage(2, ARMING_SEQUENCE[2], ARMING_SEQUENCE[3]),
  ]);
});

test("argument and quoting drift mismatches", () => {
  const argumentDrift = ARMING_SEQUENCE[4].replace(
    '--base="$BASE"',
    "--base=HEAD",
  );
  assert.deepEqual(
    inspectWorkflow(workflowFixture(replaceRunLine(4, argumentDrift))).failures,
    [mismatchMessage(4, ARMING_SEQUENCE[4], argumentDrift)],
  );
  const quotingDrift = ARMING_SEQUENCE[4].replace(
    '--repo="$GITHUB_WORKSPACE"',
    "--repo=$GITHUB_WORKSPACE",
  );
  assert.deepEqual(
    inspectWorkflow(workflowFixture(replaceRunLine(4, quotingDrift))).failures,
    [mismatchMessage(4, ARMING_SEQUENCE[4], quotingDrift)],
  );
});

test("chaining, heredocs and control structures mismatch", () => {
  const chained = `${ARMING_SEQUENCE[1]} || true`;
  assert.deepEqual(
    inspectWorkflow(workflowFixture(replaceRunLine(1, chained))).failures,
    [mismatchMessage(1, ARMING_SEQUENCE[1], chained)],
  );
  assert.deepEqual(
    inspectWorkflow(workflowFixture(insertRunLine(0, "cat <<'EOF'"))).failures,
    [mismatchMessage(0, ARMING_SEQUENCE[0], "cat <<'EOF'")],
  );
  assert.deepEqual(
    inspectWorkflow(workflowFixture(insertRunLine(0, "if true; then")))
      .failures,
    [mismatchMessage(0, ARMING_SEQUENCE[0], "if true; then")],
  );
});

test("a skipped or tolerated-to-fail gate job fails the unconditional-run invariant", () => {
  const unconditional = `the ${SHRINK_JOB} job and its steps must run unconditionally (no "if:" or "continue-on-error:", quoted or not)`;
  const skipped = workflowFixture((lines) => {
    const at = lines.indexOf(`  ${SHRINK_JOB}:`);
    lines.splice(at + 1, 0, "    if: false");
    return lines;
  });
  assert.deepEqual(inspectWorkflow(skipped).failures, [unconditional]);
  const tolerated = workflowFixture((lines) => {
    const at = lines.indexOf(`      - name: ${GATE_STEP_NAME}`);
    lines.splice(at + 1, 0, "        continue-on-error: true");
    return lines;
  });
  assert.deepEqual(inspectWorkflow(tolerated).failures, [unconditional]);
  const quoted = workflowFixture((lines) => {
    const at = lines.indexOf(`  ${SHRINK_JOB}:`);
    lines.splice(at + 1, 0, '    "if": false');
    return lines;
  });
  assert.deepEqual(inspectWorkflow(quoted).failures, [unconditional]);
});

test("folded and inline run scalars fail the literal-scalar invariant", () => {
  const literal = `the ${SHRINK_JOB} gate step's run must be a literal block scalar ("run: |"), not folded or inline`;
  const folded = workflowFixture((lines) => {
    const at = lines.indexOf("        run: |");
    return [
      ...lines.slice(0, at),
      "        run: >",
      ...ARMING_SEQUENCE.map((line) => `          ${line}`),
      ...lines.slice(at + ARMING_SEQUENCE.length + 1),
    ];
  });
  assert.deepEqual(inspectWorkflow(folded).failures, [literal]);
  const inline = workflowFixture((lines) => {
    const at = lines.indexOf("        run: |");
    return [
      ...lines.slice(0, at),
      "        run: node --version",
      ...lines.slice(at + 1),
    ];
  });
  assert.deepEqual(inspectWorkflow(inline).failures, [literal]);
});

// --- Shape invariants -------------------------------------------------------

test("a workflow the scanner cannot recognize fails loudly", () => {
  const noJobs = ["name: CI", "on:", "  push:", ""].join("\n");
  assert.deepEqual(inspectWorkflow(noJobs).failures, [
    shape("no top-level jobs: key"),
  ]);

  // A minimal workflow with the shrink job but no CI Success job: the run
  // block satisfies the arming sequence, so only the shape error fires.
  const noGateJob = [
    "name: CI",
    "jobs:",
    `  ${SHRINK_JOB}:`,
    "    steps:",
    `      - name: ${GATE_STEP_NAME}`,
    "        env:",
    `          BASE_SHA: \${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}`,
    runBody(ARMING_SEQUENCE),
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

test("a needs list at end of file still reads past the trailing newline", () => {
  // A ci.yml trailing newline leaves a blank line in the ci-success block;
  // it must not unread the last needs item.
  const needsAtEof = [
    "name: CI",
    "jobs:",
    `  ${SHRINK_JOB}:`,
    "    steps:",
    `      - name: ${GATE_STEP_NAME}`,
    "        env:",
    `          BASE_SHA: \${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}`,
    runBody(ARMING_SEQUENCE),
    `  ${GATE_JOB}:`,
    "    needs:",
    `      - ${SHRINK_JOB}`,
    "",
  ].join("\n");
  assert.deepEqual(inspectWorkflow(needsAtEof).failures, []);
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

// The repository's own ci.yml is wired: the shrink job exists, CI Success
// needs it, and its gate step is the allowlisted arming sequence. Any later
// drift in ci.yml fails here AND in the gate step itself, which runs the
// base-owned copy of this verifier against the head workflow.
test("the CLI reports the real workflow's armed wiring", () => {
  const result = spawnSync(process.execPath, [scriptPath], {
    cwd: repoRoot,
    encoding: "utf8",
  });
  assert.equal(result.status, 0);
  assert.match(result.stdout, /gate is wired into ci-success/);
  assert.equal(result.stderr, "");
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
});
