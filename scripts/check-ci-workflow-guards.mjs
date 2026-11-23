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
//     prerequisite" step) carry exactly `${{ !cancelled() }}`; the gate carries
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
import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

export const CI_WORKFLOW_PATH = ".github/workflows/ci.yml";
// Nightly race detector workflow. Its existence is part of the cadence policy
// (.llm/context.md rule 53): -race moved OUT of the PR-path test-backend job
// and INTO this scheduled workflow so PR feedback stays fast while we still
// catch concurrency bugs before they land in a release.
export const CI_NIGHTLY_RACE_WORKFLOW_PATH =
  ".github/workflows/ci-nightly-race.yml";
export const CI_NIGHTLY_RACE_JOB_ID = "test-backend-race";
export const CI_NIGHTLY_RACE_REQUIRED_OS = ["ubuntu-latest", "macos-latest"];
export const CI_NIGHTLY_RACE_RUNS_ON = "${{ matrix.os }}";
export const CI_NIGHTLY_RACE_FORBIDDEN_COVERAGE_FLAGS = [
  "-cover",
  "-covermode",
  "-coverpkg",
  "-coverprofile",
];

// Required pull_request activity types. `edited` is intentionally absent: it
// must never be able to trigger the required gate (see header).
export const REQUIRED_PULL_REQUEST_TYPES = [
  "opened",
  "synchronize",
  "reopened",
];
export const FORBIDDEN_PULL_REQUEST_TYPE = "edited";

// Normal jobs carry no `if:`. The required gate and diagnostics use exact guards.
export const ALWAYS_GUARD_EXPR = "always()";
export const EXPECTED_ALWAYS_GUARD = `\${{ ${ALWAYS_GUARD_EXPR} }}`;
export const EXPECTED_DIAGNOSTICS_GUARD = "${{ !cancelled() }}";
// concurrency.cancel-in-progress must be the literal boolean true.
export const EXPECTED_CANCEL_IN_PROGRESS = true;
// Any job `if:` referencing one of these tokens reintroduces the false-green
// class (a pull_request-falsifiable guard on a required check). This list is a
// MESSAGE-QUALITY enhancement only: it lets the guard emit the targeted false-
// green diagnostic for the known edited-pattern tokens. The load-bearing checks
// are the exact conditions for diagnostic jobs and the gate, and the no-`if`
// requirement for normal jobs below — together those already reject ANY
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
export const PLAN_DOC_CONSISTENCY_JOB_ID = "plan-doc-consistency";
export const TEST_FRONTEND_E2E_DIAGNOSTICS_ACTION_REF =
  "actions/upload-artifact@v7";
export const DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID =
  "dev-script-reliability-windows";
export const DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER = "windows-11-arm";
export const DEV_SCRIPT_RELIABILITY_WINDOWS_MIN_TIMEOUT_MINUTES = 30;
export const API_CONTRACTS_JOB_ID = "api-contracts";
// Race/coverage cadence policy (see .llm/context.md rule 53). The PR/push/
// merge_group `test-backend` job MUST NOT pass -race or -coverprofile (their
// combined 10x + atomic-mode tax drove Ubuntu wall time to ~25m, baseline run
// 26410873805). -race lives in ci-nightly-race.yml; -coverprofile lives in
// the sibling `test-backend-coverage` job (ubuntu-only, no -race).
export const TEST_BACKEND_JOB_ID = "test-backend";
export const TEST_BACKEND_COVERAGE_JOB_ID = "test-backend-coverage";
export const TEST_BACKEND_FORBIDDEN_GO_TEST_FLAGS = ["-race", "-coverprofile"];
export const TEST_BACKEND_COVERAGE_REQUIRED_GO_TEST_FLAG = "-coverprofile";
export const TEST_BACKEND_COVERAGE_FORBIDDEN_GO_TEST_FLAG = "-race";
export const TEST_BACKEND_COVERAGE_RUNS_ON = "ubuntu-latest";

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
const expectedDiagnosticsGuard = normalizeExpression(EXPECTED_DIAGNOSTICS_GUARD);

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

export const jobRequiresDiagnosticsGuard = (job) =>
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

const hasOwn = (object, key) =>
  Boolean(object && Object.prototype.hasOwnProperty.call(object, key));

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

