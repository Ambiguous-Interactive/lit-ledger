#!/usr/bin/env node
// Semantic guard for CI workflow trigger/cancellation/job-if policy.
//
// GitHub evaluates jobs.<job_id>.if before matrix expansion, and dependent
// jobs are skipped when needs fail unless a continuing expression such as
// always() is used. The CI workflow intentionally combines always() with the
// pull_request edited/base-change guard for jobs that emit prerequisite
// diagnostics, while all other jobs use the edited/base-change guard directly.
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parse } from "yaml";

export const CI_WORKFLOW_PATH = ".github/workflows/ci.yml";

export const EDITED_BASE_CHANGE_EXPR =
  "github.event_name != 'pull_request' || github.event.action != 'edited' || github.event.changes.base != null";
export const EDITED_EVENT_EXPR =
  "github.event_name != 'pull_request' || github.event.action != 'edited'";
export const EXPECTED_GUARD = `\${{ ${EDITED_BASE_CHANGE_EXPR} }}`;
export const EXPECTED_ALWAYS_GUARD = `\${{ always() && (${EDITED_BASE_CHANGE_EXPR}) }}`;
export const EXPECTED_CANCEL_IN_PROGRESS = `\${{ ${EDITED_EVENT_EXPR} }}`;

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

const expectedGuard = normalizeExpression(EXPECTED_GUARD);
const expectedAlwaysGuard = normalizeExpression(EXPECTED_ALWAYS_GUARD);
const expectedCancelInProgress = normalizeExpression(
  EXPECTED_CANCEL_IN_PROGRESS,
);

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

const runImportsPackage = (run, packageName) =>
  new RegExp(`await\\s+import\\(["']${packageName}["']\\)`).test(run);

const findStepIndex = (job, predicate) =>
  asArray(job?.steps).findIndex(
    (step) => step && typeof step === "object" && predicate(step),
  );

const record = (errors, message) => {
  errors.push(message);
};

export const checkCiWorkflowGuards = (workflow) => {
  const errors = [];
  if (!workflow || typeof workflow !== "object") {
    return ["workflow YAML must parse to a mapping"];
  }

  const trigger = workflow.on;
  const pullRequest = trigger?.pull_request;
  const pullTypes = asArray(pullRequest?.types);
  if (!pullTypes.includes("edited")) {
    record(
      errors,
      "pull_request.types must include edited so base-branch edits can refresh required checks",
    );
  }

  const cancelInProgress = normalizeExpression(
    workflow.concurrency?.["cancel-in-progress"],
  );
  if (cancelInProgress !== expectedCancelInProgress) {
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
    if (!job || typeof job !== "object" || Array.isArray(job)) {
      record(errors, `jobs.${jobId} must be a mapping`);
      continue;
    }
    const actual = normalizeJobIf(job.if);
    const expected = jobRequiresAlwaysGuard(job)
      ? expectedAlwaysGuard
      : expectedGuard;
    const expectedDisplay = jobRequiresAlwaysGuard(job)
      ? EXPECTED_ALWAYS_GUARD
      : EXPECTED_GUARD;
    if (actual !== expected) {
      record(errors, `jobs.${jobId}.if must be ${expectedDisplay}`);
    }
  }

  const devReliabilityJob = jobs["dev-script-reliability"];
  if (!devReliabilityJob || typeof devReliabilityJob !== "object") {
    record(errors, "jobs.dev-script-reliability must exist");
    return errors;
  }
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
    record(errors, "jobs.dev-script-reliability must run make dev-reliability");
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

  return errors;
};

const main = async () => {
  const args = process.argv.slice(2);
  if (args.includes("--help") || args.includes("-h")) {
    console.log(
      [
        "Usage: check-ci-workflow-guards.mjs [--file=PATH]",
        "",
        "Parses the CI workflow and enforces pull_request edited guard",
        "policy across concurrency and every job.",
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
