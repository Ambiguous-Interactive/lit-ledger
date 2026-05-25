#!/usr/bin/env node
// Semantic guard for CI workflow trigger/cancellation/job-if policy.
//
// The CI workflow publishes a single required status check ("CI Success", the
// ci-success gate job). A required check that is SKIPPED via a job-level `if:`
// counts as PASSING, and for one commit SHA the latest run of a check name
// wins. So a job-level `if:` that can be false on a pull_request — e.g. one
// triggered by `pull_request: edited` and guarded on github.event.action /
// github.event.changes.base — would let a trivial PR edit emit a skipped (=
// passing) gate and launder a red/pending gate into a FALSE GREEN. This guard
// FORBIDS that class and enforces the corrected design:
//   * pull_request.types must NOT include `edited`.
//   * concurrency.cancel-in-progress must be the literal `true`.
//   * normal jobs carry NO `if:`; diagnostics jobs (those with a "Verify ...
//     prerequisite" step) carry exactly `${{ always() }}`; the gate carries
//     exactly `${{ always() }}` so a failed dependency still produces a RED
//     gate (alls-green treats non-success as failure).
//   * NO job `if:` may reference github.event.action, 'edited', or
//     github.event.changes (these reintroduce the false-green class).
//   * every job declares timeout-minutes (hygiene + runaway-hang bound).
//   * live drift detection moved OUT of ci.yml into ruleset-drift.yml; this
//     guard now BANS a live-required-check job in ci.yml so it cannot creep
//     back into the PR gate (a PR/fork token cannot reliably read rulesets).
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parse } from "yaml";

export const CI_WORKFLOW_PATH = ".github/workflows/ci.yml";

// Required pull_request activity types. `edited` is intentionally absent: it
// must never be able to trigger the required gate (see header).
export const REQUIRED_PULL_REQUEST_TYPES = [
  "opened",
  "synchronize",
  "reopened",
];
export const FORBIDDEN_PULL_REQUEST_TYPE = "edited";

// Normal jobs carry NO `if:`. Diagnostics jobs and the gate carry exactly this.
export const ALWAYS_GUARD_EXPR = "always()";
export const EXPECTED_ALWAYS_GUARD = `\${{ ${ALWAYS_GUARD_EXPR} }}`;
// concurrency.cancel-in-progress must be the literal boolean true.
export const EXPECTED_CANCEL_IN_PROGRESS = true;
// Any job `if:` referencing one of these tokens reintroduces the false-green
// class (a pull_request-falsifiable guard on a required check). This list is a
// MESSAGE-QUALITY enhancement only: it lets the guard emit the targeted false-
// green diagnostic for the known edited-pattern tokens. The load-bearing checks
// are the exact-`${{ always() }}` requirement (diagnostics jobs + gate) and the
// no-`if` requirement (normal jobs) below — together those already reject ANY
// falsifiable `if` regardless of which tokens it references, so this list can be
// trimmed or extended without weakening the policy.
export const FORBIDDEN_IF_TOKENS = [
  "github.event.action",
  "'edited'",
  "github.event.changes",
];

export const GATE_JOB_ID = "ci-success";
export const GATE_ACTION_REF = "re-actors/alls-green@release/v1";
export const GATE_JOBS_INPUT = "${{ toJSON(needs) }}";
// live-required-check moved to ruleset-drift.yml; ci.yml must NOT define it.
export const LIVE_REQUIRED_CHECK_JOB_ID = "live-required-check";
export const LINT_FRONTEND_JOB_ID = "lint-frontend";
export const TEST_FRONTEND_JOB_ID = "test-frontend";
export const TEST_FRONTEND_E2E_JOB_ID = "test-frontend-e2e";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

const normalizeExpression = (value) => {
  if (typeof value !== "string") {
    return "";
  }
  let text = value.trim().replace(/\s+/g, " ");
  const wrapped = text.match(/^\$\{\{\s*(.*?)\s*\}\}$/);
  if (wrapped) {
    text = wrapped[1].trim().replace(/\s+/g, " ");
  }
  return text;
};

const normalizeJobIf = (value) => normalizeExpression(value);

