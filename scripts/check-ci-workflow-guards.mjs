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
import {
  LINUX_LEG,
  PLATFORM_LEGS,
  SCOPE_JOB_ID,
  SUITE_JOB_IDS,
} from "./ci-platform-scope.mjs";
// The arming sequence is the base-owned wiring verifier's allowlisted
// contract; importing it keeps the guard's gate-step pin from drifting.
import { ARMING_SEQUENCE } from "./check-shrink-gate-wiring.mjs";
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
export const LICENSE_CHECK_JOB_ID = "license-check";
export const LICENSE_CHECK_STEPS = [
  {
    name: "Test license gate",
    line: "node --test scripts/check-licenses.test.mjs",
    label: "license gate tests",
  },
  {
    name: "Check dependency licenses",
    line: "node scripts/check-licenses.mjs --report=license-report.md",
    label: "dependency license gate",
  },
];
export const SECRET_SCAN_JOB_ID = "secret-scan";
export const SECRET_SCAN_STEPS = [
  {
    name: "Scan for secrets",
    line: "node scripts/scan-secrets.mjs --tree=HEAD --commits=event --report=secret-scan-report.md",
    label: "secret scan",
  },
  {
    name: "Test secret scan gate",
    line: "node --test scripts/scan-secrets.test.mjs",
    label: "secret scan tests",
  },
];
// The blocking gates' full step lists, in order. An added step could
// rewrite the policy or the scanner before the gate step runs.
export const LICENSE_CHECK_STEP_NAMES = [
  "Checkout",
  "Setup Go",
  "Setup Node.js",
  "Set up project npm",
  "Install workspace dependencies",
  "Test license gate",
  "Check dependency licenses",
  "Publish license report summary",
  "Upload license report",
];
export const SECRET_SCAN_STEP_NAMES = [
  "Checkout",
  "Setup Node.js",
  "Warm gitleaks",
  "Scan for secrets",
  "Test secret scan gate",
  "Publish secret scan summary",
];
// The secret scan needs full history to resolve the event's base commit.
// The scan reads local history only, so the checkout keeps no credentials
// for the code it runs.
export const SECRET_SCAN_CHECKOUT_WITH = {
  "fetch-depth": 0,
  "persist-credentials": false,
};
export const OPENAPI_ALLOWLIST_JOB_ID = "openapi-allowlist-shrink-only";
export const OPENAPI_ALLOWLIST_STEP_NAMES = [
  "Checkout",
  "Setup Node.js",
  "Refuse added undocumented-route allowlist lines",
  "Test allowlist shrink guard",
];
// The gate step's run block is the base-owned verifier's allowlisted arming
// sequence, imported verbatim so the guard and the verifier cannot drift
// apart: this contract is what the gate step's own base-owned copy enforces.
export const OPENAPI_ALLOWLIST_GATE_RUN = ARMING_SEQUENCE.join("\n");
export const OPENAPI_ALLOWLIST_GATE_STEP = {
  name: "Refuse added undocumented-route allowlist lines",
  run: OPENAPI_ALLOWLIST_GATE_RUN,
};
export const OPENAPI_ALLOWLIST_TEST_STEP = {
  name: "Test allowlist shrink guard",
  line: "node --test scripts/check-openapi-allowlist-shrink-only.test.mjs",
};
// The DCO gate: base-owned checker, bootstrap window, unconditional run.
// These fragments are the load-bearing lines of the check step's run block;
// the validator requires each of them so the gate cannot lose its
// base-extraction trust model or its bootstrap fallback silently.
export const DCO_SIGNOFF_JOB_ID = "dco-signoff";
export const DCO_SIGNOFF_CHECK_STEP_NAME =
  "Check pull request commits carry DCO sign-offs";
export const DCO_SIGNOFF_TEST_STEP_NAME = "Test DCO sign-off guard";
export const DCO_SIGNOFF_TEST_STEP_RUN =
  "node --test scripts/check-dco-signoff.test.mjs";
export const DCO_SIGNOFF_BASE_OWNERSHIP_GUARD =
  'git cat-file -e "$BASE:scripts/check-dco-signoff.mjs"';
export const DCO_SIGNOFF_BASE_EXTRACTION =
  'git archive "$BASE" -- scripts | tar -x -C "$RUNNER_TEMP/dco-guard-base"';
export const DCO_SIGNOFF_BOOTSTRAP_WARNING =
  "::warning::DCO checker missing at base";
export const DCO_SIGNOFF_BOOTSTRAP_FALLBACK =
  'env -u GITHUB_TOKEN -u GH_TOKEN -u GITHUB_REPOSITORY node scripts/check-dco-signoff.mjs --base="$BASE" --head=HEAD^2';
export const DCO_SIGNOFF_PUSH_NOOP =
  "DCO sign-off: no pull request or merge-group base (push event); documented no-op pass";
export const DCO_SIGNOFF_INVOCATION = 'node "$CHECKER" --pr="$PR_NUMBER"';
// The check step's run block assembled from those fragments: the anti-drift
// test compares it with the step parsed from the real ci.yml, so an edit to
// either side must land on both or fail the guard.
export const DCO_SIGNOFF_CHECK_RUN = [
  'BASE="${BASE_SHA:-}"',
  'CHECKER="$RUNNER_TEMP/dco-guard-base/scripts/check-dco-signoff.mjs"',
  'rm -rf "$RUNNER_TEMP/dco-guard-base"',
  'mkdir -p "$RUNNER_TEMP/dco-guard-base"',
  'if [ -z "$BASE" ]; then',
  `  echo "${DCO_SIGNOFF_PUSH_NOOP}"`,
  "  exit 0",
  "fi",
  `if ${DCO_SIGNOFF_BASE_OWNERSHIP_GUARD} 2>/dev/null; then`,
  `  ${DCO_SIGNOFF_BASE_EXTRACTION}`,
  `  ${DCO_SIGNOFF_INVOCATION}`,
  "  exit",
  "fi",
  `echo "${DCO_SIGNOFF_BOOTSTRAP_WARNING} $BASE; judged by this PR's own token-less copy while the checker bootstraps onto the default branch"`,
  DCO_SIGNOFF_BOOTSTRAP_FALLBACK,
].join("\n");
// Full history so the event's base commit is resolvable; like the secret
// scan, the checkout keeps no credentials for the code it runs.
export const OPENAPI_ALLOWLIST_CHECKOUT_WITH = {
  "fetch-depth": 0,
  "persist-credentials": false,
};
// The event's base commit is selected HERE and only here: the gate step's
// env. A job-level if reading PR metadata could be false on a pull_request
// and skip (i.e. pass) the gate; the empty string a push event yields makes
// the checker fall back to HEAD^, where a squash merge makes each merge one
// commit.
export const OPENAPI_ALLOWLIST_BASE_SHA_ENV =
  "${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}";