const requireStrictRunStep = (
  job,
  errors,
  { jobId, name, line, text, message, label = name },
) => {
  const index = requireRunStep(job, errors, {
    jobId,
    name,
    line,
    text,
    message,
  });
  const step = asArray(job?.steps)[index];
  if (hasOwn(step, "continue-on-error")) {
    record(
      errors,
      `jobs.${jobId} ${label} step must not set continue-on-error`,
    );
  }
  if (hasOwn(step, "if")) {
    record(errors, `jobs.${jobId} ${label} step must not set if`);
  }
  if (step && line !== undefined && stepRun(step) !== line) {
    record(errors, `jobs.${jobId} ${label} step must run exactly ${line}`);
  }
  return index;
};

const requireUsesStep = (job, errors, { jobId, name, uses, message }) => {
  const index = findStepIndex(
    job,
    (step) => stepName(step) === name && step.uses === uses,
  );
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
      ["Lint design-system contracts", "make lint-design-system-contracts"],
    ]) {
      requireStrictRunStep(lintJob, errors, {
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
    const e2eRunStepIndexes = new Map();
    for (const [name, line] of [
      ["Typecheck Playwright specs", "npm run typecheck:e2e --workspace web"],
      ["Build frontend", "npm run build --workspace web"],
      [
        "Install Playwright browser",
        "npm exec --workspace web -- playwright install --with-deps chromium",
      ],
      ["Run Playwright tests", "npm run test:e2e --workspace web"],
    ]) {
      const index = requireRunStep(e2eJob, errors, {
        jobId: TEST_FRONTEND_E2E_JOB_ID,
        name,
        line,
        message: `jobs.${TEST_FRONTEND_E2E_JOB_ID} must run ${line}`,
      });
      e2eRunStepIndexes.set(name, index);
    }
    const diagnosticsIndex = requireUsesStep(e2eJob, errors, {
      jobId: TEST_FRONTEND_E2E_JOB_ID,
      name: "Upload Playwright diagnostics",
      uses: TEST_FRONTEND_E2E_DIAGNOSTICS_ACTION_REF,
      message: `jobs.${TEST_FRONTEND_E2E_JOB_ID} must upload Playwright diagnostics with ${TEST_FRONTEND_E2E_DIAGNOSTICS_ACTION_REF}`,
    });
    if (diagnosticsIndex !== -1) {
      const diagnosticsStep = asArray(e2eJob.steps)[diagnosticsIndex];
      const runPlaywrightIndex =
        e2eRunStepIndexes.get("Run Playwright tests") ?? -1;
      if (runPlaywrightIndex !== -1 && diagnosticsIndex < runPlaywrightIndex) {
        record(
          errors,
          `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics upload must run after Playwright tests`,
        );
      }
      if (normalizeExpression(diagnosticsStep.if) !== "failure()") {
        record(
          errors,
          `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics upload must run on failure() only`,
        );
      }
      const artifactWith = diagnosticsStep.with;
      if (
        !artifactWith ||
        typeof artifactWith !== "object" ||
        Array.isArray(artifactWith)
      ) {
        record(
          errors,
          `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics upload must configure artifact inputs`,
        );
      } else {
        if (artifactWith.name !== "frontend-e2e-diagnostics") {
          record(
            errors,
            `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics artifact must be named frontend-e2e-diagnostics`,
          );
        }
        const artifactPaths = String(artifactWith.path ?? "")
          .split(/\r?\n/)
          .map((path) => path.trim())
          .filter(Boolean);
        if (
          artifactPaths.length !== 1 ||
          artifactPaths[0] !== "web/test-results"
        ) {
          record(
            errors,
            `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics artifact path must be exactly web/test-results`,
          );
        }
        if (artifactWith["if-no-files-found"] !== "warn") {
          record(
            errors,
            `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics artifact must warn when files are absent`,
          );
        }
      }
    }
  }
};

const validatePlanDocConsistencyJob = (jobs, errors) => {
  const job = jobs[PLAN_DOC_CONSISTENCY_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} must exist`);
    return;
  }

  if (hasOwn(job, "continue-on-error")) {
    record(
      errors,
      `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} must not set continue-on-error`,
    );
  }

  for (const { name, line, label } of [
    {
      name: "Run PLAN.md low-cost AWS contract",
      line: "node scripts/check-plan-aws-lowcost.mjs",
      label: "PLAN.md low-cost AWS contract",
    },
    {
      name: "Run PLAN.md low-cost AWS contract tests",
      line: "node --test scripts/check-plan-aws-lowcost.test.mjs",
      label: "PLAN.md low-cost AWS contract tests",
    },
  ]) {
    requireStrictRunStep(job, errors, {
      jobId: PLAN_DOC_CONSISTENCY_JOB_ID,
      name,
      line,
      label,
      message: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} must run ${line}`,
    });
  }
};