const expectedAlwaysGuard = normalizeExpression(EXPECTED_ALWAYS_GUARD);

// A job `if:` is forbidden if it references any pull_request-falsifiable token.
const ifReferencesForbiddenToken = (value) => {
  const text = normalizeExpression(value);
  return FORBIDDEN_IF_TOKENS.find((token) => text.includes(token));
};

const asArray = (value) => {
  if (Array.isArray(value)) {
    return value;
  }
  if (value === undefined || value === null) {
    return [];
  }
  return [value];
};

const hasPrerequisiteDiagnosticsStep = (job) => {
  for (const step of asArray(job?.steps)) {
    if (!step || typeof step !== "object") {
      continue;
    }
    const stepIf = normalizeExpression(step.if);
    const name = typeof step.name === "string" ? step.name.toLowerCase() : "";
    if (
      stepIf.includes("needs.") &&
      stepIf.includes(".result") &&
      stepIf.includes("!= 'success'") &&
      name.includes("prerequisite")
    ) {
      return true;
    }
  }
  return false;
};

export const jobRequiresAlwaysGuard = (job) =>
  Object.hasOwn(job ?? {}, "needs") && hasPrerequisiteDiagnosticsStep(job);

const stepName = (step) =>
  step && typeof step.name === "string" ? step.name.trim() : "";

const stepRun = (step) =>
  step && typeof step.run === "string" ? step.run.trim() : "";

const stepUses = (step) =>
  step && typeof step.uses === "string" ? step.uses.trim() : "";

const runContainsLine = (run, line) =>
  run
    .split(/\r?\n/)
    .map((part) => part.trim())
    .includes(line);

const runContainsText = (run, text) => run.includes(text);

const runImportsPackage = (run, packageName) =>
  new RegExp(`await\\s+import\\(["']${packageName}["']\\)`).test(run);

const findStepIndex = (job, predicate) =>
  asArray(job?.steps).findIndex(
    (step) => step && typeof step === "object" && predicate(step),
  );

const record = (errors, message) => {
  errors.push(message);
};

const needsIncludes = (job, neededJobId) =>
  asArray(job?.needs).includes(neededJobId);

const requireRunStep = (job, errors, { jobId, name, line, text, message }) => {
  const index = findStepIndex(job, (step) => {
    if (stepName(step) !== name) {
      return false;
    }
    const run = stepRun(step);
    if (line !== undefined) {
      return runContainsLine(run, line);
    }
    return text !== undefined && runContainsText(run, text);
  });
  if (index === -1) {
    record(errors, message ?? `jobs.${jobId} must include step '${name}'`);
  }
  return index;
};