// Steps that run before a gate step could write NODE_OPTIONS or PATH to
// $GITHUB_ENV, so each one either uses an expected action or runs an
// exact command. The Checkout step is pinned separately.
// An action's inputs are pinned too: setup-node's `mirror`, for one,
// changes where the node binary comes from.
const GATE_NODE_SETUP_WITH = {
  "node-version": "26",
  "package-manager-cache": false,
};
export const LICENSE_CHECK_PRE_GATE_STEPS = [
  {
    name: "Setup Go",
    uses: "actions/setup-go@",
    with: { "go-version-file": "go.mod" },
  },
  {
    name: "Setup Node.js",
    uses: "actions/setup-node@",
    with: GATE_NODE_SETUP_WITH,
  },
  { name: "Set up project npm", uses: "./.github/actions/setup-npm" },
  // The ios artifact reads podspecs out of node_modules; npm ci is the only
  // pre-gate step that installs anything the gate reads.
  { name: "Install workspace dependencies", run: "npm ci" },
];
export const SECRET_SCAN_PRE_GATE_STEPS = [
  {
    name: "Setup Node.js",
    uses: "actions/setup-node@",
    with: GATE_NODE_SETUP_WITH,
  },
  {
    name: "Warm gitleaks",
    run: "bash scripts/tools/tool-dispatch.sh warm gitleaks",
  },
];
export const TEST_FRONTEND_E2E_DIAGNOSTICS_ACTION_REF =
  "actions/upload-artifact@v7";
export const DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID =
  "dev-script-reliability-windows";
export const DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER = "windows-11-arm";
// The lane's real leg runs on windows-11-arm; every unselected event runs a
// placeholder leg on ubuntu-slim so the job always reports a verdict to the
// gate (see DEV_WINDOWS_LEG in scripts/ci-platform-scope.mjs).
export const DEV_WINDOWS_MATRIX_EXPRESSION =
  "${{ fromJSON(needs.platform-scope.outputs.dev-windows-matrix) }}";
export const DEV_WINDOWS_LANE_IF = "${{ matrix.os == 'windows-11-arm' }}";
export const RELEASE_SNAPSHOT_JOB_ID = "release-snapshot";
export const RELEASE_SNAPSHOT_RUNNER = "ubuntu-latest";
export const SMOKE_WINDOWS_JOB_ID = "smoke-windows-arm64";
export const RELEASE_MATRIX_EXPRESSION =
  "${{ fromJSON(needs.platform-scope.outputs.release-matrix) }}";
export const RELEASE_SNAPSHOT_IF =
  "${{ matrix.snapshotOs == 'ubuntu-latest' }}";
export const SMOKE_WINDOWS_IF = "${{ matrix.smokeOs == 'windows-11-arm' }}";
export const SLIM_RUNNER = "ubuntu-slim";
const WINDOWS_NIGHTLY_RECOVERY_JOB_ID = "windows-workspace-recovery";
export const API_CONTRACTS_JOB_ID = "api-contracts";
// Race/coverage cadence policy (see .llm/context.md rule 53). The PR/push/
// merge_group `test-backend` job MUST NOT pass -race or -coverprofile (their
// combined 10x + atomic-mode tax drove Ubuntu wall time to ~25m, baseline run
// 26410873805). -race lives in ci-nightly-race.yml; -coverprofile lives in
// the sibling `test-backend-coverage` job (ubuntu-only, no -race).
export const TEST_BACKEND_JOB_ID = "test-backend";
export const TEST_BACKEND_COVERAGE_JOB_ID = "test-backend-coverage";
export const TEST_BACKEND_COVERAGE_RUNS_ON = "ubuntu-latest";
// The backend and frontend matrices come from the platform-scope job, which
// always includes the Ubuntu leg (see scripts/ci-platform-scope.mjs).
export const PLATFORM_SCOPE_JOB_ID = SCOPE_JOB_ID;
export const PLATFORM_SHARD_INVENTORY = [
  "macos-latest:1/1",
  "ubuntu-latest:1/1",
  "windows-latest:1/2",
  "windows-latest:2/2",
];
export const PLATFORM_SCOPE_MATRIX = {
  [TEST_BACKEND_JOB_ID]:
    "${{ fromJSON(needs.platform-scope.outputs.backend-matrix) }}",
  [TEST_FRONTEND_JOB_ID]:
    "${{ fromJSON(needs.platform-scope.outputs.frontend-matrix) }}",
  [DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID]: DEV_WINDOWS_MATRIX_EXPRESSION,
  [RELEASE_SNAPSHOT_JOB_ID]: RELEASE_MATRIX_EXPRESSION,
  [SMOKE_WINDOWS_JOB_ID]: RELEASE_MATRIX_EXPRESSION,
};
export const PLATFORM_SCOPE_OUTPUTS = {
  "backend-matrix": "${{ steps.scope.outputs.backend-matrix }}",
  "frontend-matrix": "${{ steps.scope.outputs.frontend-matrix }}",
  "dev-windows-matrix": "${{ steps.scope.outputs.dev-windows-matrix }}",
  "release-matrix": "${{ steps.scope.outputs.release-matrix }}",
};
export const PLATFORM_SCOPE_STEPS = [
  {
    name: "Test platform scope selection",
    line: "node --test scripts/ci-platform-scope.test.mjs",
  },
  {
    name: "Select platform test legs",
    line: "node scripts/ci-platform-scope.mjs",
  },
];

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
const expectedDiagnosticsGuard = normalizeExpression(
  EXPECTED_DIAGNOSTICS_GUARD,
);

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

const legLabel = (leg) => `${leg?.os}:${leg?.shard}`;

// The selector's complete inventory must be the four legs CI has always
// run, with the Ubuntu leg as the one every event keeps.
export const validatePlatformInventory = (
  errors,
  linuxLeg = LINUX_LEG,
  platformLegs = PLATFORM_LEGS,
) => {
  const labels = [linuxLeg, ...platformLegs].map(legLabel).sort();
  if (JSON.stringify(labels) !== JSON.stringify(PLATFORM_SHARD_INVENTORY)) {
    record(
      errors,
      `scripts/ci-platform-scope.mjs must select the complete shard inventory ${PLATFORM_SHARD_INVENTORY.join(", ")} exactly once`,
    );
  }
  if (legLabel(linuxLeg) !== "ubuntu-latest:1/1") {
    record(
      errors,
      "scripts/ci-platform-scope.mjs must keep ubuntu-latest:1/1 as the leg every event runs",
    );
  }
};

