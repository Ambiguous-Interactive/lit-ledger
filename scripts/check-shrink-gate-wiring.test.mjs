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
const EXTRACTION = `the ${SHRINK_JOB} gate step must extract the gate scripts with "git archive \\"$BASE\\" … tar -x -C \\"$RUNNER_TEMP/shrink-guard-base\\""`;
const CLEAR = `the ${SHRINK_JOB} gate step must clear the extracted directory before extracting (rm -rf "$RUNNER_TEMP/shrink-guard-base", then mkdir -p "$RUNNER_TEMP/shrink-guard-base", before the git archive)`;
const EXTRACTION_CHAIN = `the ${SHRINK_JOB} gate step's extraction line must not chain or mask commands (no ";" and no "&&"/"||"; only the pipe into tar is allowed)`;
const CHECKER_PATH = `the ${SHRINK_JOB} gate step must invoke the checker from the base-extracted copy ($RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs)`;
const VERIFIER_PATH = `the ${SHRINK_JOB} gate step must invoke the wiring verifier from the base-extracted copy ($RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs)`;
const CHECKER_ARGS = `the ${SHRINK_JOB} gate step must invoke the checker with --repo="$GITHUB_WORKSPACE" --base="$BASE" --head=HEAD`;
const VERIFIER_ARGS = `the ${SHRINK_JOB} gate step must invoke the wiring verifier with --repo="$GITHUB_WORKSPACE"`;
const NODE_FIRST = `every gate-script invocation in the ${SHRINK_JOB} gate step must be a bare node command (the line must start with "node" and hold no command substitution)`;
const NOT_STANDALONE = `the ${SHRINK_JOB} gate step's gate-script invocations must be standalone (no ";", "&&", "||" or "|" on an invocation line)`;
const MUST_END_WITH_VERIFIER = `the ${SHRINK_JOB} gate step must end with the wiring-verifier invocation (nothing executable may follow it)`;
const CONDITION_CONTEXT = `the ${SHRINK_JOB} gate step must not run gate scripts negated or inside an if/while/until condition`;
const FLAT = `the ${SHRINK_JOB} gate step must be a flat sequence of simple commands (no if/while/until/for/case, no heredocs)`;
const ERREXIT = `the ${SHRINK_JOB} gate step must not disable errexit (no "set +e", "set +E" or "set +o errexit")`;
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
          rm -rf "$RUNNER_TEMP/shrink-guard-base"
          mkdir -p "$RUNNER_TEMP/shrink-guard-base"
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

// The gate step reduced to plain head-checkout invocations: no git archive
// extraction and no git show bootstrap fallback survive.
const gutGateStep = (lines) => {
  const step = lines.indexOf(`      - name: ${GATE_STEP_NAME}`);
  const run = lines.indexOf("        run: |", step);
  const next = lines.indexOf("      - name: Test allowlist shrink guard");
  assert.ok(step !== -1 && run !== -1 && next !== -1, "fixture anchors");
  return [
    ...lines.slice(0, run),
    "        run: |",
    '          node scripts/check-openapi-allowlist-shrink-only.mjs --base="HEAD^" --head=HEAD',
    '          node scripts/check-shrink-gate-wiring.mjs --repo="$GITHUB_WORKSPACE"',
    ...lines.slice(next),
  ];
};

// Appends a trailing command to the extracted checker invocation.
const maskCheckerInvocation = (mask) => (lines) =>
  lines.map((line) =>
    line.startsWith(
      `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs"`,
    )
      ? `${line} ${mask}`
      : line,
  );

// Replaces the extracted checker invocation with a node invocation of a
// different path (the head checkout's copy).
const headPathInvocation = (scriptPathLine) => (lines) =>
  lines.map((line) =>
    line.startsWith(
      `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs"`,
    )
      ? scriptPathLine
      : line,
  );

// Wraps the extracted checker invocation so the wrapper's status, not the
// script's, decides the line. The wrapped line keeps the run body's
// indentation: a column-0 line would truncate the jobs block.
const wrapCheckerInvocation = (wrap) => (lines) =>
  lines.map((line) =>
    line.startsWith(
      `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs"`,
    )
      ? `          ${wrap(line.trim())}`
      : line,
  );

// A trailing command on its own line after the verifier invocation.
const appendTrailingLine = (command) => (lines) => {
  const verifier = lines.findIndex(
    (line) =>
      line.startsWith(
        `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs"`,
      ) && line.includes(`--repo="$GITHUB_WORKSPACE"`),
  );
  assert.ok(verifier !== -1, "fixture anchors");
  return [
    ...lines.slice(0, verifier + 1),
    `          ${command}`,
    ...lines.slice(verifier + 1),
  ];
};