const validateFrontendJobs = (jobs, errors) => {
  const lintJob = jobs[LINT_FRONTEND_JOB_ID];
  if (!lintJob || typeof lintJob !== "object" || Array.isArray(lintJob)) {
    record(errors, `jobs.${LINT_FRONTEND_JOB_ID} must exist`);
  } else {
    for (const [name, line] of [
      ["Lint path-input convention", "make lint-path-inputs"],
      ["Lint media-source coverage", "make lint-source-coverage"],
      ["Lint safe HTML convention", "make lint-safe-html"],
      ["Lint media-type coverage", "make lint-media-type-coverage"],
      ["Lint stat-card link convention", "make lint-stat-card-link"],
    ]) {
      requireRunStep(lintJob, errors, {
        jobId: LINT_FRONTEND_JOB_ID,
        name,
        line,
        message: `jobs.${LINT_FRONTEND_JOB_ID} must run ${line}`,
      });
    }
  }

  const testJob = jobs[TEST_FRONTEND_JOB_ID];
  if (!testJob || typeof testJob !== "object" || Array.isArray(testJob)) {
    record(errors, `jobs.${TEST_FRONTEND_JOB_ID} must exist`);
  } else {
    if (!needsIncludes(testJob, LINT_FRONTEND_JOB_ID)) {
      record(
        errors,
        `jobs.${TEST_FRONTEND_JOB_ID}.needs must include ${LINT_FRONTEND_JOB_ID}`,
      );
    }
    requireRunStep(testJob, errors, {
      jobId: TEST_FRONTEND_JOB_ID,
      name: "Typecheck test sources",
      line: "npm run typecheck:test --workspace web",
      message: `jobs.${TEST_FRONTEND_JOB_ID} must typecheck web test sources`,
    });
    const unitTestIndex = requireRunStep(testJob, errors, {
      jobId: TEST_FRONTEND_JOB_ID,
      name: "Run tests",
      line: "npm run test --workspace web",
      message: `jobs.${TEST_FRONTEND_JOB_ID} must run Vitest on non-Linux matrix legs`,
    });
    if (
      unitTestIndex !== -1 &&
      normalizeExpression(asArray(testJob.steps)[unitTestIndex]?.if) !==
        "matrix.os != 'ubuntu-latest'"
    ) {
      record(
        errors,
        `jobs.${TEST_FRONTEND_JOB_ID} Run tests step must be limited to non-Linux matrix legs`,
      );
    }
    const coverageIndex = requireRunStep(testJob, errors, {
      jobId: TEST_FRONTEND_JOB_ID,
      name: "Run tests with coverage",
      line: "npm run test:coverage --workspace web",
      message: `jobs.${TEST_FRONTEND_JOB_ID} must run gated web coverage on Ubuntu`,
    });
    if (
      coverageIndex !== -1 &&
      normalizeExpression(asArray(testJob.steps)[coverageIndex]?.if) !==
        "matrix.os == 'ubuntu-latest'"
    ) {
      record(
        errors,
        `jobs.${TEST_FRONTEND_JOB_ID} coverage step must be limited to the Ubuntu matrix leg`,
      );
    }
  }

  const e2eJob = jobs[TEST_FRONTEND_E2E_JOB_ID];
  if (!e2eJob || typeof e2eJob !== "object" || Array.isArray(e2eJob)) {
    record(errors, `jobs.${TEST_FRONTEND_E2E_JOB_ID} must exist`);
  } else {
    if (!needsIncludes(e2eJob, LINT_FRONTEND_JOB_ID)) {
      record(
        errors,
        `jobs.${TEST_FRONTEND_E2E_JOB_ID}.needs must include ${LINT_FRONTEND_JOB_ID}`,
      );
    }
    for (const [name, line] of [
      ["Typecheck Playwright specs", "npm run typecheck:e2e --workspace web"],
      ["Build frontend", "npm run build --workspace web"],
      [
        "Install Playwright browser",
        "npm exec --workspace web -- playwright install --with-deps chromium",
      ],
      ["Run Playwright tests", "npm run test:e2e --workspace web"],
    ]) {
      requireRunStep(e2eJob, errors, {
        jobId: TEST_FRONTEND_E2E_JOB_ID,
        name,
        line,
        message: `jobs.${TEST_FRONTEND_E2E_JOB_ID} must run ${line}`,
      });
    }
  }
};