const jobRunsOnWindowsArm64 = (job) => {
  const runsOn = job?.["runs-on"];
  if (runsOn === DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER) {
    return true;
  }
  if (typeof runsOn === "string" && runsOn.includes("matrix.")) {
    const matrix = job?.strategy?.matrix;
    const osValues = asArray(matrix?.os);
    return osValues.includes(DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER);
  }
  if (Array.isArray(runsOn)) {
    return runsOn.includes(DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER);
  }
  return false;
};

const validateWindowsDevReliabilityJob = (jobs, errors) => {
  const job = jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must exist`);
    return;
  }

  if (!jobRunsOnWindowsArm64(job)) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run on ${DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER}`,
    );
  }
  if (
    typeof job["timeout-minutes"] === "number" &&
    job["timeout-minutes"] < DEV_SCRIPT_RELIABILITY_WINDOWS_MIN_TIMEOUT_MINUTES
  ) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID}.timeout-minutes must be at least ${DEV_SCRIPT_RELIABILITY_WINDOWS_MIN_TIMEOUT_MINUTES} because the Windows ARM64 lane performs npm ci plus an auto-heal clean/reinstall smoke`,
    );
  }

  const setupNodeIndex = findStepIndex(
    job,
    (step) =>
      stepName(step) === "Setup Node.js" &&
      stepUses(step).startsWith("actions/setup-node@"),
  );
  const npmCiIndex = findStepIndex(
    job,
    (step) =>
      stepName(step) === "Install Node workspace dependencies" &&
      runContainsLine(stepRun(step), "npm ci"),
  );
  // Layer 4 (Plan 17): the Windows lane MUST run an import.meta.resolve probe
  // from web/ against @lit-ledger/api-client so a silent npm-ci workspace-
  // symlink failure on Windows (the exact bug the user reported: Vite
  // "Failed to resolve import @lit-ledger/api-client" while the launcher
  // declared STATE: running) becomes a CI red instead of a runtime surprise.
  // The probe lives BEFORE the vite-smoke step because a broken workspace
  // makes the vite-smoke pass misleading. The contract pins both the probe
  // existence and its placement (before vite-smoke).
  const workspaceProbeIndex = findStepIndex(
    job,
    (step) =>
      stepName(step) === "Verify workspace resolution from web" &&
      runContainsText(stepRun(step), "node --input-type=module -e") &&
      runContainsText(stepRun(step), "import.meta.resolve") &&
      runContainsText(stepRun(step), "@lit-ledger/api-client"),
  );
  // Layer 4 (Plan 17): the Windows lane MUST also exercise the launcher's
  // auto-heal path end-to-end on a real Windows runner: delete
  // node_modules/@lit-ledger/, confirm the probe fails (sanity), invoke
  // scripts/clean-node-modules.ps1 + reinstall, and re-probe. This proves
  // the heal code WORKS (not just that it exists in the launcher source).
  // Pinned BEFORE vite-smoke so the heal restores workspace state before
  // the smoke runs; matches the launcher's verify-then-heal flow.
  const workspaceHealIndex = findStepIndex(
    job,
    (step) =>
      stepName(step) === "Verify auto-heal restores workspace packages" &&
      runContainsText(stepRun(step), "node_modules/@lit-ledger") &&
      runContainsText(stepRun(step), "./scripts/clean-node-modules.ps1") &&
      runContainsText(stepRun(step), "import.meta.resolve"),
  );
  const viteSmokeIndex = findStepIndex(
    job,
    (step) =>
      stepName(step) === "Verify Vite workspace executable" &&
      runContainsLine(
        stepRun(step),
        "npm exec --no --workspace web -- vite --version",
      ),
  );
  const ps1TestIndex = findStepIndex(
    job,
    (step) =>
      stepName(step) === "Run dev.ps1 PowerShell tests" &&
      runContainsLine(stepRun(step), "./scripts/dev.ps1.test.ps1"),
  );

  if (setupNodeIndex === -1) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must setup Node.js before npm-based Windows launcher checks`,
    );
  }
  if (npmCiIndex === -1) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run npm ci before Windows launcher checks`,
    );
  }
  if (workspaceProbeIndex === -1) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run a 'Verify workspace resolution from web' step that probes import.meta.resolve('@lit-ledger/api-client') via node --input-type=module -e (mirrors the launcher's Test-WorkspaceResolution; required so a silent npm-ci workspace-symlink failure on Windows is caught in CI)`,
    );
  }
  if (workspaceHealIndex === -1) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run a 'Verify auto-heal restores workspace packages' step that deletes node_modules/@lit-ledger, invokes ./scripts/clean-node-modules.ps1, and re-probes import.meta.resolve (proves the launcher's auto-heal path works end-to-end on Windows)`,
    );
  }
  if (viteSmokeIndex === -1) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run npm exec --no --workspace web -- vite --version`,
    );
  }
  if (ps1TestIndex === -1) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run ./scripts/dev.ps1.test.ps1`,
    );
  }

  if (
    setupNodeIndex !== -1 &&
    npmCiIndex !== -1 &&
    setupNodeIndex > npmCiIndex
  ) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must setup Node.js before npm ci`,
    );
  }
  if (
    npmCiIndex !== -1 &&
    workspaceProbeIndex !== -1 &&
    npmCiIndex > workspaceProbeIndex
  ) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run npm ci before the workspace-resolution probe`,
    );
  }
  if (
    workspaceProbeIndex !== -1 &&
    viteSmokeIndex !== -1 &&
    workspaceProbeIndex > viteSmokeIndex
  ) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run the workspace-resolution probe before the Vite workspace smoke check (otherwise a broken workspace makes the vite-smoke pass misleading)`,
    );
  }
  if (
    workspaceHealIndex !== -1 &&
    viteSmokeIndex !== -1 &&
    workspaceHealIndex > viteSmokeIndex
  ) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run the auto-heal smoke before the Vite workspace smoke check (the heal restores workspace state before downstream steps run)`,
    );
  }
  if (
    npmCiIndex !== -1 &&
    viteSmokeIndex !== -1 &&
    npmCiIndex > viteSmokeIndex
  ) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run npm ci before the Vite workspace smoke check`,
    );
  }
  if (
    viteSmokeIndex !== -1 &&
    ps1TestIndex !== -1 &&
    viteSmokeIndex > ps1TestIndex
  ) {
    record(
      errors,
      `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must verify Vite before dev.ps1 tests`,
    );
  }
};

const validateApiContractsJob = (jobs, errors) => {
  const job = jobs[API_CONTRACTS_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${API_CONTRACTS_JOB_ID} must exist`);
    return;
  }

  const requiredRuns = [
    "npm run typecheck:mobile",
    "npm run check:mobile-unused-exports",
    "npm run test:mobile-unused-exports",
  ];
  const indexes = requiredRuns.map((line) => {
    const index = findStepIndex(job, (step) =>
      runContainsLine(stepRun(step), line),
    );
    if (index === -1) {
      record(errors, `jobs.${API_CONTRACTS_JOB_ID} must run ${line}`);
    }
    return index;
  });

  for (let index = 1; index < requiredRuns.length; index += 1) {
    const previousIndex = indexes[index - 1];
    const currentIndex = indexes[index];
    if (
      previousIndex !== -1 &&
      currentIndex !== -1 &&
      previousIndex > currentIndex
    ) {
      record(
        errors,
        `jobs.${API_CONTRACTS_JOB_ID} must run ${requiredRuns[index - 1]} before ${requiredRuns[index]}`,
      );
    }
  }
};