// Replaces the verifier invocation with a negated or condition-context one.
const verifierInvocationAs = (template) => (lines) =>
  lines.map((line) =>
    line.startsWith(
      `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs"`,
    )
      ? template
      : line,
  );

// Moves every required string into comments, leaving a benign true.
const requiredStringsOnlyInComments = (lines) => {
  const step = lines.indexOf(`      - name: ${GATE_STEP_NAME}`);
  const run = lines.indexOf("        run: |", step);
  const next = lines.indexOf("      - name: Test allowlist shrink guard");
  assert.ok(step !== -1 && run !== -1 && next !== -1, "fixture anchors");
  return [
    ...lines.slice(0, run),
    "        run: |",
    '          # git archive "$BASE" -- scripts/check-openapi-allowlist-shrink-only.mjs scripts/lib | tar -x -C "$RUNNER_TEMP/x"',
    '          # git show "$BASE":scripts/check-openapi-allowlist-shrink-only.mjs',
    '          # node "$RUNNER_TEMP/x/check-openapi-allowlist-shrink-only.mjs" --repo="$GITHUB_WORKSPACE"',
    '          # node "$RUNNER_TEMP/x/check-shrink-gate-wiring.mjs" --repo="$GITHUB_WORKSPACE"',
    "          true",
    ...lines.slice(next),
  ];
};

// The archive line replaced by an echo of the required string, and the
// extracted-path invocations gone: nothing extracts or runs from base.
const fakeExtraction = (lines) => {
  const step = lines.indexOf(`      - name: ${GATE_STEP_NAME}`);
  const run = lines.indexOf("        run: |", step);
  const next = lines.indexOf("      - name: Test allowlist shrink guard");
  assert.ok(step !== -1 && run !== -1 && next !== -1, "fixture anchors");
  return [
    ...lines.slice(0, run),
    "        run: |",
    `          echo 'git archive "$BASE"'`,
    "          true",
    ...lines.slice(next),
  ];
};

const withErrexitReset = (line) => (lines) => {
  const run = lines.indexOf("        run: |");
  return [
    ...lines.slice(0, run + 1),
    `          ${line}`,
    ...lines.slice(run + 1),
  ];
};

const withSetPlusE = withErrexitReset("set +e");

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

test("a gutted gate step fails the extraction and path invariants", () => {
  assert.deepEqual(inspectWorkflow(workflowFixture(gutGateStep)).failures, [
    EXTRACTION,
    CHECKER_PATH,
    VERIFIER_PATH,
    CHECKER_ARGS,
    VERIFIER_ARGS,
  ]);
});

test("a gate step whose invocations are chained fails the standalone rule", () => {
  // The required extraction strings can all survive while a chained or
  // backgrounded invocation reports the chain's status instead of the
  // script's: ; true, && true, || true, a bare ||, and a pipe all fail.
  for (const mask of [
    "; true",
    "&& true",
    "|| true",
    "|| :",
    "|| echo broken",
    "|| exit 0",
    "||",
    "| tee log",
  ]) {
    assert.deepEqual(
      inspectWorkflow(workflowFixture(maskCheckerInvocation(mask))).failures,
      [NOT_STANDALONE],
      mask,
    );
  }
  // The verifier invocation chained the same way fails the same rule, even
  // as the last line.
  assert.deepEqual(
    inspectWorkflow(workflowFixture(maskCheckerInvocation("; true"))).failures,
    [NOT_STANDALONE],
  );
});

test("a gate step with executable lines after the verifier fails the last-line rule", () => {
  assert.deepEqual(
    inspectWorkflow(workflowFixture(appendTrailingLine("true"))).failures,
    [MUST_END_WITH_VERIFIER],
  );
  assert.deepEqual(
    inspectWorkflow(workflowFixture(appendTrailingLine('echo "all green"')))
      .failures,
    [MUST_END_WITH_VERIFIER],
  );
  // Ending on the checker instead of the verifier is the same gap: the
  // verifier's verdict would never be the step's result.
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture((lines) => {
        const checker = lines.findIndex((line) =>
          line.startsWith(
            `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs"`,
          ),
        );
        const verifier = lines.findIndex((line) =>
          line.startsWith(
            `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs"`,
          ),
        );
        [lines[checker], lines[verifier]] = [lines[verifier], lines[checker]];
        return lines;
      }),
    ).failures,
    [MUST_END_WITH_VERIFIER],
  );
});