const validateGateJob = (jobs, errors) => {
  const gate = jobs[GATE_JOB_ID];
  if (!gate || typeof gate !== "object" || Array.isArray(gate)) {
    record(errors, `jobs.${GATE_JOB_ID} gate job must exist`);
    return;
  }
  // (a) must carry exactly the always-guard. A forbidden-token reference is
  // reported with the targeted false-green message so the intent is obvious.
  const gateForbiddenToken = ifReferencesForbiddenToken(gate.if);
  if (gateForbiddenToken) {
    record(
      errors,
      `jobs.${GATE_JOB_ID}.if must not reference ${gateForbiddenToken}; a required gate that can be false on a pull_request launders a red gate into a false green`,
    );
  } else if (normalizeJobIf(gate.if) !== expectedAlwaysGuard) {
    record(errors, `jobs.${GATE_JOB_ID}.if must be ${EXPECTED_ALWAYS_GUARD}`);
  }
  // (b) needs must be exactly every OTHER job id
  const allOtherIds = Object.keys(jobs)
    .filter((id) => id !== GATE_JOB_ID)
    .sort();
  const gateNeeds = [...new Set(asArray(gate.needs))];
  if (gateNeeds.includes(GATE_JOB_ID)) {
    record(errors, `jobs.${GATE_JOB_ID}.needs must not include itself`);
  }
  const missing = allOtherIds.filter((id) => !gateNeeds.includes(id));
  for (const id of missing) {
    record(
      errors,
      `jobs.${GATE_JOB_ID}.needs must include every CI job; missing: ${id}`,
    );
  }
  const extra = gateNeeds
    .filter((id) => id !== GATE_JOB_ID && !allOtherIds.includes(id))
    .sort();
  for (const id of extra) {
    record(errors, `jobs.${GATE_JOB_ID}.needs references unknown job: ${id}`);
  }
  // (c) exactly one step using the pinned alls-green action with toJSON(needs)
  const steps = asArray(gate.steps);
  if (steps.length !== 1) {
    record(
      errors,
      `jobs.${GATE_JOB_ID} must have exactly one step (the alls-green gate)`,
    );
  }
  const step = steps[0];
  if (stepUses(step) !== GATE_ACTION_REF) {
    record(errors, `jobs.${GATE_JOB_ID} step must use ${GATE_ACTION_REF}`);
  }
  const jobsInput = step && step.with ? step.with.jobs : undefined;
  if (typeof jobsInput !== "string" || jobsInput.trim() !== GATE_JOBS_INPUT) {
    record(
      errors,
      `jobs.${GATE_JOB_ID} step must pass jobs: ${GATE_JOBS_INPUT}`,
    );
  }
  // (d) the step's with must contain ONLY the jobs key; allowed-failures /
  // allowed-skips (or any other key) would let jobs fail/skip without failing
  // the gate.
  const withObj =
    step &&
    step.with &&
    typeof step.with === "object" &&
    !Array.isArray(step.with)
      ? step.with
      : {};
  const unexpectedWith = Object.keys(withObj)
    .filter((key) => key !== "jobs")
    .sort();
  for (const key of unexpectedWith) {
    record(
      errors,
      `jobs.${GATE_JOB_ID} step must not set with.${key} (only jobs is allowed; allowed-failures/allowed-skips would weaken the gate)`,
    );
  }
  // (e) a truthy continue-on-error on the gate job or its step makes the job
  // report success even when alls-green fails.
  if (
    gate["continue-on-error"] === true ||
    gate["continue-on-error"] === "true"
  ) {
    record(errors, `jobs.${GATE_JOB_ID} must not set continue-on-error`);
  }
  if (
    step &&
    (step["continue-on-error"] === true || step["continue-on-error"] === "true")
  ) {
    record(errors, `jobs.${GATE_JOB_ID} step must not set continue-on-error`);
  }
  // (f) a step-level if could skip the actual alls-green verification while the
  // job still passes. The gate step must have NO if.
  if (step && Object.hasOwn(step, "if")) {
    record(errors, `jobs.${GATE_JOB_ID} step must not set a step-level if`);
  }
};