// Extract every `go test ...` invocation (each possibly multi-line via bash
// line continuations) from a run-block string. Strips bash `#` comments first
// so that prose mentioning flags like `-race` (which is exactly what every
// comment in the policy-aware run-blocks does) does not register as a flag.
// Returns an array of flattened invocation strings (one per `go test` line).
// A malicious or careless PR could place multiple `go test` invocations in a
// single run-block; we MUST inspect every one of them, not just the first.
const extractGoTestInvocations = (run) => {
  if (typeof run !== "string" || run.length === 0) return [];
  const lines = run.split(/\r?\n/);
  // Drop pure-comment lines and trailing inline comments. We don't try to
  // honor quoted '#' here because the workflow run-blocks never put '#' inside
  // a quoted string for our policy checks; if that ever changes the test
  // suite will catch it.
  const noComments = lines.map((line) => {
    const trimmed = line.replace(/^\s+/, "");
    if (trimmed.startsWith("#")) return "";
    return line.replace(/(^|[^\\])#.*$/, "$1");
  });
  const invocations = [];
  for (let i = 0; i < noComments.length; i += 1) {
    const line = noComments[i];
    // Match `go test` anywhere on the line where it is not part of a longer
    // identifier (so `cargo test` and `mygo test` don't match), even when
    // preceded by a quote (`eval "go test ..."`, `bash -c 'go test ...'`)
    // or by a shell separator (`;go test`, `&& go test`). The previous
    // `(^|\s)` anchor missed all of these.
    if (!/(?:^|[^\w-])go[ \t]+test(?:[ \t]|$)/.test(line)) continue;
    // Fold continuation lines so a `go test \` invocation is checked as one.
    const folded = [line.replace(/\\\s*$/, "")];
    let j = i;
    while (/\\\s*$/.test(noComments[j])) {
      j += 1;
      if (j >= noComments.length) break;
      folded.push(noComments[j].replace(/\\\s*$/, ""));
      i = j; // advance the outer cursor past the folded continuation
    }
    invocations.push(folded.join(" ").replace(/\s+/g, " ").trim());
  }
  return invocations;
};

// True iff any `go test` invocation line passes `flag` as an argument. A flag
// is "passed" when it appears as its own whitespace-delimited token; we
// strip surrounding quotes and any internal whitespace from each token
// before matching so that `go test "-race"`, `go test '-race'`, and
// `go test "-race "` (shell-equivalent forms when `go test` is the parser)
// are all caught. Shell variable expansion (e.g. `go test $FLAGS`) is out of
// scope — catching that would require static shell analysis; the regression
// test suite asserts the in-scope bypass classes are closed. Known
// acceptable false-positive: a token like `-run "Test -race"` whose VALUE
// (a test-name regex) literally contains the substring `-race` will be
// over-flagged. Workaround: phrase the doc text in a `#` comment (those are
// stripped) or break up the regex; the policy is strict on purpose.
const goTestLineHasFlag = (goTestLine, flag) => {
  if (!goTestLine || !flag) return false;
  const rawTokens = goTestLine.split(/\s+/);
  const normalized = [];
  for (const raw of rawTokens) {
    let tok = raw;
    // Peel matching quote pairs even when whitespace remains inside, e.g.
    // `"-race "` -> `-race ` -> `-race`. Repeat in case of nested quoting
    // like `"'-race'"` (rare but cheap to handle).
    for (let safety = 0; safety < 4; safety += 1) {
      if (
        tok.length >= 2 &&
        ((tok.startsWith('"') && tok.endsWith('"')) ||
          (tok.startsWith("'") && tok.endsWith("'")))
      ) {
        tok = tok.slice(1, -1);
        continue;
      }
      // Half-open quotes ("-race  or  -race"): drop a leading or trailing
      // quote so trailing-whitespace-in-quotes bypasses cannot survive after
      // tokens are re-joined across split boundaries.
      if (tok.startsWith('"') || tok.startsWith("'")) {
        tok = tok.slice(1);
        continue;
      }
      if (tok.endsWith('"') || tok.endsWith("'")) {
        tok = tok.slice(0, -1);
        continue;
      }
      break;
    }
    // Collapse any internal whitespace introduced by the quote peeling
    // (`-race ` becomes `-race`). After this, an "intent-bearing" -race or
    // -coverprofile cannot hide behind whitespace+quotes.
    tok = tok.replace(/\s+/g, "");
    if (tok.length > 0) normalized.push(tok);
  }
  for (const tok of normalized) {
    if (tok === flag) return true;
    if (tok.startsWith(`${flag}=`)) return true;
  }
  return false;
};

const validateTestBackendShape = (jobs, errors) => {
  const job = jobs[TEST_BACKEND_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${TEST_BACKEND_JOB_ID} must exist`);
    return;
  }
  const steps = asArray(job.steps);
  const runStep = steps.find(
    (step) =>
      step && typeof step === "object" && stepName(step) === "Run tests",
  );
  if (!runStep) {
    record(
      errors,
      `jobs.${TEST_BACKEND_JOB_ID} must include a 'Run tests' step`,
    );
    return;
  }
  // Only inspect the actual `go test ...` invocation lines (comments in the
  // run-block legitimately mention these flags to explain the policy). We
  // inspect EVERY `go test` line so a second invocation cannot smuggle a
  // forbidden flag past the first clean line.
  const goTestLines = extractGoTestInvocations(stepRun(runStep));
  if (goTestLines.length === 0) {
    record(
      errors,
      `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must invoke \`go test\``,
    );
    return;
  }
  for (const flag of TEST_BACKEND_FORBIDDEN_GO_TEST_FLAGS) {
    if (goTestLines.some((line) => goTestLineHasFlag(line, flag))) {
      record(
        errors,
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass ${flag}: per .llm/context.md rule 53 the PR/push/merge_group cadence runs WITHOUT -race and WITHOUT -coverprofile so feedback is fast; ${flag === "-race" ? "race detection lives in ci-nightly-race.yml" : "coverage lives in the test-backend-coverage job"}`,
      );
    }
  }
};

const validateTestBackendCoverageShape = (jobs, errors) => {
  const job = jobs[TEST_BACKEND_COVERAGE_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(
      errors,
      `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} must exist (the PR-path coverage gate; race lives in ci-nightly-race.yml)`,
    );
    return;
  }
  // Coverage gate has always been Ubuntu-only; preserve that explicitly.
  if (job["runs-on"] !== TEST_BACKEND_COVERAGE_RUNS_ON) {
    record(
      errors,
      `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} must run on ${TEST_BACKEND_COVERAGE_RUNS_ON} (CGO/test variability on macOS + Windows artificially lowers coverage)`,
    );
  }
  const steps = asArray(job.steps);
  const runStep = steps.find(
    (step) =>
      step &&
      typeof step === "object" &&
      stepName(step) === "Run tests with coverage",
  );
  if (!runStep) {
    record(
      errors,
      `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} must include a 'Run tests with coverage' step`,
    );
    return;
  }
  const goTestLines = extractGoTestInvocations(stepRun(runStep));
  if (goTestLines.length === 0) {
    record(
      errors,
      `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} 'Run tests with coverage' step must invoke \`go test\``,
    );
    return;
  }
  if (
    !goTestLines.some((line) =>
      goTestLineHasFlag(line, TEST_BACKEND_COVERAGE_REQUIRED_GO_TEST_FLAG),
    )
  ) {
    record(
      errors,
      `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} 'Run tests with coverage' step must pass ${TEST_BACKEND_COVERAGE_REQUIRED_GO_TEST_FLAG} (otherwise the coverage gate has no input)`,
    );
  }
  if (
    goTestLines.some((line) =>
      goTestLineHasFlag(line, TEST_BACKEND_COVERAGE_FORBIDDEN_GO_TEST_FLAG),
    )
  ) {
    record(
      errors,
      `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} 'Run tests with coverage' step must not pass ${TEST_BACKEND_COVERAGE_FORBIDDEN_GO_TEST_FLAG}: race detection lives in ci-nightly-race.yml so the PR coverage path stays fast (.llm/context.md rule 53)`,
    );
  }
  // Coverage gate step must still invoke check-coverage.sh.
  const gateStep = steps.find(
    (step) =>
      step &&
      typeof step === "object" &&
      stepName(step) === "Backend coverage gate",
  );
  if (!gateStep) {
    record(
      errors,
      `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} must include a 'Backend coverage gate' step that runs scripts/check-coverage.sh`,
    );
  } else if (!stepRun(gateStep).includes("scripts/check-coverage.sh")) {
    record(
      errors,
      `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} 'Backend coverage gate' step must invoke scripts/check-coverage.sh`,
    );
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
    // `${{ !cancelled() }}` so an upstream failure still gets diagnostics
    // and a superseding run can stop the job. Normal jobs carry no `if:`.
    if (jobRequiresDiagnosticsGuard(job)) {
      if (normalizeJobIf(job.if) !== expectedDiagnosticsGuard) {
        record(errors, `jobs.${jobId}.if must be ${EXPECTED_DIAGNOSTICS_GUARD}`);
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
  validatePlanDocConsistencyJob(jobs, errors);
  validateWindowsDevReliabilityJob(jobs, errors);
  validateApiContractsJob(jobs, errors);

  // Race/coverage cadence (.llm/context.md rule 53): the PR/push/merge_group
  // test-backend job MUST run without -race and -coverprofile (those moved to
  // ci-nightly-race.yml + the test-backend-coverage job respectively) so the
  // required gate stays fast.
  validateTestBackendShape(jobs, errors);
  validateTestBackendCoverageShape(jobs, errors);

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

// Validates `.github/workflows/ci-nightly-race.yml`. The PR-path
// `test-backend` job no longer runs -race (see validateTestBackendShape and
// .llm/context.md rule 53); this nightly workflow MUST exist and MUST run
// -race so concurrency regressions are still caught before release.
export const checkCiNightlyRaceWorkflow = (workflow) => {
  const errors = [];
  if (!workflow || typeof workflow !== "object") {
    return ["nightly race workflow YAML must parse to a mapping"];
  }
  // The race detector is the entire point of this workflow; it must be
  // triggerable on a schedule (so it actually runs) AND on workflow_dispatch
  // (so an engineer can validate a suspect change without waiting for
  // the next nightly slot).
  const trigger = workflow.on;
  if (!trigger || typeof trigger !== "object") {
    record(
      errors,
      "nightly race workflow `on` must be a mapping with schedule + workflow_dispatch",
    );
  } else {
    const schedules = asArray(trigger.schedule);
    if (schedules.length === 0) {
      record(
        errors,
        "nightly race workflow `on.schedule` must define at least one cron entry (otherwise -race never runs)",
      );
    }
    if (!Object.hasOwn(trigger, "workflow_dispatch")) {
      record(
        errors,
        "nightly race workflow `on` must include workflow_dispatch (so engineers can validate suspect changes on demand)",
      );
    }
  }
  const jobs = workflow.jobs;
  if (!jobs || typeof jobs !== "object" || Array.isArray(jobs)) {
    record(errors, "nightly race workflow jobs must be a mapping");
    return errors;
  }
  const job = jobs[CI_NIGHTLY_RACE_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(
      errors,
      `nightly race workflow must define a ${CI_NIGHTLY_RACE_JOB_ID} job (the load-bearing -race runner)`,
    );
    return errors;
  }
  const timeout = job["timeout-minutes"];
  if (typeof timeout !== "number" || !Number.isFinite(timeout)) {
    record(
      errors,
      `nightly race workflow ${CI_NIGHTLY_RACE_JOB_ID} must declare a numeric timeout-minutes`,
    );
  }
  const matrixOS = asArray(job.strategy?.matrix?.os);
  for (const requiredOS of CI_NIGHTLY_RACE_REQUIRED_OS) {
    if (!matrixOS.includes(requiredOS)) {
      record(
        errors,
        `nightly race workflow ${CI_NIGHTLY_RACE_JOB_ID} strategy.matrix.os must include ${requiredOS}`,
      );
    }
  }
  const unexpectedOS = matrixOS.filter(
    (os) => !CI_NIGHTLY_RACE_REQUIRED_OS.includes(os),
  );
  if (unexpectedOS.length > 0) {
    record(
      errors,
      `nightly race workflow ${CI_NIGHTLY_RACE_JOB_ID} strategy.matrix.os must not include unsupported OS value(s): ${unexpectedOS.join(", ")}; Windows is intentionally excluded from -race because CGO/GCC setup makes it slow and fragile`,
    );
  }
  if (new Set(matrixOS).size !== matrixOS.length) {
    record(
      errors,
      `nightly race workflow ${CI_NIGHTLY_RACE_JOB_ID} strategy.matrix.os must not contain duplicate OS values`,
    );
  }
  if (normalizeExpression(job["runs-on"]) !== "matrix.os") {
    record(
      errors,
      `nightly race workflow ${CI_NIGHTLY_RACE_JOB_ID} runs-on must be ${CI_NIGHTLY_RACE_RUNS_ON} so every required OS matrix leg actually runs on that OS`,
    );
  }
  const steps = asArray(job.steps);
  const raceStep = steps.find((step) => {
    if (!step || typeof step !== "object") return false;
    const goTestLines = extractGoTestInvocations(stepRun(step));
    return goTestLines.some((line) => goTestLineHasFlag(line, "-race"));
  });
  if (!raceStep) {
    record(
      errors,
      `nightly race workflow ${CI_NIGHTLY_RACE_JOB_ID} job must run \`go test -race\`; without -race the whole workflow is redundant with the PR-path test-backend job`,
    );
  }
  const nightlyGoTestLines = steps.flatMap((step) =>
    extractGoTestInvocations(stepRun(step)),
  );
  for (const flag of CI_NIGHTLY_RACE_FORBIDDEN_COVERAGE_FLAGS) {
    if (nightlyGoTestLines.some((line) => goTestLineHasFlag(line, flag))) {
      record(
        errors,
        `nightly race workflow ${CI_NIGHTLY_RACE_JOB_ID} job must not pass ${flag}; coverage thresholding lives in ${TEST_BACKEND_COVERAGE_JOB_ID}, and combining -race with coverage makes this slow and flake-prone`,
      );
    }
  }
  return errors;
};

const main = async (args = cliArgs()) => {
  if (args.includes("--help") || args.includes("-h")) {
    console.log(
      [
        "Usage: check-ci-workflow-guards.mjs [--file=PATH]",
        "",
        "Parses the CI workflow and enforces the single-required-gate policy:",
        "no pull_request 'edited' trigger, cancel-in-progress: true, no",
        "pull_request-falsifiable job if (no edited/event.action/changes refs),",
        "diagnostics jobs use ${{ !cancelled() }}, the gate uses ${{ always() }}, every job declares a",
        "timeout-minutes, and no live-required-check job (moved to",
        "ruleset-drift.yml). Also enforces the race/coverage cadence",
        "(.llm/context.md rule 53): the PR-path test-backend job must not",
        "pass -race or -coverprofile; the test-backend-coverage job exists",
        "with -coverprofile (no -race); and ci-nightly-race.yml exists with",
        "scheduled + workflow_dispatch triggers and runs go test -race.",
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

  const nightlyWorkflowPath = resolve(repoRoot, CI_NIGHTLY_RACE_WORKFLOW_PATH);
  const errors =
    absolutePath === nightlyWorkflowPath
      ? checkCiNightlyRaceWorkflow(workflow)
      : checkCiWorkflowGuards(workflow);
  // Only validate the nightly race workflow when the default ci.yml file is
  // being checked (i.e. no --file override). Other custom --file values are
  // for ad-hoc ci.yml fixture validation in tests / debugging. The real
  // nightly workflow path above is validated by the nightly checker directly.
  if (!fileArg) {
    let nightlyWorkflow;
    try {
      nightlyWorkflow = parse(await readFile(nightlyWorkflowPath, "utf8"));
    } catch (error) {
      errors.push(
        `cannot read or parse ${CI_NIGHTLY_RACE_WORKFLOW_PATH}: ${error.message} (.llm/context.md rule 53 requires this file to exist so -race runs nightly)`,
      );
      nightlyWorkflow = null;
    }
    if (nightlyWorkflow) {
      const nightlyErrors = checkCiNightlyRaceWorkflow(nightlyWorkflow);
      for (const err of nightlyErrors) {
        errors.push(`${CI_NIGHTLY_RACE_WORKFLOW_PATH}: ${err}`);
      }
    }
  }
  if (errors.length > 0) {
    console.error(`CI workflow guard violations (${errors.length}):`);
    for (const error of errors) {
      console.error(`- ${error}`);
    }
    process.exit(1);
  }
  console.log("CI workflow guard policy passed");
};

if (isMainModule(import.meta.url)) {
  await main();
}