const validatePlatformScopeJob = (jobs, errors) => {
  const jobId = PLATFORM_SCOPE_JOB_ID;
  const job = jobs[jobId];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${jobId} must exist`);
    return;
  }
  if (job["runs-on"] !== SLIM_RUNNER) {
    record(
      errors,
      `jobs.${jobId} must run on ${SLIM_RUNNER} so every event pays the slim rate for selection`,
    );
  }
  for (const key of ["needs", "continue-on-error", "strategy"]) {
    if (hasOwn(job, key)) record(errors, `jobs.${jobId} must not set ${key}`);
  }
  if (
    JSON.stringify(job.outputs ?? {}) !== JSON.stringify(PLATFORM_SCOPE_OUTPUTS)
  ) {
    record(
      errors,
      `jobs.${jobId}.outputs must be exactly ${JSON.stringify(PLATFORM_SCOPE_OUTPUTS)}`,
    );
  }
  const checkout = asArray(job.steps)[0];
  if (
    !stepUses(checkout).startsWith("actions/checkout@") ||
    checkout?.with?.["fetch-depth"] !== 2
  ) {
    record(
      errors,
      `jobs.${jobId} must start by checking out with fetch-depth 2 so a pull request's merge commit keeps its base parent`,
    );
  }
  const indexes = PLATFORM_SCOPE_STEPS.map(({ name, line }) =>
    requireStrictRunStep(job, errors, { jobId, name, line }),
  );
  const selectIndex = indexes.at(-1);
  if (indexes.every((index) => index !== -1) && indexes[0] > selectIndex) {
    record(errors, `jobs.${jobId} must test the selector before it selects`);
  }
  if (selectIndex !== -1 && asArray(job.steps)[selectIndex]?.id !== "scope") {
    record(
      errors,
      `jobs.${jobId} Select platform test legs step must have id scope`,
    );
  }
};