export const checkCiWorkflowGuards = (workflow) => {
  const errors = [];
  if (!workflow || typeof workflow !== "object") {
    return ["workflow YAML must parse to a mapping"];
  }

  const trigger = workflow.on;
  const pullRequest = trigger?.pull_request;
  const pullTypes = asArray(pullRequest?.types);
  if (pullTypes.includes(FORBIDDEN_PULL_REQUEST_TYPE)) {
    record(
      errors,
      `pull_request.types must NOT include ${FORBIDDEN_PULL_REQUEST_TYPE}: a required gate triggered by an edited PR can emit a skipped (= passing) run that launders a red gate into a false green`,
    );
  }
  for (const requiredType of REQUIRED_PULL_REQUEST_TYPES) {
    if (!pullTypes.includes(requiredType)) {
      record(errors, `pull_request.types must include ${requiredType}`);
    }
  }

  // cancel-in-progress must be the literal boolean true (not an expression):
  // PR/push/merge_group keyspaces are disjoint in the concurrency group, so
  // true never cross-cancels and there is no edited-carve-out to preserve.
  const cancelInProgress = workflow.concurrency?.["cancel-in-progress"];
  if (cancelInProgress !== EXPECTED_CANCEL_IN_PROGRESS) {
    record(
      errors,
      `concurrency.cancel-in-progress must be ${EXPECTED_CANCEL_IN_PROGRESS}`,
    );
  }

  const jobs = workflow.jobs;
  if (!jobs || typeof jobs !== "object" || Array.isArray(jobs)) {
    record(errors, "jobs must be a mapping");
    return errors;
  }

  for (const [jobId, job] of Object.entries(jobs)) {
    // Every job (gate included) must declare a timeout-minutes cap so a runaway
    // hang is bounded instead of consuming the full 6h runner budget.
    if (job && typeof job === "object" && !Array.isArray(job)) {
      const timeout = job["timeout-minutes"];
      if (typeof timeout !== "number" || !Number.isFinite(timeout)) {
        record(errors, `jobs.${jobId} must declare a numeric timeout-minutes`);
      }
    }
    if (jobId === GATE_JOB_ID) continue; // gate `if`/needs validated by validateGateJob
    if (!job || typeof job !== "object" || Array.isArray(job)) {
      record(errors, `jobs.${jobId} must be a mapping`);
      continue;
    }
    // No job `if:` may reference a pull_request-falsifiable token; such a guard
    // on any job feeding a required gate reintroduces the false-green class.
    const forbiddenToken = ifReferencesForbiddenToken(job.if);
    if (forbiddenToken) {
      record(
        errors,
        `jobs.${jobId}.if must not reference ${forbiddenToken}; a pull_request-falsifiable job if can launder a red gate into a false green`,
      );
      continue;
    }
    // Diagnostics jobs (a "Verify ... prerequisite" step) carry exactly
    // `${{ always() }}` so they RUN and fail loudly when an upstream lint
    // fails. Every other job carries NO `if:` and runs on every triggering
    // event.
    if (jobRequiresAlwaysGuard(job)) {
      if (normalizeJobIf(job.if) !== expectedAlwaysGuard) {
        record(errors, `jobs.${jobId}.if must be ${EXPECTED_ALWAYS_GUARD}`);
      }
    } else if (Object.hasOwn(job, "if")) {
      record(
        errors,
        `jobs.${jobId} must not declare an if (normal jobs run on every triggering event)`,
      );
    }
  }

  // Record-and-CONTINUE if dev-script-reliability is missing: its absence does
  // not prevent the downstream validators (validateFrontendJobs, the live-
  // required-check ban, validateGateJob) from running, so a single run should
  // still report the full set of violations rather than letting one structural
  // error mask the gate checks. Only the step-ordering checks below (which read
  // this job's steps) are skipped when the job is absent.
  const devReliabilityJob = jobs["dev-script-reliability"];
  if (!devReliabilityJob || typeof devReliabilityJob !== "object") {
    record(errors, "jobs.dev-script-reliability must exist");
  } else {
    const setupNodeIndex = findStepIndex(
      devReliabilityJob,
      (step) =>
        stepName(step) === "Setup Node.js" &&
        stepUses(step).startsWith("actions/setup-node@"),
    );
    const installNodeDepsIndex = findStepIndex(
      devReliabilityJob,
      (step) =>
        stepName(step) === "Install Node workspace dependencies" &&
        runContainsLine(stepRun(step), "npm ci"),
    );
    const diagnosticsIndex = findStepIndex(
      devReliabilityJob,
      (step) =>
        stepName(step) === "Diagnostics (dev reliability toolchain)" &&
        runImportsPackage(stepRun(step), "yaml"),
    );
    const runReliabilityIndex = findStepIndex(
      devReliabilityJob,
      (step) =>
        stepName(step) === "Run dev reliability checks" &&
        runContainsLine(stepRun(step), "make dev-reliability"),
    );

    if (setupNodeIndex === -1) {
      record(
        errors,
        "jobs.dev-script-reliability must setup Node.js before npm-based script contracts",
      );
    }
    if (installNodeDepsIndex === -1) {
      record(
        errors,
        "jobs.dev-script-reliability must run npm ci before make dev-reliability",
      );
    }
    if (diagnosticsIndex === -1) {
      record(
        errors,
        "jobs.dev-script-reliability must verify yaml imports before make dev-reliability",
      );
    }
    if (runReliabilityIndex === -1) {
      record(
        errors,
        "jobs.dev-script-reliability must run make dev-reliability",
      );
    }
    if (
      setupNodeIndex !== -1 &&
      installNodeDepsIndex !== -1 &&
      setupNodeIndex > installNodeDepsIndex
    ) {
      record(
        errors,
        "jobs.dev-script-reliability must setup Node.js before npm ci",
      );
    }
    if (
      installNodeDepsIndex !== -1 &&
      diagnosticsIndex !== -1 &&
      installNodeDepsIndex > diagnosticsIndex
    ) {
      record(
        errors,
        "jobs.dev-script-reliability must run npm ci before yaml import diagnostics",
      );
    }
    if (
      installNodeDepsIndex !== -1 &&
      runReliabilityIndex !== -1 &&
      installNodeDepsIndex > runReliabilityIndex
    ) {
      record(
        errors,
        "jobs.dev-script-reliability must run npm ci before make dev-reliability",
      );
    }
    if (
      diagnosticsIndex !== -1 &&
      runReliabilityIndex !== -1 &&
      diagnosticsIndex > runReliabilityIndex
    ) {
      record(
        errors,
        "jobs.dev-script-reliability must verify yaml imports before make dev-reliability",
      );
    }
  }

  validateFrontendJobs(jobs, errors);

  // Live drift detection lives in .github/workflows/ruleset-drift.yml (a
  // non-fork context where the token can actually read base-repo rulesets).
  // ci.yml must NOT define a live-required-check job, or it would re-enter the
  // PR gate's needs and fail every fork PR (read-only fork tokens) / flake on
  // same-repo PRs (low-priv tokens get empty ruleset data) — which the gate
  // then launders. Ban it so it cannot creep back.
  if (Object.hasOwn(jobs, LIVE_REQUIRED_CHECK_JOB_ID)) {
    record(
      errors,
      `jobs.${LIVE_REQUIRED_CHECK_JOB_ID} must NOT be defined in ${CI_WORKFLOW_PATH}; live drift detection runs in ruleset-drift.yml so a PR/fork token cannot make the gate red`,
    );
  }

  validateGateJob(jobs, errors);

  return errors;
};