test("required strings in comments satisfy nothing", () => {
  assert.deepEqual(
    inspectWorkflow(workflowFixture(requiredStringsOnlyInComments)).failures,
    [
      EXTRACTION,
      CHECKER_PATH,
      VERIFIER_PATH,
      CHECKER_ARGS,
      VERIFIER_ARGS,
      MUST_END_WITH_VERIFIER,
    ],
  );
});

test("an invocation that is not a bare node command fails the strictness rule", () => {
  const extracted = `node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs" --repo="$GITHUB_WORKSPACE" --base="$BASE" --head=HEAD`;
  // Wrappers keep the required strings but report the wrapper's status.
  for (const wrapped of [
    `echo "$(${extracted})"`,
    "echo `" + extracted + "`",
  ]) {
    assert.deepEqual(
      inspectWorkflow(workflowFixture(wrapCheckerInvocation(() => wrapped)))
        .failures,
      [NODE_FIRST],
      wrapped,
    );
  }
  // Even a node-first line hides a substitution: the command node runs is
  // no longer the script's own text.
  for (const substituted of [
    `${extracted} --note="$(whoami)"`,
    `${extracted} --note=\`date\``,
  ]) {
    assert.deepEqual(
      inspectWorkflow(workflowFixture(wrapCheckerInvocation(() => substituted)))
        .failures,
      [NODE_FIRST],
      substituted,
    );
  }
});

test("an invocation of a head-checkout copy fails the extracted-path rule", () => {
  // The extraction line is present, so the path invariant can catch the
  // head-copy invocation; the arming arguments cannot be satisfied by a
  // line that never runs the extracted checker, so both rules fire.
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(
        headPathInvocation(
          '          node scripts/check-openapi-allowlist-shrink-only.mjs --repo="$GITHUB_WORKSPACE" --base="$BASE" --head=HEAD',
        ),
      ),
    ).failures,
    [CHECKER_PATH, CHECKER_ARGS],
  );
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(
        verifierInvocationAs(
          '          node scripts/check-shrink-gate-wiring.mjs --repo="$GITHUB_WORKSPACE"',
        ),
      ),
    ).failures,
    [VERIFIER_PATH, VERIFIER_ARGS],
  );
});

test("the checker invocation must carry the arming arguments", () => {
  // --base=HEAD --head=HEAD diffs nothing: the path is right, the
  // arguments are not.
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(
        headPathInvocation(
          '          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs" --repo="$GITHUB_WORKSPACE" --base=HEAD --head=HEAD',
        ),
      ),
    ).failures,
    [CHECKER_ARGS],
  );
});

test("the verifier invocation must carry --repo", () => {
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(
        verifierInvocationAs(
          '          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs"',
        ),
      ),
    ).failures,
    [VERIFIER_ARGS],
  );
});

test("an echoed extraction string with no extracted-path invocations fails", () => {
  assert.deepEqual(inspectWorkflow(workflowFixture(fakeExtraction)).failures, [
    EXTRACTION,
    CHECKER_PATH,
    VERIFIER_PATH,
    CHECKER_ARGS,
    VERIFIER_ARGS,
    MUST_END_WITH_VERIFIER,
  ]);
});

test("errexit can be disabled in every spelling", () => {
  for (const reset of ["set +e", "set +E", "set +o errexit", "SET +o Erre"]) {
    assert.deepEqual(
      inspectWorkflow(workflowFixture(withErrexitReset(reset))).failures,
      [ERREXIT],
      reset,
    );
  }
});

test("a negated or condition-context invocation fails the condition rule", () => {
  // A negated invocation is also not a bare node command, so the
  // strictness rule fires alongside the condition rule.
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(
        verifierInvocationAs(
          '          ! node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs" --repo="$GITHUB_WORKSPACE"',
        ),
      ),
    ).failures,
    [NODE_FIRST, CONDITION_CONTEXT],
  );
  // An if/while line also carries the ";" of its then/do clause, so the
  // standalone rule fires alongside the condition rule.
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(
        verifierInvocationAs(
          '          if node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs" --repo="$GITHUB_WORKSPACE"; then :; fi',
        ),
      ),
    ).failures,
    [NODE_FIRST, NOT_STANDALONE, CONDITION_CONTEXT, FLAT],
  );
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture(
        verifierInvocationAs(
          '          while node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs" --repo="$GITHUB_WORKSPACE"; do :; done',
        ),
      ),
    ).failures,
    [NODE_FIRST, NOT_STANDALONE, CONDITION_CONTEXT, FLAT],
  );
});