const validateShardInventories = (jobs, errors) => {
  validatePlatformInventory(errors);
  validatePlatformScopeJob(jobs, errors);
  if (
    SUITE_JOB_IDS.backend !== TEST_BACKEND_JOB_ID ||
    SUITE_JOB_IDS.frontend !== TEST_FRONTEND_JOB_ID
  ) {
    record(
      errors,
      `scripts/ci-platform-scope.mjs must compare the ${TEST_BACKEND_JOB_ID} and ${TEST_FRONTEND_JOB_ID} job blocks`,
    );
  }
  for (const [jobId, expression] of Object.entries(PLATFORM_SCOPE_MATRIX)) {
    const job = jobs[jobId];
    if (!job) continue;
    const matrix = job.strategy?.matrix;
    if (
      typeof matrix !== "string" ||
      normalizeExpression(matrix) !== normalizeExpression(expression)
    ) {
      record(
        errors,
        `jobs.${jobId} matrix must be ${expression} so CI keeps the Ubuntu leg and adds every in-scope platform leg`,
      );
    }
    if (!needsIncludes(job, PLATFORM_SCOPE_JOB_ID)) {
      record(
        errors,
        `jobs.${jobId}.needs must include ${PLATFORM_SCOPE_JOB_ID}`,
      );
    }
    if (job.strategy?.["fail-fast"] !== false) {
      record(
        errors,
        `jobs.${jobId} strategy.fail-fast must be false so every selected leg reports`,
      );
    }
  }
  const jobId = "dev-script-reliability";
  const job = jobs[jobId];
  if (!job) return;
  const matrix = job.strategy?.matrix ?? {};
  const labels = asArray(matrix.group).sort();
  if (
    Object.keys(matrix).length !== 1 ||
    JSON.stringify(labels) !== JSON.stringify(["backend", "launcher", "shell"])
  ) {
    record(
      errors,
      `jobs.${jobId} matrix must cover the complete shard inventory exactly once`,
    );
  }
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
    const dependencyGuardIndex = requireStrictRunStep(lintJob, errors, {
      jobId: LINT_FRONTEND_JOB_ID,
      name: "Dependency guard",
      line: "npm run guard:workspace-deps",
      message: `jobs.${LINT_FRONTEND_JOB_ID} must run npm run guard:workspace-deps`,
    });
    const dependencyGuard = asArray(lintJob.steps)[dependencyGuardIndex];
    if (dependencyGuard && dependencyGuard["working-directory"] !== ".") {
      record(
        errors,
        `jobs.${LINT_FRONTEND_JOB_ID} Dependency guard step must run from the repository root`,
      );
    }
  }

  const testJob = jobs[TEST_FRONTEND_JOB_ID];
  if (!testJob || typeof testJob !== "object" || Array.isArray(testJob)) {
    record(errors, `jobs.${TEST_FRONTEND_JOB_ID} must exist`);
  } else {
    requireRunStep(testJob, errors, {
      jobId: TEST_FRONTEND_JOB_ID,
      name: "Typecheck test sources",
      line: "npm run typecheck:test --workspace web",
      message: `jobs.${TEST_FRONTEND_JOB_ID} must typecheck web test sources`,
    });
    const unitTestIndex = requireRunStep(testJob, errors, {
      jobId: TEST_FRONTEND_JOB_ID,
      name: "Run tests",
      line: "npm run test --workspace web -- --shard=${{ matrix.shard }}",
      message: `jobs.${TEST_FRONTEND_JOB_ID} must run Vitest on non-Linux matrix legs`,
    });
    if (unitTestIndex !== -1) {
      const unitTestStep = asArray(testJob.steps)[unitTestIndex];
      if (
        normalizeExpression(unitTestStep.if) !== "matrix.os != 'ubuntu-latest'"
      ) {
        record(
          errors,
          `jobs.${TEST_FRONTEND_JOB_ID} Run tests step must be limited to non-Linux matrix legs`,
        );
      }
      if (unitTestStep.shell !== "bash") {
        record(
          errors,
          `jobs.${TEST_FRONTEND_JOB_ID} Run tests step must use Bash to forward the Vitest shard flag`,
        );
      }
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
    if (!needsIncludes(e2eJob, "frontend-assets")) {
      record(
        errors,
        `jobs.${TEST_FRONTEND_E2E_JOB_ID}.needs must include frontend-assets`,
      );
    }
    const e2eRunStepIndexes = new Map();
    for (const [name, line] of [
      ["Typecheck Playwright specs", "npm run typecheck:e2e --workspace web"],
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
        if (
          artifactWith.name !==
          "frontend-e2e-diagnostics-attempt-${{ github.run_attempt }}"
        ) {
          record(
            errors,
            `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics artifact must include the run attempt`,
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

// Blocking gates (the license gate keeps copyleft code out of shipped
// artifacts; the secret scan keeps credentials out of the public repo) must
// not be skippable: their steps run exact commands with the runner's shell,
// and no env can change what they read.
const BLOCKING_GATES = [
  {
    jobId: LICENSE_CHECK_JOB_ID,
    steps: LICENSE_CHECK_STEPS,
    stepNames: LICENSE_CHECK_STEP_NAMES,
    preGateSteps: LICENSE_CHECK_PRE_GATE_STEPS,
    checkoutWith: {},
    gate: "license gate",
    forbiddenEnv: /^(npm_config_|GO|CGO_)/i,
    envReason: "npm and Go settings change what",
  },
  {
    jobId: SECRET_SCAN_JOB_ID,
    steps: SECRET_SCAN_STEPS,
    stepNames: SECRET_SCAN_STEP_NAMES,
    preGateSteps: SECRET_SCAN_PRE_GATE_STEPS,
    checkoutWith: SECRET_SCAN_CHECKOUT_WITH,
    gate: "secret scan",
    forbiddenEnv: /^(GITLEAKS_|GIT_)/i,
    envReason: "gitleaks and git settings change what",
  },
];
// NODE_OPTIONS can make node exit 0 before the gate script runs (an
// --import of process.exit(0)); BASH_ENV and ENV name a file the shell
// sources before every run step, which can `exit 0` the same way; any
// LD_* or DYLD_* variable (LD_PRELOAD, LD_AUDIT, ...) steers the dynamic
// loader into node and git; PATH and HOME change which node, git and config
// files the gate finds.
const GATE_RUNTIME_ENV =
  /^(?:NODE_OPTIONS|NODE_PATH|BASH_ENV|ENV|PATH|HOME)$|^(?:LD|DYLD)_/i;
const CHECKOUT_ACTION_PREFIX = "actions/checkout@";
// Steps that must run as pinned (the pre-gate steps and the checkout of a
// gate job) may not be skipped, tolerated by their own failure, or change
// how they run.
const STEP_OVERRIDES = [
  "env",
  "shell",
  "working-directory",
  "if",
  "continue-on-error",
];
const OVERRIDES_TEXT =
  "set no env, shell, working-directory, if or continue-on-error";
const hasOverride = (step) => STEP_OVERRIDES.some((key) => hasOwn(step, key));
// A gate job's actions take a release tag. Tags in an upstream action repo
// are its owner's, but GitHub also resolves a commit SHA from any fork
// through the upstream name, so a SHA or branch ref could run a fork's code.
const RELEASE_TAG_REF = /^v\d+(?:\.\d+){0,2}$/;
const RELEASE_TAG_HINT = "v<major>[.<minor>[.<patch>]]";
const usesReleaseTag = (step, prefix) => {
  const uses = stepUses(step);
  return (
    uses.startsWith(prefix) && RELEASE_TAG_REF.test(uses.slice(prefix.length))
  );
};

const recordRuntimeEnv = (errors, scope, env, gate) => {
  for (const key of Object.keys(env ?? {})) {
    if (GATE_RUNTIME_ENV.test(key)) {
      record(
        errors,
        `${scope} must not set ${key}; it changes which programs the ${gate} runs`,
      );
    }
  }
};

const validateBlockingGateJob = (
  workflow,
  errors,
  {
    jobId,
    steps,
    stepNames,
    preGateSteps,
    checkoutWith,
    gate,
    forbiddenEnv,
    envReason,
  },
) => {
  // A default shell such as `true {0}` would turn every run step into a
  // no-op that exits 0, so the job and the workflow keep the runner's shell.
  for (const [scope, defaults] of [
    ["workflow", workflow?.defaults],
    [`jobs.${jobId}`, workflow?.jobs?.[jobId]?.defaults],
  ]) {
    for (const key of ["shell", "working-directory"]) {
      if (hasOwn(defaults?.run, key)) {
        record(
          errors,
          `${scope} must not set defaults.run.${key}; it would change how the ${gate} runs`,
        );
      }
    }
  }
  for (const key of Object.keys(workflow?.env ?? {})) {
    if (forbiddenEnv.test(key)) {
      record(
        errors,
        `workflow env must not set ${key}; ${envReason} the ${gate} collects`,
      );
    }
  }
  recordRuntimeEnv(errors, "workflow env", workflow?.env, gate);
  const job = workflow?.jobs?.[jobId];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${jobId} must exist`);
    return;
  }
  if (hasOwn(job, "continue-on-error")) {
    record(errors, `jobs.${jobId} must not set continue-on-error`);
  }
  for (const key of Object.keys(job.env ?? {})) {
    if (forbiddenEnv.test(key)) {
      record(
        errors,
        `jobs.${jobId} must not set ${key}; ${envReason} the gate collects`,
      );
    }
  }
  recordRuntimeEnv(errors, `jobs.${jobId}`, job.env, gate);
  const names = asArray(job.steps).map(stepName);
  if (JSON.stringify(names) !== JSON.stringify(stepNames)) {
    record(
      errors,
      `jobs.${jobId} steps must be exactly: ${stepNames.join(", ")}`,
    );
  }
  // Neither a pre-gate step nor the checkout may be skipped, tolerate its
  // own failure, or change how it runs.
  for (const { name, uses, run, with: inputs = {} } of preGateSteps) {
    const step = asArray(job.steps).find(
      (candidate) => stepName(candidate) === name,
    );
    if (!step) continue; // the step list check above reports it
    const pinned =
      uses !== undefined
        ? // A versioned ref ("owner/action@") takes a release tag; a local
          // action path must match exactly.
          (uses.endsWith("@")
            ? usesReleaseTag(step, uses)
            : stepUses(step) === uses) &&
          !hasOwn(step, "run") &&
          JSON.stringify(step.with ?? {}) === JSON.stringify(inputs)
        : stepRun(step) === run && !hasOwn(step, "uses");
    if (!pinned || hasOverride(step)) {
      const expected =
        uses !== undefined
          ? `use ${uses}${uses.endsWith("@") ? RELEASE_TAG_HINT : ""} with exactly ${JSON.stringify(inputs)}`
          : `run exactly ${run}`;
      record(
        errors,
        `jobs.${jobId} ${name} step must ${expected} and ${OVERRIDES_TEXT}`,
      );
    }
  }
  // The gate must read the commit under test, with the history it needs.
  const checkout = asArray(job.steps).find(
    (step) => stepName(step) === "Checkout",
  );
  if (
    checkout &&
    (!usesReleaseTag(checkout, CHECKOUT_ACTION_PREFIX) ||
      JSON.stringify(checkout.with ?? {}) !== JSON.stringify(checkoutWith) ||
      hasOverride(checkout))
  ) {
    record(
      errors,
      `jobs.${jobId} Checkout step must use ${CHECKOUT_ACTION_PREFIX}${RELEASE_TAG_HINT} with exactly ${JSON.stringify(checkoutWith)} and ${OVERRIDES_TEXT}`,
    );
  }
  for (const { name, line, label } of steps) {
    const index = requireStrictRunStep(job, errors, {
      jobId,
      name,
      line,
      label,
      message: `jobs.${jobId} must run ${line}`,
    });
    const step = asArray(job.steps)[index];
    for (const key of ["shell", "env", "working-directory"]) {
      if (hasOwn(step, key)) {
        record(errors, `jobs.${jobId} ${label} step must not set ${key}`);
      }
    }
  }
};

// Requires a step to exist with the exact name and, when `uses` is given, a
// matching action. Returns the step index, or -1 after recording.
const requireStep = (job, errors, { jobId, name, uses }) => {
  const index = findStepIndex(job, (step) => {
    if (stepName(step) !== name) return false;
    if (uses !== undefined) return stepUses(step).startsWith(uses);
    return true;
  });
  if (index === -1) {
    record(errors, `jobs.${jobId} must include step '${name}'`);
  }
  return index;
};

// Requires a selected-leg step: exact run line plus exactly `condition` in its
// if, so the ubuntu-slim placeholder leg never runs it. `if` is the ONLY
// extra key this helper tolerates.
const requireLegRunStep = (
  job,
  errors,
  { jobId, name, line, condition, leg },
) => {
  const index = findStepIndex(job, (step) => stepName(step) === name);
  const step = asArray(job.steps)[index];
  if (index === -1) {
    record(errors, `jobs.${jobId} must include step '${name}'`);
    return;
  }
  if (hasOwn(step, "continue-on-error")) {
    record(errors, `jobs.${jobId} ${name} step must not set continue-on-error`);
  }
  if (stepRun(step) !== line) {
    record(errors, `jobs.${jobId} ${name} step must run exactly ${line}`);
  }
  if (normalizeExpression(step?.if) !== normalizeExpression(condition)) {
    record(errors, legConditionError({ jobId, name, condition, leg }));
  }
};

const legConditionError = ({ jobId, name, condition, leg }) =>
  `jobs.${jobId} step '${name}' must run only on the ${leg} leg (if: ${condition}) so the ${SLIM_RUNNER} placeholder never pays for it`;

// Requires an existing step to carry exactly `condition`.
const requireLegCondition = (job, errors, { jobId, name, condition, leg }) => {
  const index = findStepIndex(job, (step) => stepName(step) === name);
  if (index === -1) return;
  const step = asArray(job.steps)[index];
  if (normalizeExpression(step?.if) !== normalizeExpression(condition)) {
    record(errors, legConditionError({ jobId, name, condition, leg }));
  }
};

const validateWindowsDevReliabilityJob = (jobs, errors) => {
  const job = jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must exist`);
    return;
  }

  const jobId = DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID;
  if (
    normalizeExpression(job["runs-on"]) !==
    normalizeExpression("${{ matrix.os }}")
  ) {
    record(
      errors,
      `jobs.${jobId} must run the ${DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER} leg via runs-on: \${{ matrix.os }}`,
    );
  }
  const needs = asArray(job.needs);
  if (
    needs.length !== 1 ||
    needs[0] !== PLATFORM_SCOPE_JOB_ID ||
    job.strategy?.matrix !== DEV_WINDOWS_MATRIX_EXPRESSION
  ) {
    record(
      errors,
      `jobs.${jobId}.needs must be exactly ${PLATFORM_SCOPE_JOB_ID} so the lane is selected by its inputs`,
    );
  }
  // The placeholder leg must report a verdict without touching a checkout:
  // this step is the only one allowed to run on ubuntu-slim.
  requireStrictRunStep(job, errors, {
    jobId,
    name: "Report dev-script scope",
    line: 'echo "dev-script lane runner=${{ matrix.os }}"',
    label: "scope report",
  });
  requireStep(job, errors, {
    jobId,
    name: "Checkout",
    uses: "actions/checkout@",
  });
  requireStep(job, errors, {
    jobId,
    name: "Setup Node.js",
    uses: "actions/setup-node@",
  });
  requireLegRunStep(job, errors, {
    jobId,
    name: "Exercise workspace recovery fixture",
    line: "./scripts/test-windows-workspace-recovery.ps1",
    condition: DEV_WINDOWS_LANE_IF,
    leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  });
  requireLegRunStep(job, errors, {
    jobId,
    name: "Run dev.ps1 PowerShell tests",
    line: "./scripts/dev.ps1.test.ps1",
    condition: DEV_WINDOWS_LANE_IF,
    leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  });
  requireLegCondition(job, errors, {
    jobId,
    name: "Checkout",
    condition: DEV_WINDOWS_LANE_IF,
    leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  });
  requireLegCondition(job, errors, {
    jobId,
    name: "Setup Node.js",
    condition: DEV_WINDOWS_LANE_IF,
    leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  });
  if (
    asArray(job.steps).some((step) =>
      /test-windows-workspace-recovery\.ps1[^\n]*-full/i.test(stepRun(step)),
    )
  ) {
    record(
      errors,
      `jobs.${jobId} must leave full workspace recovery to the nightly workflow`,
    );
  }
};

const validateReleaseSnapshotJob = (jobs, errors) => {
  const job = jobs[RELEASE_SNAPSHOT_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${RELEASE_SNAPSHOT_JOB_ID} must exist`);
    return;
  }
  const jobId = RELEASE_SNAPSHOT_JOB_ID;
  if (
    normalizeExpression(job["runs-on"]) !==
    normalizeExpression("${{ matrix.snapshotOs }}")
  ) {
    record(
      errors,
      `jobs.${jobId} must run the ubuntu-latest leg via runs-on: \${{ matrix.snapshotOs }}`,
    );
  }
  const needs = asArray(job.needs);
  if (
    needs.length !== 2 ||
    needs[0] !== "frontend-assets" ||
    needs[1] !== PLATFORM_SCOPE_JOB_ID
  ) {
    record(
      errors,
      `jobs.${jobId}.needs must be exactly [frontend-assets, ${PLATFORM_SCOPE_JOB_ID}] so the snapshot is selected by its inputs and keeps its asset dependency`,
    );
  }
  // The smoke job consumes this id, and an id (unlike a run-attempt-suffixed
  // name) survives smoke-only reruns of the same workflow run.
  if (
    JSON.stringify(job.outputs ?? {}) !==
    JSON.stringify({
      "windows-artifact-id": "${{ steps.archive.outputs.artifact-id }}",
    })
  ) {
    record(
      errors,
      `jobs.${jobId}.outputs must be exactly {windows-artifact-id: \${{ steps.archive.outputs.artifact-id }}} so the smoke job downloads the archive the snapshot uploaded`,
    );
  }
  requireStrictRunStep(job, errors, {
    jobId,
    name: "Report release scope",
    line: 'echo "release snapshot runner=${{ matrix.snapshotOs }}"',
    label: "scope report",
  });
  for (const name of [
    "Checkout",
    "Setup Go",
    "Build release archives without publishing",
    "Verify Windows release archives",
    "Upload Windows ARM64 release archive",
  ]) {
    requireStep(job, errors, { jobId, name });
    requireLegCondition(job, errors, {
      jobId,
      name,
      condition: RELEASE_SNAPSHOT_IF,
      leg: RELEASE_SNAPSHOT_RUNNER,
    });
  }
  const buildStep = asArray(job.steps).find(
    (step) => stepName(step) === "Build release archives without publishing",
  );
  if (
    buildStep &&
    !stepUses(buildStep).startsWith("goreleaser/goreleaser-action@")
  ) {
    record(
      errors,
      `jobs.${jobId} must build the snapshot with goreleaser-action`,
    );
  }
};

const validateSmokeWindowsJob = (jobs, errors) => {
  const job = jobs[SMOKE_WINDOWS_JOB_ID];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${SMOKE_WINDOWS_JOB_ID} must exist`);
    return;
  }
  const jobId = SMOKE_WINDOWS_JOB_ID;
  if (
    normalizeExpression(job["runs-on"]) !==
    normalizeExpression("${{ matrix.smokeOs }}")
  ) {
    record(
      errors,
      `jobs.${jobId} must run the ${DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER} leg via runs-on: \${{ matrix.smokeOs }}`,
    );
  }
  const needs = asArray(job.needs);
  if (
    needs.length !== 2 ||
    needs[0] !== PLATFORM_SCOPE_JOB_ID ||
    needs[1] !== RELEASE_SNAPSHOT_JOB_ID
  ) {
    record(
      errors,
      `jobs.${jobId}.needs must be exactly [${PLATFORM_SCOPE_JOB_ID}, ${RELEASE_SNAPSHOT_JOB_ID}]; the snapshot orders the upload, the selector owns the choice, and a skipped snapshot must skip the smoke, not fail it`,
    );
  }
  requireStrictRunStep(job, errors, {
    jobId,
    name: "Report smoke scope",
    line: 'echo "Windows ARM64 smoke runner=${{ matrix.smokeOs }}"',
    label: "scope report",
  });
  requireLegRunStep(job, errors, {
    jobId,
    name: "Test release archive smoke input handling",
    line: "./scripts/smoke-release-binary.test.ps1",
    condition: SMOKE_WINDOWS_IF,
    leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  });
  requireLegRunStep(job, errors, {
    jobId,
    name: "Start server and check readiness",
    line: "./scripts/smoke-release-binary.ps1 -ArchiveDirectory ./release-snapshot",
    condition: SMOKE_WINDOWS_IF,
    leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  });
  requireLegCondition(job, errors, {
    jobId,
    name: "Checkout",
    condition: SMOKE_WINDOWS_IF,
    leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  });
  requireLegCondition(job, errors, {
    jobId,
    name: "Download Windows ARM64 release archive",
    condition: SMOKE_WINDOWS_IF,
    leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  });
  // The id (not a run-attempt-suffixed name) survives smoke-only reruns, and
  // require-single-artifact-id proves the snapshot handed over exactly one.
  const checkStepIndex = findStepIndex(
    job,
    (step) => stepName(step) === "Check snapshot artifact ID",
  );
  const checkStep = asArray(job.steps)[checkStepIndex];
  if (checkStepIndex === -1) {
    record(
      errors,
      `jobs.${jobId} must include step 'Check snapshot artifact ID'`,
    );
  } else {
    if (
      stepUses(checkStep) !== "./.github/actions/require-single-artifact-id"
    ) {
      record(
        errors,
        `jobs.${jobId} 'Check snapshot artifact ID' must use ./.github/actions/require-single-artifact-id`,
      );
    }
    if (
      checkStep.with?.["artifact-id"] !==
      "${{ needs.release-snapshot.outputs.windows-artifact-id }}"
    ) {
      record(
        errors,
        `jobs.${jobId} 'Check snapshot artifact ID' must verify needs.release-snapshot.outputs.windows-artifact-id`,
      );
    }
    requireLegCondition(job, errors, {
      jobId,
      name: "Check snapshot artifact ID",
      condition: SMOKE_WINDOWS_IF,
      leg: DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
    });
  }
  const downloadStep = asArray(job.steps).find(
    (step) => stepName(step) === "Download Windows ARM64 release archive",
  );
  if (
    !downloadStep ||
    downloadStep.with?.["artifact-ids"] !==
      "${{ needs.release-snapshot.outputs.windows-artifact-id }}" ||
    downloadStep.with?.path !== "release-snapshot" ||
    Object.hasOwn(downloadStep.with ?? {}, "name")
  ) {
    record(
      errors,
      `jobs.${jobId} must download the archive by needs.release-snapshot.outputs.windows-artifact-id; a run-attempt-suffixed name breaks smoke-only reruns`,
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
    "npm run check:mobile-bundle",
    "npm run test:mobile-bundle",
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
  const line =
    'bash scripts/run-backend-ci-tests.sh shard "${{ matrix.shard }}"';
  requireStrictRunStep(job, errors, {
    jobId: TEST_BACKEND_JOB_ID,
    name: "Run tests",
    line,
    message: `jobs.${TEST_BACKEND_JOB_ID} must include a 'Run tests' step running ${line}`,
  });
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
  const runLine =
    "bash scripts/run-backend-ci-tests.sh coverage coverage-ubuntu-latest.out";
  requireStrictRunStep(job, errors, {
    jobId: TEST_BACKEND_COVERAGE_JOB_ID,
    name: "Run tests with coverage",
    line: runLine,
    message: `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} must include a 'Run tests with coverage' step running ${runLine}`,
  });
  const gateLine = "bash scripts/check-coverage.sh coverage-ubuntu-latest.out";
  requireStrictRunStep(job, errors, {
    jobId: TEST_BACKEND_COVERAGE_JOB_ID,
    name: "Backend coverage gate",
    line: gateLine,
    message: `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} must include a 'Backend coverage gate' step running ${gateLine}`,
  });
};

// The shrink-only gate runs the BASE-owned checker and its wiring verifier
// against the head workflow, so a PR cannot weaken the verdict by editing
// its own checkout: the job runs unconditionally on the slim runner, and the
// gate step's run block is exactly the verifier's allowlisted arming
// sequence (imported, not re-stated) with the base selection in its env.
const validateOpenapiAllowlistShrinkOnlyJob = (workflow, jobs, errors) => {
  const jobId = OPENAPI_ALLOWLIST_JOB_ID;
  const job = jobs[jobId];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${jobId} must exist`);
    return;
  }
  if (hasOwn(job, "continue-on-error")) {
    record(errors, `jobs.${jobId} must not set continue-on-error`);
  }
  if (job["runs-on"] !== SLIM_RUNNER) {
    record(
      errors,
      `jobs.${jobId} must run on ${SLIM_RUNNER}: the job reads one git diff and runs two scripts`,
    );
  }
  const names = asArray(job.steps).map(stepName);
  if (JSON.stringify(names) !== JSON.stringify(OPENAPI_ALLOWLIST_STEP_NAMES)) {
    record(
      errors,
      `jobs.${jobId} steps must be exactly: ${OPENAPI_ALLOWLIST_STEP_NAMES.join(", ")}`,
    );
  }
  const checkout = asArray(job.steps).find(
    (step) => stepName(step) === "Checkout",
  );
  if (
    checkout &&
    (!usesReleaseTag(checkout, CHECKOUT_ACTION_PREFIX) ||
      JSON.stringify(checkout.with ?? {}) !==
        JSON.stringify(OPENAPI_ALLOWLIST_CHECKOUT_WITH) ||
      hasOverride(checkout))
  ) {
    record(
      errors,
      `jobs.${jobId} Checkout step must use ${CHECKOUT_ACTION_PREFIX}${RELEASE_TAG_HINT} with exactly ${JSON.stringify(OPENAPI_ALLOWLIST_CHECKOUT_WITH)} and ${OVERRIDES_TEXT}`,
    );
  }
  const setupNode = asArray(job.steps).find(
    (step) => stepName(step) === "Setup Node.js",
  );
  if (
    setupNode &&
    (!usesReleaseTag(setupNode, "actions/setup-node@") ||
      JSON.stringify(setupNode.with ?? {}) !==
        JSON.stringify(GATE_NODE_SETUP_WITH) ||
      hasOverride(setupNode))
  ) {
    record(
      errors,
      `jobs.${jobId} Setup Node.js step must use actions/setup-node@${RELEASE_TAG_HINT} with exactly ${JSON.stringify(GATE_NODE_SETUP_WITH)} and ${OVERRIDES_TEXT}`,
    );
  }
  // The gate step runs BEFORE the PR-controlled test step, so a test script
  // scheduled first cannot rewrite the tree or the checker.
  const gateStepIndex = findStepIndex(
    job,
    (step) => stepName(step) === OPENAPI_ALLOWLIST_GATE_STEP.name,
  );
  if (gateStepIndex === -1) {
    record(
      errors,
      `jobs.${jobId} must include step '${OPENAPI_ALLOWLIST_GATE_STEP.name}'`,
    );
  }
  const testStepIndex = requireStrictRunStep(job, errors, {
    jobId,
    name: OPENAPI_ALLOWLIST_TEST_STEP.name,
    line: OPENAPI_ALLOWLIST_TEST_STEP.line,
    label: "allowlist shrink guard tests",
    message: `jobs.${jobId} must run ${OPENAPI_ALLOWLIST_TEST_STEP.line}`,
  });
  if (
    gateStepIndex !== -1 &&
    testStepIndex !== -1 &&
    gateStepIndex > testStepIndex
  ) {
    record(
      errors,
      `jobs.${jobId} must run the allowlist shrink gate before its tests`,
    );
  }
  const testStep = asArray(job.steps)[testStepIndex];
  for (const key of [
    "shell",
    "env",
    "working-directory",
    "if",
    "continue-on-error",
  ]) {
    if (hasOwn(testStep, key)) {
      record(
        errors,
        `jobs.${jobId} allowlist shrink guard tests step must not set ${key}`,
      );
    }
  }
  // A job-level default shell such as `true {0}` or a changed run directory
  // turns every run step into a no-op that exits 0, and a runtime env key
  // swaps the programs the gate runs; the gate must run as written.
  for (const [scope, defaults] of [
    ["workflow", workflow?.defaults],
    [`jobs.${jobId}`, job.defaults],
  ]) {
    for (const key of ["shell", "working-directory"]) {
      if (hasOwn(defaults?.run, key)) {
        record(
          errors,
          `${scope} must not set defaults.run.${key}; it would change how the allowlist shrink gate runs`,
        );
      }
    }
  }
  recordRuntimeEnv(errors, `jobs.${jobId}`, job.env, "allowlist shrink gate");
  const gateStep = asArray(job.steps)[gateStepIndex];
  if (gateStep) {
    for (const key of [
      "shell",
      "working-directory",
      "if",
      "continue-on-error",
    ]) {
      if (hasOwn(gateStep, key)) {
        record(
          errors,
          `jobs.${jobId} allowlist shrink gate step must not set ${key}`,
        );
      }
    }
    if (stepRun(gateStep) !== OPENAPI_ALLOWLIST_GATE_RUN) {
      record(
        errors,
        `jobs.${jobId} allowlist shrink gate step must run exactly the verifier's allowlisted arming sequence`,
      );
    }
    // The base selection lives here and only here: the gate step's env.
    if (
      JSON.stringify(gateStep.env ?? {}) !==
      JSON.stringify({ BASE_SHA: OPENAPI_ALLOWLIST_BASE_SHA_ENV })
    ) {
      record(
        errors,
        `jobs.${jobId} allowlist shrink gate step env must be exactly ${JSON.stringify({ BASE_SHA: OPENAPI_ALLOWLIST_BASE_SHA_ENV })}; the event base is selected in step env, never a job-level if`,
      );
    }
  }
};

const validateDcoSignoffJob = (jobs, errors) => {
  const jobId = DCO_SIGNOFF_JOB_ID;
  const job = jobs[jobId];
  if (!job || typeof job !== "object" || Array.isArray(job)) {
    record(errors, `jobs.${jobId} must exist`);
    return;
  }
  if (hasOwn(job, "continue-on-error")) {
    record(errors, `jobs.${jobId} must not set continue-on-error`);
  }
  // The job is unconditional on purpose: a job-level if reading PR metadata
  // could be false on a pull_request and skip (= pass) a required check.
  if (hasOwn(job, "if")) {
    record(
      errors,
      `jobs.${jobId} must not set if: a skipped required check counts as passing, so the non-pull_request verdict must be the checker's documented no-op pass instead`,
    );
  }
  if (job["runs-on"] !== SLIM_RUNNER) {
    record(
      errors,
      `jobs.${jobId} must run on ${SLIM_RUNNER}: the job reads commit metadata through the GitHub API only`,
    );
  }
  const checkout = asArray(job.steps).find(
    (step) => stepName(step) === "Checkout",
  );
  if (
    checkout &&
    (!usesReleaseTag(checkout, CHECKOUT_ACTION_PREFIX) ||
      checkout.with?.["fetch-depth"] !== 0 ||
      checkout.with?.["persist-credentials"] !== false ||
      hasOverride(checkout))
  ) {
    record(
      errors,
      `jobs.${jobId} Checkout step must use ${CHECKOUT_ACTION_PREFIX}${RELEASE_TAG_HINT} with fetch-depth 0 and persist-credentials false and ${OVERRIDES_TEXT}: full history resolves the event's base, and the code it runs must hold no token`,
    );
  }
  const checkStepIndex = findStepIndex(
    job,
    (step) => stepName(step) === DCO_SIGNOFF_CHECK_STEP_NAME,
  );
  if (checkStepIndex === -1) {
    record(
      errors,
      `jobs.${jobId} must include step '${DCO_SIGNOFF_CHECK_STEP_NAME}'`,
    );
    return;
  }
  const checkStep = asArray(job.steps)[checkStepIndex];
  const expectedEnv = {
    BASE_SHA:
      "${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}",
    PR_NUMBER: "${{ github.event.pull_request.number }}",
    GITHUB_TOKEN: "${{ github.token }}",
  };
  if (JSON.stringify(checkStep.env ?? {}) !== JSON.stringify(expectedEnv)) {
    record(
      errors,
      `jobs.${jobId} check step env must be exactly ${JSON.stringify(expectedEnv)}; the PR number reaches the checker through step env, never shell interpolation`,
    );
  }
  for (const key of ["shell", "working-directory", "if", "continue-on-error"]) {
    if (hasOwn(checkStep, key)) {
      record(errors, `jobs.${jobId} check step must not set ${key}`);
    }
  }
  const run = stepRun(checkStep);
  // The base-ownership guard selects the base-owned extraction; losing it
  // would run PR-controlled checker code on every pull request.
  if (!runContainsText(run, DCO_SIGNOFF_BASE_OWNERSHIP_GUARD)) {
    record(
      errors,
      `jobs.${jobId} check step must guard the extraction with ${DCO_SIGNOFF_BASE_OWNERSHIP_GUARD} so the base-owned copy judges the pull request`,
    );
  }
  if (!runContainsText(run, DCO_SIGNOFF_BASE_EXTRACTION)) {
    record(
      errors,
      `jobs.${jobId} check step must extract the checker from the event's base with ${DCO_SIGNOFF_BASE_EXTRACTION}`,
    );
  }
  // The bootstrap window (a base revision older than the checker) must stay
  // loud and credential-free: the fallback to the PR-head copy is the one
  // place PR-controlled checker code can run, so it must strip the token
  // from its environment and mark itself with the loud warning.
  if (!runContainsText(run, DCO_SIGNOFF_BOOTSTRAP_WARNING)) {
    record(
      errors,
      `jobs.${jobId} check step must keep the loud ${DCO_SIGNOFF_BOOTSTRAP_WARNING} marker on the bootstrap fallback to the pull request's own copy`,
    );
  }
  if (!runContainsText(run, DCO_SIGNOFF_BOOTSTRAP_FALLBACK)) {
    record(
      errors,
      `jobs.${jobId} check step must fall back to ${DCO_SIGNOFF_BOOTSTRAP_FALLBACK} only when the base predates the checker`,
    );
  }
  // A push event has no PR base and no PR commits to judge; the squash
  // merge that lands the checker must not be judged by its own fallback.
  if (!runContainsText(run, DCO_SIGNOFF_PUSH_NOOP)) {
    record(
      errors,
      `jobs.${jobId} check step must keep the push-event no-op pass ("${DCO_SIGNOFF_PUSH_NOOP}")`,
    );
  }
  if (!runContainsLine(run, DCO_SIGNOFF_INVOCATION)) {
    record(
      errors,
      `jobs.${jobId} check step must invoke ${DCO_SIGNOFF_INVOCATION}`,
    );
  }
  if (run.includes("pull_request_target")) {
    record(
      errors,
      `jobs.${jobId} check step must not reference pull_request_target: the gate reads PR commit metadata through the API, it never checks out PR-controlled code with elevated context`,
    );
  }
  // The test step proves the checker's core from the PR checkout; it must
  // run after the gate step so a scheduled rewrite cannot rescue a verdict.
  const testStepIndex = requireStrictRunStep(job, errors, {
    jobId,
    name: DCO_SIGNOFF_TEST_STEP_NAME,
    line: DCO_SIGNOFF_TEST_STEP_RUN,
    label: "DCO sign-off guard tests",
  });
  if (
    checkStepIndex !== -1 &&
    testStepIndex !== -1 &&
    testStepIndex < checkStepIndex
  ) {
    record(errors, `jobs.${jobId} must run the DCO gate before its tests`);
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
    if (
      asArray(job.steps).some(
        (step) =>
          stepName(step) === "Verify lint prerequisite" &&
          step.shell !== "bash",
      )
    ) {
      record(
        errors,
        `jobs.${jobId} Verify lint prerequisite steps must declare shell: bash`,
      );
    }
    // Diagnostics jobs (a "Verify ... prerequisite" step) carry exactly
    // `${{ !cancelled() }}` so an upstream failure still gets diagnostics
    // and a superseding run can stop the job. Normal jobs carry no `if:`.
    if (jobRequiresDiagnosticsGuard(job)) {
      if (normalizeJobIf(job.if) !== expectedDiagnosticsGuard) {
        record(
          errors,
          `jobs.${jobId}.if must be ${EXPECTED_DIAGNOSTICS_GUARD}`,
        );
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
        step.env?.RELIABILITY_GROUP === "${{ matrix.group }}" &&
        runContainsLine(
          stepRun(step),
          'make "dev-reliability-${RELIABILITY_GROUP}"',
        ),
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
        "jobs.dev-script-reliability must run npm ci before the selected reliability group",
      );
    }
    if (diagnosticsIndex === -1) {
      record(
        errors,
        "jobs.dev-script-reliability must verify yaml imports before the selected reliability group",
      );
    }
    if (runReliabilityIndex === -1) {
      record(
        errors,
        "jobs.dev-script-reliability must run the selected reliability group",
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
        "jobs.dev-script-reliability must run npm ci before the selected reliability group",
      );
    }
    if (
      diagnosticsIndex !== -1 &&
      runReliabilityIndex !== -1 &&
      diagnosticsIndex > runReliabilityIndex
    ) {
      record(
        errors,
        "jobs.dev-script-reliability must verify yaml imports before the selected reliability group",
      );
    }
  }

  validateShardInventories(jobs, errors);
  validateFrontendJobs(jobs, errors);
  validatePlanDocConsistencyJob(jobs, errors);
  for (const gate of BLOCKING_GATES) {
    validateBlockingGateJob(workflow, errors, gate);
  }
  validateWindowsDevReliabilityJob(jobs, errors);
  validateReleaseSnapshotJob(jobs, errors);
  validateSmokeWindowsJob(jobs, errors);
  validateApiContractsJob(jobs, errors);

  // Keep PR test and coverage jobs routed through the tested script modes.
  validateTestBackendShape(jobs, errors);
  validateTestBackendCoverageShape(jobs, errors);

  // The shrink-only allowlist gate: base-owned scripts, exact arming
  // sequence, unconditional run.
  validateOpenapiAllowlistShrinkOnlyJob(workflow, jobs, errors);

  // The DCO sign-off gate: base-owned checker with a loud bootstrap
  // fallback, unconditional run, PR number through step env.
  validateDcoSignoffJob(jobs, errors);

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
    if (
      Object.keys(trigger).some(
        (event) => !["schedule", "workflow_dispatch"].includes(event),
      )
    ) {
      record(
        errors,
        "full Windows recovery may only run on schedule or workflow_dispatch",
      );
    }
    const schedules = asArray(trigger.schedule);
    if (
      !schedules.some((entry) => /^\d+\s+\d+\s+\*\s+\*\s+\*$/.test(entry?.cron))
    ) {
      record(
        errors,
        "nightly race workflow `on.schedule` must define a daily cron for race and full Windows recovery",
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
  const recovery = jobs[WINDOWS_NIGHTLY_RECOVERY_JOB_ID];
  if (
    !recovery ||
    recovery["runs-on"] !== DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER
  ) {
    record(
      errors,
      `nightly workflow must run ${WINDOWS_NIGHTLY_RECOVERY_JOB_ID} on ${DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER}`,
    );
  } else {
    for (const key of ["needs", "if", "continue-on-error"]) {
      if (hasOwn(recovery, key))
        record(
          errors,
          `jobs.${WINDOWS_NIGHTLY_RECOVERY_JOB_ID} must not set ${key}`,
        );
    }
    requireStrictRunStep(recovery, errors, {
      jobId: WINDOWS_NIGHTLY_RECOVERY_JOB_ID,
      name: "Exercise full workspace recovery",
      line: "./scripts/test-windows-workspace-recovery.ps1 -Full -FixtureParent $env:GITHUB_WORKSPACE",
    });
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
  requireStrictRunStep(job, errors, {
    jobId: CI_NIGHTLY_RACE_JOB_ID,
    name: "Run race tests",
    line: "bash scripts/run-backend-ci-tests.sh race",
  });
  const nightlyGoTestLines = asArray(job.steps).flatMap((step) =>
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