const main = async () => {
  const args = process.argv.slice(2);
  if (args.includes("--help") || args.includes("-h")) {
    console.log(
      [
        "Usage: check-ci-workflow-guards.mjs [--file=PATH]",
        "",
        "Parses the CI workflow and enforces the single-required-gate policy:",
        "no pull_request 'edited' trigger, cancel-in-progress: true, no",
        "pull_request-falsifiable job if (no edited/event.action/changes refs),",
        "diagnostics + gate jobs use ${{ always() }}, every job declares a",
        "timeout-minutes, and no live-required-check job (moved to",
        "ruleset-drift.yml).",
      ].join("\n"),
    );
    return;
  }

  const unknown = args.find((arg) => !arg.startsWith("--file="));
  if (unknown) {
    console.error(`unknown argument: ${unknown}`);
    process.exit(2);
  }

  const fileArg = args.find((arg) => arg.startsWith("--file="));
  const filePath = fileArg ? fileArg.slice("--file=".length) : CI_WORKFLOW_PATH;
  const absolutePath = resolve(repoRoot, filePath);
  let workflow;
  try {
    workflow = parse(await readFile(absolutePath, "utf8"));
  } catch (error) {
    console.error(`cannot read or parse ${filePath}: ${error.message}`);
    process.exit(2);
  }

  const errors = checkCiWorkflowGuards(workflow);
  if (errors.length > 0) {
    console.error(`CI workflow guard violations (${errors.length}):`);
    for (const error of errors) {
      console.error(`- ${error}`);
    }
    process.exit(1);
  }
  console.log("CI workflow guard policy passed");
};

if (import.meta.url === `file://${process.argv[1]}`) {
  await main();
}