test("the gate step must stay a flat sequence of simple commands", () => {
  // A multiline condition hides the checker across lines that no per-line
  // rule can see; the flat-sequence rule rejects the structure itself.
  const wrapCheckerInIf = (lines) => {
    const checker = lines.findIndex((line) =>
      line.startsWith(
        `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs"`,
      ),
    );
    return [
      ...lines.slice(0, checker),
      "          if false; then",
      ...lines.slice(checker),
      "          fi",
    ];
  };
  assert.deepEqual(inspectWorkflow(workflowFixture(wrapCheckerInIf)).failures, [
    FLAT,
  ]);
  const wrapCheckerInWhile = (lines) => {
    const checker = lines.findIndex((line) =>
      line.startsWith(
        `          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs"`,
      ),
    );
    return [
      ...lines.slice(0, checker),
      "          while read -r line; do",
      ...lines.slice(checker),
      "          done",
    ];
  };
  assert.deepEqual(
    inspectWorkflow(workflowFixture(wrapCheckerInWhile)).failures,
    [FLAT],
  );
  // A heredoc could carry a fake script body past every line rule.
  assert.deepEqual(
    inspectWorkflow(workflowFixture(withErrexitReset("cat <<'EOF'"))).failures,
    [FLAT],
  );
});

test("a masked extraction line fails the extraction-chain rule", () => {
  // The pipe into tar is the one allowed chain; || true around the
  // extraction would leave stale or missing scripts behind silently.
  assert.deepEqual(
    inspectWorkflow(
      workflowFixture((lines) =>
        lines.map((line) =>
          line.includes(`git archive "$BASE"`) &&
          line.includes(`-C "$RUNNER_TEMP/shrink-guard-base"`)
            ? `${line} || true`
            : line,
        ),
      ),
    ).failures,
    [EXTRACTION_CHAIN],
  );
});

test("the extracted directory must be cleared, in order, before extracting", () => {
  // A previous step can prepopulate the extracted directory with
  // head-controlled scripts; without the clear they would survive.
  const dropClear = (lines) =>
    lines.filter((line) => !line.includes(`rm -rf "$RUNNER_TEMP/`));
  assert.deepEqual(inspectWorkflow(workflowFixture(dropClear)).failures, [
    CLEAR,
  ]);
  const mkdirBeforeRm = (lines) => {
    const rm = lines.findIndex((line) =>
      line.includes(`rm -rf "$RUNNER_TEMP/`),
    );
    const mkdir = lines.findIndex((line) =>
      line.includes(`mkdir -p "$RUNNER_TEMP/`),
    );
    [lines[rm], lines[mkdir]] = [lines[mkdir], lines[rm]];
    return lines;
  };
  assert.deepEqual(inspectWorkflow(workflowFixture(mkdirBeforeRm)).failures, [
    CLEAR,
  ]);
});

test("set +e anywhere in the effective run lines fails the masking rule", () => {
  assert.deepEqual(inspectWorkflow(workflowFixture(withSetPlusE)).failures, [
    ERREXIT,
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

  // A minimal workflow with the shrink job but no CI Success job: the run
  // block satisfies every run-block rule, so only the shape error fires.
  const noGateJob = [
    "name: CI",
    "jobs:",
    `  ${SHRINK_JOB}:`,
    "    steps:",
    `      - name: ${GATE_STEP_NAME}`,
    "        run: |",
    '          rm -rf "$RUNNER_TEMP/shrink-guard-base"',
    '          mkdir -p "$RUNNER_TEMP/shrink-guard-base"',
    '          git archive "$BASE" -- scripts | tar -x -C "$RUNNER_TEMP/shrink-guard-base"',
    '          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-openapi-allowlist-shrink-only.mjs" --repo="$GITHUB_WORKSPACE" --base="$BASE" --head=HEAD',
    '          node "$RUNNER_TEMP/shrink-guard-base/scripts/check-shrink-gate-wiring.mjs" --repo="$GITHUB_WORKSPACE"',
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

test("main reports the standalone rule next to a passing base-ownership invariant", async (t) => {
  const dir = tempDir(t, "shrink-wiring-masked-");
  const masked = join(dir, "ci.yml");
  writeFileSync(masked, workflowFixture(maskCheckerInvocation("|| true")));
  const run = await runVerifier([`--workflow=${masked}`]);
  assert.equal(run.code, 1);
  assert.match(run.err, /must be standalone/);
  assert.doesNotMatch(run.err, /must extract the gate scripts/);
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
