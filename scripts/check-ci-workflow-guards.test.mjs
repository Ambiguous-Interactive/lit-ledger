#!/usr/bin/env node
import test from "node:test";
import {
  copyFileSync,
  cpSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from "node:fs";
import { parse } from "yaml";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { fileURLToPath } from "node:url";

import {
  API_CONTRACTS_JOB_ID,
  EXPECTED_ALWAYS_GUARD,
  EXPECTED_DIAGNOSTICS_GUARD,
  EXPECTED_CANCEL_IN_PROGRESS,
  DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID,
  DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
  DCO_SIGNOFF_BASE_EXTRACTION,
  DCO_SIGNOFF_BASE_OWNERSHIP_GUARD,
  DCO_SIGNOFF_BOOTSTRAP_FALLBACK,
  DCO_SIGNOFF_BOOTSTRAP_WARNING,
  DCO_SIGNOFF_CHECK_RUN,
  DCO_SIGNOFF_CHECK_STEP_NAME,
  DCO_SIGNOFF_INVOCATION,
  DCO_SIGNOFF_JOB_ID,
  DCO_SIGNOFF_PUSH_NOOP,
  DCO_SIGNOFF_TEST_STEP_NAME,
  DCO_SIGNOFF_TEST_STEP_RUN,
  FORBIDDEN_PULL_REQUEST_TYPE,
  GATE_ACTION_REF,
  GATE_JOB_ID,
  GATE_JOBS_INPUT,
  LICENSE_CHECK_JOB_ID,
  LICENSE_CHECK_PRE_GATE_STEPS,
  LICENSE_CHECK_STEP_NAMES,
  LICENSE_CHECK_STEPS,
  LINT_FRONTEND_JOB_ID,
  LIVE_REQUIRED_CHECK_JOB_ID,
  OPENAPI_ALLOWLIST_BASE_SHA_ENV,
  OPENAPI_ALLOWLIST_CHECKOUT_WITH,
  OPENAPI_ALLOWLIST_GATE_STEP,
  OPENAPI_ALLOWLIST_JOB_ID,
  OPENAPI_ALLOWLIST_STEP_NAMES,
  OPENAPI_ALLOWLIST_TEST_STEP,
  PLAN_DOC_CONSISTENCY_JOB_ID,
  PLATFORM_SCOPE_JOB_ID,
  PLATFORM_SCOPE_MATRIX,
  PLATFORM_SCOPE_OUTPUTS,
  SECRET_SCAN_JOB_ID,
  SECRET_SCAN_CHECKOUT_WITH,
  SECRET_SCAN_PRE_GATE_STEPS,
  SECRET_SCAN_STEP_NAMES,
  SECRET_SCAN_STEPS,
  TEST_BACKEND_COVERAGE_JOB_ID,
  TEST_BACKEND_JOB_ID,
  TEST_FRONTEND_E2E_DIAGNOSTICS_ACTION_REF,
  TEST_FRONTEND_E2E_JOB_ID,
  TEST_FRONTEND_JOB_ID,
  checkCiNightlyRaceWorkflow,
  checkCiWorkflowGuards,
  jobRequiresDiagnosticsGuard,
  validatePlatformInventory,
} from "./check-ci-workflow-guards.mjs";
// The guard's gate-step pin must be the base-owned verifier's allowlisted
// arming sequence verbatim; this import is the anti-drift assertion.
import { ARMING_SEQUENCE } from "./check-shrink-gate-wiring.mjs";

// The fixture models cancellable diagnostics and an unconditional gate.
// Ruleset drift runs in its own workflow.
const backendShardCommand =
  'bash scripts/run-backend-ci-tests.sh shard "${{ matrix.shard }}"';
const backendCoverageCommand =
  "bash scripts/run-backend-ci-tests.sh coverage coverage-ubuntu-latest.out";
const backendRaceCommand = "bash scripts/run-backend-ci-tests.sh race";
// A blocking gate job with its pinned steps: exact gate commands, the
// checkout inputs the guard expects, and placeholders for the rest.
const gateJobSteps = (names, gateSteps, preGateSteps, checkoutWith = {}) =>
  names.map((name) => {
    const gateStep = gateSteps.find((step) => step.name === name);
    if (gateStep) return { name, run: gateStep.line };
    const pre = preGateSteps.find((step) => step.name === name);
    if (pre?.uses !== undefined) {
      return {
        name,
        uses: pre.uses.endsWith("@") ? `${pre.uses}v7` : pre.uses,
        ...(pre.with ? { with: { ...pre.with } } : {}),
      };
    }
    if (pre?.run !== undefined) return { name, run: pre.run };
    if (name === "Checkout") {
      return Object.keys(checkoutWith).length > 0
        ? { name, uses: "actions/checkout@v7", with: { ...checkoutWith } }
        : { name, uses: "actions/checkout@v7" };
    }
    return { name, run: "true" };
  });

const baseWorkflow = () => ({
  on: {
    pull_request: {
      types: ["opened", "synchronize", "reopened", "ready_for_review"],
    },
  },
  concurrency: {
    "cancel-in-progress": EXPECTED_CANCEL_IN_PROGRESS,
  },
  jobs: {
    "lint-workflows": {
      "timeout-minutes": 15,
      "runs-on": "ubuntu-latest",
      steps: [{ run: "true" }],
    },
    [PLATFORM_SCOPE_JOB_ID]: {
      "timeout-minutes": 5,
      "runs-on": "ubuntu-slim",
      permissions: { contents: "read", actions: "read" },
      outputs: { ...PLATFORM_SCOPE_OUTPUTS },
      steps: [
        {
          name: "Checkout",
          uses: "actions/checkout@v7",
          with: { "fetch-depth": 2 },
        },
        {
          name: "Test platform scope selection",
          run: "node --test scripts/ci-platform-scope.test.mjs",
        },
        {
          name: "Select platform test legs",
          id: "scope",
          run: "node scripts/ci-platform-scope.mjs",
        },
      ],
    },
    "test-backend": {
      "timeout-minutes": 60,
      if: EXPECTED_DIAGNOSTICS_GUARD,
      needs: ["lint-workflows", PLATFORM_SCOPE_JOB_ID],
      "runs-on": "${{ matrix.os }}",
      strategy: {
        "fail-fast": false,
        matrix: PLATFORM_SCOPE_MATRIX["test-backend"],
      },
      steps: [
        {
          name: "Verify lint prerequisite",
          shell: "bash",
          if: "${{ needs.lint-workflows.result != 'success' }}",
          run: "exit 1",
        },
        {
          name: "Run tests",
          run: backendShardCommand,
        },
      ],
    },
    "test-backend-coverage": {
      "timeout-minutes": 30,
      if: EXPECTED_DIAGNOSTICS_GUARD,
      needs: ["lint-workflows"],
      "runs-on": "ubuntu-latest",
      steps: [
        {
          name: "Verify lint prerequisite",
          shell: "bash",
          if: "${{ needs.lint-workflows.result != 'success' }}",
          run: "exit 1",
        },
        {
          name: "Run tests with coverage",
          run: backendCoverageCommand,
        },
        {
          name: "Backend coverage gate",
          run: "bash scripts/check-coverage.sh coverage-ubuntu-latest.out",
        },
      ],
    },
    "lint-frontend": {
      "timeout-minutes": 25,
      "runs-on": "ubuntu-latest",
      steps: [
        { name: "Lint path-input convention", run: "make lint-path-inputs" },
        {
          name: "Lint media-source coverage",
          run: "make lint-source-coverage",
        },
        { name: "Lint safe HTML convention", run: "make lint-safe-html" },
        {
          name: "Lint media-type coverage",
          run: "make lint-media-type-coverage",
        },
        {
          name: "Lint stat-card link convention",
          run: "make lint-stat-card-link",
        },
        {
          name: "Lint design-system contracts",
          run: "make lint-design-system-contracts",
        },
        {
          name: "Dependency guard",
          run: "npm run guard:workspace-deps",
          "working-directory": ".",
        },
      ],
    },
    [PLAN_DOC_CONSISTENCY_JOB_ID]: {
      "timeout-minutes": 15,
      "runs-on": "ubuntu-latest",
      steps: [
        {
          name: "Run PLAN.md checkbox-consistency linter (warning-only)",
          run: "node scripts/check-plan-checkbox-consistency.mjs",
        },
        {
          name: "Run PLAN.md checkbox-consistency linter tests",
          run: "node --test scripts/check-plan-checkbox-consistency.test.mjs",
        },
        {
          name: "Run PLAN.md low-cost AWS contract",
          run: "node scripts/check-plan-aws-lowcost.mjs",
        },
        {
          name: "Run PLAN.md low-cost AWS contract tests",
          run: "node --test scripts/check-plan-aws-lowcost.test.mjs",
        },
      ],
    },
    [LICENSE_CHECK_JOB_ID]: {
      "timeout-minutes": 15,
      "runs-on": "ubuntu-latest",
      steps: gateJobSteps(
        LICENSE_CHECK_STEP_NAMES,
        LICENSE_CHECK_STEPS,
        LICENSE_CHECK_PRE_GATE_STEPS,
      ),
    },
    [SECRET_SCAN_JOB_ID]: {
      "timeout-minutes": 10,
      "runs-on": "ubuntu-latest",
      steps: gateJobSteps(
        SECRET_SCAN_STEP_NAMES,
        SECRET_SCAN_STEPS,
        SECRET_SCAN_PRE_GATE_STEPS,
        SECRET_SCAN_CHECKOUT_WITH,
      ),
    },
    [OPENAPI_ALLOWLIST_JOB_ID]: {
      "timeout-minutes": 10,
      "runs-on": "ubuntu-slim",
      steps: [
        {
          name: "Checkout",
          uses: "actions/checkout@v7",
          with: { ...OPENAPI_ALLOWLIST_CHECKOUT_WITH },
        },
        {
          name: "Setup Node.js",
          uses: "actions/setup-node@v7.2.0",
          with: { "node-version": "26", "package-manager-cache": false },
        },
        {
          name: OPENAPI_ALLOWLIST_GATE_STEP.name,
          env: { BASE_SHA: OPENAPI_ALLOWLIST_BASE_SHA_ENV },
          run: OPENAPI_ALLOWLIST_GATE_STEP.run,
        },
        {
          name: OPENAPI_ALLOWLIST_TEST_STEP.name,
          run: OPENAPI_ALLOWLIST_TEST_STEP.line,
        },
      ],
    },
    [DCO_SIGNOFF_JOB_ID]: {
      "timeout-minutes": 10,
      "runs-on": "ubuntu-slim",
      steps: [
        {
          name: "Checkout",
          uses: "actions/checkout@v7",
          with: { "fetch-depth": 0, "persist-credentials": false },
        },
        {
          name: "Setup Node.js",
          uses: "actions/setup-node@v7.2.0",
          with: { "node-version": "26", "package-manager-cache": false },
        },
        {
          name: DCO_SIGNOFF_CHECK_STEP_NAME,
          env: {
            BASE_SHA:
              "${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}",
            PR_NUMBER: "${{ github.event.pull_request.number }}",
            GITHUB_TOKEN: "${{ github.token }}",
          },
          run: DCO_SIGNOFF_CHECK_RUN,
        },
        {
          name: DCO_SIGNOFF_TEST_STEP_NAME,
          run: DCO_SIGNOFF_TEST_STEP_RUN,
        },
      ],
    },
    "test-frontend": {
      "timeout-minutes": 30,
      if: EXPECTED_DIAGNOSTICS_GUARD,
      needs: ["lint-frontend", PLATFORM_SCOPE_JOB_ID],
      "runs-on": "${{ matrix.os }}",
      strategy: {
        "fail-fast": false,
        matrix: PLATFORM_SCOPE_MATRIX["test-frontend"],
      },
      steps: [
        {
          name: "Verify lint prerequisite",
          shell: "bash",
          if: "${{ needs.lint-frontend.result != 'success' }}",
          run: "exit 1",
        },
        {
          name: "Typecheck test sources",
          run: "npm run typecheck:test --workspace web",
        },
        {
          name: "Run tests",
          if: "${{ matrix.os != 'ubuntu-latest' }}",
          shell: "bash",
          run: "npm run test --workspace web -- --shard=${{ matrix.shard }}",
        },
        {
          name: "Run tests with coverage",
          if: "${{ matrix.os == 'ubuntu-latest' }}",
          run: "npm run test:coverage --workspace web",
        },
      ],
    },
    "frontend-assets": {
      "timeout-minutes": 15,
      "runs-on": "ubuntu-latest",
      steps: [{ run: "make build-frontend" }],
    },
    "test-frontend-e2e": {
      "timeout-minutes": 30,
      needs: "frontend-assets",
      "runs-on": "ubuntu-latest",
      steps: [
        {
          name: "Typecheck Playwright specs",
          run: "npm run typecheck:e2e --workspace web",
        },
        { name: "Build frontend", run: "npm run build --workspace web" },
        {
          name: "Install Playwright browser",
          run: "npm exec --workspace web -- playwright install --with-deps chromium",
        },
        {
          name: "Run Playwright tests",
          run: "npm run test:e2e --workspace web",
        },
        {
          name: "Upload Playwright diagnostics",
          if: "failure()",
          uses: TEST_FRONTEND_E2E_DIAGNOSTICS_ACTION_REF,
          with: {
            name: "frontend-e2e-diagnostics-attempt-${{ github.run_attempt }}",
            path: "web/test-results",
            "if-no-files-found": "warn",
          },
        },
      ],
    },
    "dev-script-reliability": {
      strategy: { matrix: { group: ["launcher", "backend", "shell"] } },
      "timeout-minutes": 30,
      "runs-on": "ubuntu-latest",
      steps: [
        {
          name: "Setup Node.js",
          uses: "actions/setup-node@v6",
        },
        {
          name: "Install Node workspace dependencies",
          run: "npm ci",
        },
        {
          name: "Diagnostics (dev reliability toolchain)",
          run: 'node --input-type=module -e \'await import("yaml"); console.log("yaml package import ok")\'',
        },
        {
          name: "Run dev reliability checks",
          env: { RELIABILITY_GROUP: "${{ matrix.group }}" },
          run: 'make "dev-reliability-${RELIABILITY_GROUP}"',
        },
      ],
    },
    [API_CONTRACTS_JOB_ID]: {
      "timeout-minutes": 20,
      "runs-on": "ubuntu-latest",
      steps: [
        { name: "Check API client generated", run: "npm run check:api-client" },
        {
          name: "Typecheck mobile app",
          run: "npm run typecheck:mobile",
        },
        {
          name: "Check mobile unused exports",
          run: "npm run check:mobile-unused-exports",
        },
        {
          name: "Test mobile unused export guard",
          run: "npm run test:mobile-unused-exports",
        },
        {
          name: "Check mobile bundle has one React",
          run: "npm run check:mobile-bundle",
        },
        {
          name: "Test mobile bundle check",
          run: "npm run test:mobile-bundle",
        },
      ],
    },
    [DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID]: {
      "timeout-minutes": 10,
      needs: PLATFORM_SCOPE_JOB_ID,
      "runs-on": "${{ matrix.os }}",
      strategy: {
        "fail-fast": false,
        matrix:
          "${{ fromJSON(needs.platform-scope.outputs.dev-windows-matrix) }}",
      },
      steps: [
        {
          name: "Report dev-script scope",
          run: 'echo "dev-script lane runner=${{ matrix.os }}"',
        },
        {
          name: "Checkout",
          if: "${{ matrix.os == 'windows-11-arm' }}",
          uses: "actions/checkout@v7",
        },
        {
          name: "Setup Node.js",
          if: "${{ matrix.os == 'windows-11-arm' }}",
          uses: "actions/setup-node@v7",
        },
        {
          name: "Exercise workspace recovery fixture",
          if: "${{ matrix.os == 'windows-11-arm' }}",
          run: "./scripts/test-windows-workspace-recovery.ps1",
        },
        {
          name: "Run dev.ps1 PowerShell tests",
          if: "${{ matrix.os == 'windows-11-arm' }}",
          run: "./scripts/dev.ps1.test.ps1",
        },
      ],
    },
    "release-snapshot": {
      "timeout-minutes": 15,
      needs: ["frontend-assets", PLATFORM_SCOPE_JOB_ID],
      "runs-on": "${{ matrix.snapshotOs }}",
      outputs: {
        "windows-artifact-id": "${{ steps.archive.outputs.artifact-id }}",
      },
      strategy: {
        "fail-fast": false,
        matrix: "${{ fromJSON(needs.platform-scope.outputs.release-matrix) }}",
      },
      steps: [
        {
          name: "Report release scope",
          run: 'echo "release snapshot runner=${{ matrix.snapshotOs }}"',
        },
        {
          name: "Checkout",
          if: "${{ matrix.snapshotOs == 'ubuntu-latest' }}",
          uses: "actions/checkout@v7",
        },
        {
          name: "Setup Go",
          if: "${{ matrix.snapshotOs == 'ubuntu-latest' }}",
          uses: "actions/setup-go@v7",
        },
        {
          name: "Build release archives without publishing",
          if: "${{ matrix.snapshotOs == 'ubuntu-latest' }}",
          uses: "goreleaser/goreleaser-action@v7",
          with: {
            version: "v2.20.4",
            args: "release --snapshot --clean --skip=before,sbom,publish",
          },
        },
        {
          name: "Verify Windows release archives",
          if: "${{ matrix.snapshotOs == 'ubuntu-latest' }}",
          run: "bash scripts/verify-windows-release-archives.sh dist",
        },
        {
          name: "Upload Windows ARM64 release archive",
          if: "${{ matrix.snapshotOs == 'ubuntu-latest' }}",
          uses: "actions/upload-artifact@v7",
          with: {
            name: "lit-ledger-windows-arm64-release-attempt-${{ github.run_attempt }}",
          },
        },
      ],
    },
    "smoke-windows-arm64": {
      "timeout-minutes": 5,
      needs: [PLATFORM_SCOPE_JOB_ID, "release-snapshot"],
      "runs-on": "${{ matrix.smokeOs }}",
      strategy: {
        "fail-fast": false,
        matrix: "${{ fromJSON(needs.platform-scope.outputs.release-matrix) }}",
      },
      steps: [
        {
          name: "Report smoke scope",
          run: 'echo "Windows ARM64 smoke runner=${{ matrix.smokeOs }}"',
        },
        {
          name: "Checkout",
          if: "${{ matrix.smokeOs == 'windows-11-arm' }}",
          uses: "actions/checkout@v7",
        },
        {
          name: "Test release archive smoke input handling",
          if: "${{ matrix.smokeOs == 'windows-11-arm' }}",
          run: "./scripts/smoke-release-binary.test.ps1",
        },
        {
          name: "Check snapshot artifact ID",
          if: "${{ matrix.smokeOs == 'windows-11-arm' }}",
          uses: "./.github/actions/require-single-artifact-id",
          with: {
            "artifact-id":
              "${{ needs.release-snapshot.outputs.windows-artifact-id }}",
          },
        },
        {
          name: "Download Windows ARM64 release archive",
          if: "${{ matrix.smokeOs == 'windows-11-arm' }}",
          uses: "actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333",
          with: {
            "artifact-ids":
              "${{ needs.release-snapshot.outputs.windows-artifact-id }}",
            path: "release-snapshot",
          },
        },
        {
          name: "Start server and check readiness",
          if: "${{ matrix.smokeOs == 'windows-11-arm' }}",
          run: "./scripts/smoke-release-binary.ps1 -ArchiveDirectory ./release-snapshot",
        },
      ],
    },
    "ci-success": {
      "timeout-minutes": 10,
      if: EXPECTED_ALWAYS_GUARD,
      needs: [
        "lint-workflows",
        PLATFORM_SCOPE_JOB_ID,
        "test-backend",
        "test-backend-coverage",
        "lint-frontend",
        PLAN_DOC_CONSISTENCY_JOB_ID,
        LICENSE_CHECK_JOB_ID,
        SECRET_SCAN_JOB_ID,
        OPENAPI_ALLOWLIST_JOB_ID,
        DCO_SIGNOFF_JOB_ID,
        "test-frontend",
        "test-frontend-e2e",
        "frontend-assets",
        "dev-script-reliability",
        API_CONTRACTS_JOB_ID,
        DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID,
        "release-snapshot",
        "smoke-windows-arm64",
      ],
      "runs-on": "ubuntu-latest",
      steps: [
        {
          name: "Verify all CI jobs succeeded",
          uses: GATE_ACTION_REF,
          with: { jobs: GATE_JOBS_INPUT },
        },
      ],
    },
  },
});

test("clean workflow passes", () => {
  assert.deepEqual(checkCiWorkflowGuards(baseWorkflow()), []);
});

test("pull_request.types must NOT include edited", () => {
  const workflow = baseWorkflow();
  workflow.on.pull_request.types = [
    "opened",
    "synchronize",
    "reopened",
    FORBIDDEN_PULL_REQUEST_TYPE,
  ];
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `pull_request.types must NOT include ${FORBIDDEN_PULL_REQUEST_TYPE}: a required gate triggered by an edited PR can emit a skipped (= passing) run that launders a red gate into a false green`,
  ]);
});

test("pull_request.types must include the core activity types", () => {
  const workflow = baseWorkflow();
  workflow.on.pull_request.types = ["opened"];
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "pull_request.types must include synchronize",
    "pull_request.types must include reopened",
  ]);
});

test("concurrency cancellation must be the literal true", () => {
  const workflow = baseWorkflow();
  workflow.concurrency["cancel-in-progress"] = false;
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `concurrency.cancel-in-progress must be ${EXPECTED_CANCEL_IN_PROGRESS}`,
  ]);
});

test("concurrency cancellation must not be an expression", () => {
  const workflow = baseWorkflow();
  workflow.concurrency["cancel-in-progress"] =
    "${{ github.event_name != 'pull_request' }}";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `concurrency.cancel-in-progress must be ${EXPECTED_CANCEL_IN_PROGRESS}`,
  ]);
});

test("normal jobs must not declare an if", () => {
  const workflow = baseWorkflow();
  workflow.jobs["new-normal-job"] = {
    "timeout-minutes": 10,
    if: "${{ github.ref == 'refs/heads/main' }}",
    "runs-on": "ubuntu-latest",
    steps: [{ run: "true" }],
  };
  workflow.jobs["ci-success"].needs.push("new-normal-job");
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.new-normal-job must not declare an if (normal jobs run on every triggering event)",
  ]);
});

test("normal job with no if and a timeout passes", () => {
  const workflow = baseWorkflow();
  workflow.jobs["new-normal-job"] = {
    "timeout-minutes": 10,
    "runs-on": "ubuntu-latest",
    steps: [{ run: "true" }],
  };
  workflow.jobs["ci-success"].needs.push("new-normal-job");
  assert.deepEqual(checkCiWorkflowGuards(workflow), []);
});

test("each lint prerequisite diagnostic explicitly runs in Bash on matrix runners", () => {
  for (const shell of [undefined, "pwsh"]) {
    const workflow = baseWorkflow();
    const steps = workflow.jobs["test-backend"].steps;
    const diagnostic = { ...steps[0], run: '[[ "$result" == success ]]' };
    if (shell === undefined) delete diagnostic.shell;
    else diagnostic.shell = shell;
    steps.push(diagnostic);
    assert.deepEqual(checkCiWorkflowGuards(workflow), [
      "jobs.test-backend Verify lint prerequisite steps must declare shell: bash",
    ]);
  }
});

test("diagnostics jobs must stop on cancellation", () => {
  const workflow = baseWorkflow();
  workflow.jobs["test-backend"].if = "${{ always() }}";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.test-backend.if must be ${EXPECTED_DIAGNOSTICS_GUARD}`,
  ]);
});

test("diagnostics jobs must run on prerequisite failure", () => {
  const workflow = baseWorkflow();
  workflow.jobs["test-backend"].if = "${{ !cancelled() && success() }}";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.test-backend.if must be ${EXPECTED_DIAGNOSTICS_GUARD}`,
  ]);
});

test("diagnostics jobs must declare their cancellation guard", () => {
  const workflow = baseWorkflow();
  delete workflow.jobs["test-backend"].if;
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.test-backend.if must be ${EXPECTED_DIAGNOSTICS_GUARD}`,
  ]);
});

// Focused regression: the OLD buggy gate `if` (always() && (... edited ...))
// can be FALSE on a pull_request edited event, so it would skip the required
// gate and launder a red gate into a false green. The guard must REJECT any
// job (gate included) whose if references the false-green tokens.
test("rejects a gate if that can be false on a pull_request (false-green regression)", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].if =
    "${{ always() && (github.event_name != 'pull_request' || github.event.action != 'edited' || github.event.changes.base != null) }}";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success.if must not reference github.event.action; a required gate that can be false on a pull_request launders a red gate into a false green",
  ]);
});

test("rejects a normal job if that references edited/event.action/changes", () => {
  const cases = [
    {
      name: "event.action",
      value:
        "${{ github.event_name != 'pull_request' || github.event.action != 'edited' }}",
      token: "github.event.action",
    },
    {
      name: "changes.base",
      value: "${{ github.event.changes.base != null }}",
      token: "github.event.changes",
    },
  ];
  for (const { name, value, token } of cases) {
    const workflow = baseWorkflow();
    workflow.jobs["lint-frontend"].if = value;
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      [
        `jobs.lint-frontend.if must not reference ${token}; a pull_request-falsifiable job if can launder a red gate into a false green`,
      ],
      `${name} should be rejected`,
    );
  }
});

test("rejects a diagnostics job if that references the edited tokens", () => {
  const workflow = baseWorkflow();
  workflow.jobs["test-backend"].if =
    "${{ always() && (github.event_name != 'pull_request' || github.event.action != 'edited' || github.event.changes.base != null) }}";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.test-backend.if must not reference github.event.action; a pull_request-falsifiable job if can launder a red gate into a false green",
  ]);
});

test("every job must declare timeout-minutes", () => {
  const cases = [
    {
      name: "normal job missing timeout",
      jobId: "lint-workflows",
    },
    {
      name: "diagnostics job missing timeout",
      jobId: "test-backend",
    },
    {
      name: "gate missing timeout",
      jobId: GATE_JOB_ID,
    },
  ];
  for (const { name, jobId } of cases) {
    const workflow = baseWorkflow();
    delete workflow.jobs[jobId]["timeout-minutes"];
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      [`jobs.${jobId} must declare a numeric timeout-minutes`],
      `${name} should be rejected`,
    );
  }
});

test("non-numeric timeout-minutes is rejected", () => {
  const workflow = baseWorkflow();
  workflow.jobs["lint-workflows"]["timeout-minutes"] = "15";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.lint-workflows must declare a numeric timeout-minutes",
  ]);
});

test("ci.yml must not define a live-required-check job", () => {
  const workflow = baseWorkflow();
  workflow.jobs[LIVE_REQUIRED_CHECK_JOB_ID] = {
    "timeout-minutes": 10,
    "runs-on": "ubuntu-latest",
    steps: [
      {
        name: "Verify live required check",
        run: 'node scripts/check-live-required-check.mjs --repo="${GITHUB_REPOSITORY}" --branch=main',
        env: { GITHUB_TOKEN: "${{ github.token }}" },
      },
    ],
  };
  workflow.jobs[GATE_JOB_ID].needs.push(LIVE_REQUIRED_CHECK_JOB_ID);
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.${LIVE_REQUIRED_CHECK_JOB_ID} must NOT be defined in .github/workflows/ci.yml; live drift detection runs in ruleset-drift.yml so a PR/fork token cannot make the gate red`,
  ]);
});

test("diagnostic-job classification is structural", () => {
  assert.equal(
    jobRequiresDiagnosticsGuard(baseWorkflow().jobs["test-backend"]),
    true,
  );
  assert.equal(
    jobRequiresDiagnosticsGuard(baseWorkflow().jobs["lint-workflows"]),
    false,
  );
});

test("expression normalization tolerates multiline guards", () => {
  const workflow = baseWorkflow();
  workflow.jobs["test-backend"].if = "${{ !cancelled()\n      }}";
  workflow.jobs["ci-success"].if = "${{\n      always() }}";
  assert.deepEqual(checkCiWorkflowGuards(workflow), []);
});

test("the platform matrices come from the selector and the reliability groups run once", () => {
  const cases = [
    {
      name: "a static backend matrix",
      mutate: (workflow) => {
        workflow.jobs["test-backend"].strategy.matrix = {
          include: [{ os: "ubuntu-latest", shard: "1/1" }],
        };
      },
      error:
        "jobs.test-backend matrix must be ${{ fromJSON(needs.platform-scope.outputs.backend-matrix) }}",
    },
    {
      name: "the frontend matrix on the backend job",
      mutate: (workflow) => {
        workflow.jobs["test-backend"].strategy.matrix =
          PLATFORM_SCOPE_MATRIX["test-frontend"];
      },
      error: "jobs.test-backend matrix must be",
    },
    {
      name: "a frontend job that does not wait for the selector",
      mutate: (workflow) => {
        workflow.jobs["test-frontend"].needs = "lint-frontend";
      },
      error: `jobs.test-frontend.needs must include ${PLATFORM_SCOPE_JOB_ID}`,
    },
    {
      name: "fail-fast legs",
      mutate: (workflow) => {
        delete workflow.jobs["test-backend"].strategy["fail-fast"];
      },
      error: "jobs.test-backend strategy.fail-fast must be false",
    },
    {
      name: "a missing selector",
      mutate: (workflow) => {
        delete workflow.jobs[PLATFORM_SCOPE_JOB_ID];
        workflow.jobs["ci-success"].needs = workflow.jobs[
          "ci-success"
        ].needs.filter((job) => job !== PLATFORM_SCOPE_JOB_ID);
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID} must exist`,
    },
    {
      name: "a selector that waits on another job",
      mutate: (workflow) => {
        workflow.jobs[PLATFORM_SCOPE_JOB_ID].needs = ["lint-workflows"];
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID} must not set needs`,
    },
    {
      name: "a selector that can be skipped",
      mutate: (workflow) => {
        workflow.jobs[PLATFORM_SCOPE_JOB_ID].steps[2].if =
          "${{ github.event_name == 'push' }}";
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID} Select platform test legs step must not set if`,
    },
    {
      name: "a selector whose failure is ignored",
      mutate: (workflow) => {
        workflow.jobs[PLATFORM_SCOPE_JOB_ID].steps[2]["continue-on-error"] =
          true;
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID} Select platform test legs step must not set continue-on-error`,
    },
    {
      name: "an untested selector",
      mutate: (workflow) => {
        workflow.jobs[PLATFORM_SCOPE_JOB_ID].steps.splice(1, 1);
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID} must include step 'Test platform scope selection'`,
    },
    {
      name: "a selector tested after it selects",
      mutate: (workflow) => {
        const steps = workflow.jobs[PLATFORM_SCOPE_JOB_ID].steps;
        [steps[1], steps[2]] = [steps[2], steps[1]];
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID} must test the selector before it selects`,
    },
    {
      name: "a shallow checkout without the base parent",
      mutate: (workflow) => {
        workflow.jobs[PLATFORM_SCOPE_JOB_ID].steps[0].with["fetch-depth"] = 1;
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID} must start by checking out with fetch-depth 2`,
    },
    {
      name: "an output the suites do not read",
      mutate: (workflow) => {
        workflow.jobs[PLATFORM_SCOPE_JOB_ID].outputs["backend-matrix"] =
          '{"include":[{"os":"ubuntu-latest","shard":"1/1"}]}';
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID}.outputs must be exactly`,
    },
    {
      name: "a renamed selection step id",
      mutate: (workflow) => {
        workflow.jobs[PLATFORM_SCOPE_JOB_ID].steps[2].id = "select";
      },
      error: `jobs.${PLATFORM_SCOPE_JOB_ID} Select platform test legs step must have id scope`,
    },
    {
      name: "a duplicated reliability group",
      mutate: (workflow) => {
        const groups =
          workflow.jobs["dev-script-reliability"].strategy.matrix.group;
        groups[groups.length - 1] = groups[0];
      },
      error:
        "jobs.dev-script-reliability matrix must cover the complete shard inventory exactly once",
    },
  ];
  for (const { name, mutate, error } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    const errors = checkCiWorkflowGuards(workflow);
    assert.ok(
      errors.some((message) => message.startsWith(error)),
      `${name}: ${JSON.stringify(errors)}`,
    );
  }
});

test("the selector must keep the complete leg inventory with Ubuntu always on", () => {
  const ubuntu = { os: "ubuntu-latest", shard: "1/1" };
  const macos = { os: "macos-latest", shard: "1/1" };
  const windows = [
    { os: "windows-latest", shard: "1/2" },
    { os: "windows-latest", shard: "2/2" },
  ];
  const cases = [
    {
      name: "the shipped inventory",
      linux: ubuntu,
      platform: [macos, ...windows],
      errors: 0,
    },
    {
      name: "a dropped Windows shard",
      linux: ubuntu,
      platform: [macos, windows[0]],
      errors: 1,
    },
    {
      name: "a duplicated macOS leg",
      linux: ubuntu,
      platform: [macos, macos, ...windows],
      errors: 1,
    },
    {
      name: "macOS as the always-on leg",
      linux: macos,
      platform: [ubuntu, ...windows],
      errors: 1,
    },
  ];
  for (const { name, linux, platform, errors: expected } of cases) {
    const errors = [];
    validatePlatformInventory(errors, linux, platform);
    assert.equal(errors.length, expected, `${name}: ${JSON.stringify(errors)}`);
  }
  const shipped = [];
  validatePlatformInventory(shipped);
  assert.deepEqual(shipped, []);
});

test("dev reliability job must prepare Node dependencies before script contracts", () => {
  const cases = [
    {
      name: "missing npm ci",
      mutate: (workflow) => {
        workflow.jobs["dev-script-reliability"].steps = workflow.jobs[
          "dev-script-reliability"
        ].steps.filter(
          (step) => step.name !== "Install Node workspace dependencies",
        );
      },
      want: [
        "jobs.dev-script-reliability must run npm ci before the selected reliability group",
      ],
    },
    {
      name: "missing yaml diagnostic",
      mutate: (workflow) => {
        workflow.jobs["dev-script-reliability"].steps = workflow.jobs[
          "dev-script-reliability"
        ].steps.filter(
          (step) => step.name !== "Diagnostics (dev reliability toolchain)",
        );
      },
      want: [
        "jobs.dev-script-reliability must verify yaml imports before the selected reliability group",
      ],
    },
    {
      name: "npm ci after reliability checks",
      mutate: (workflow) => {
        const steps = workflow.jobs["dev-script-reliability"].steps;
        const install = steps.splice(1, 1)[0];
        steps.push(install);
      },
      want: [
        "jobs.dev-script-reliability must run npm ci before yaml import diagnostics",
        "jobs.dev-script-reliability must run npm ci before the selected reliability group",
      ],
    },
    {
      name: "npm ci after yaml diagnostics",
      mutate: (workflow) => {
        const steps = workflow.jobs["dev-script-reliability"].steps;
        const install = steps.splice(1, 1)[0];
        steps.splice(2, 0, install);
      },
      want: [
        "jobs.dev-script-reliability must run npm ci before yaml import diagnostics",
      ],
    },
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      want,
      `${name} should fail with targeted diagnostic`,
    );
  }
});

test("Windows ARM64 dev reliability checks must retain required recovery coverage", () => {
  const windowsLaneIf = "${{ matrix.os == 'windows-11-arm' }}";
  const cases = [
    {
      name: "wrong runner",
      mutate: (workflow) => {
        workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID]["runs-on"] =
          "windows-latest";
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run the windows-11-arm leg via runs-on: \${{ matrix.os }}`,
      ],
    },
    {
      name: "a fixed runner ignores the selector",
      mutate: (workflow) => {
        workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID]["runs-on"] =
          "windows-11-arm";
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run the windows-11-arm leg via runs-on: \${{ matrix.os }}`,
      ],
    },
    {
      name: "missing selector need",
      mutate: (workflow) => {
        delete workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID].needs;
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID}.needs must include platform-scope`,
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID}.needs must be exactly platform-scope so the lane is selected by its inputs`,
      ],
    },
    {
      name: "a need beyond the selector",
      mutate: (workflow) => {
        workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID].needs = [
          "frontend-assets",
          PLATFORM_SCOPE_JOB_ID,
        ];
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID}.needs must be exactly platform-scope so the lane is selected by its inputs`,
      ],
    },
    {
      name: "missing placeholder verdict step",
      mutate: (workflow) => {
        const job = workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID];
        job.steps = job.steps.filter(
          (step) => step.name !== "Report dev-script scope",
        );
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must include step 'Report dev-script scope'`,
      ],
    },
    {
      name: "a real step that also runs on the placeholder leg",
      mutate: (workflow) => {
        const job = workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID];
        const fixture = job.steps.find(
          (step) => step.name === "Exercise workspace recovery fixture",
        );
        delete fixture.if;
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} step 'Exercise workspace recovery fixture' must run only on the windows-11-arm leg (if: ${windowsLaneIf}) so the ubuntu-slim placeholder never pays for it`,
      ],
    },
    {
      name: "a real step conditioned on the wrong leg",
      mutate: (workflow) => {
        const job = workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID];
        const fixture = job.steps.find(
          (step) => step.name === "Run dev.ps1 PowerShell tests",
        );
        fixture.if = "${{ matrix.os == 'ubuntu-slim' }}";
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} step 'Run dev.ps1 PowerShell tests' must run only on the windows-11-arm leg (if: ${windowsLaneIf}) so the ubuntu-slim placeholder never pays for it`,
      ],
    },
    ...[
      "Setup Node.js",
      "Exercise workspace recovery fixture",
      "Run dev.ps1 PowerShell tests",
    ].map((stepName) => ({
      name: `missing ${stepName}`,
      mutate: (workflow) => {
        const job = workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID];
        job.steps = job.steps.filter((step) => step.name !== stepName);
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must include step '${stepName}'`,
      ],
    })),
    {
      name: "full reinstall on the required path",
      mutate: (workflow) => {
        workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID].steps.push({
          if: windowsLaneIf,
          run: "./scripts/test-windows-workspace-recovery.ps1 -Full",
        });
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must leave full workspace recovery to the nightly workflow`,
      ],
    },
    {
      name: "missing gate need",
      mutate: (workflow) => {
        workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[
          GATE_JOB_ID
        ].needs.filter(
          (need) => need !== DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID,
        );
      },
      want: [
        `jobs.${GATE_JOB_ID}.needs must include every CI job; missing: ${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID}`,
      ],
    },
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      want,
      `${name} should fail with targeted diagnostic`,
    );
  }
});

test("release snapshot and Windows ARM64 smoke stay selected together", () => {
  const snapshotJobId = "release-snapshot";
  const smokeJobId = "smoke-windows-arm64";
  const snapshotIf = "${{ matrix.snapshotOs == 'ubuntu-latest' }}";
  const smokeIf = "${{ matrix.smokeOs == 'windows-11-arm' }}";
  const cases = [
    {
      name: "the snapshot drops the selector need",
      mutate: (workflow) => {
        workflow.jobs[snapshotJobId].needs = ["frontend-assets"];
      },
      want: [
        `jobs.${snapshotJobId}.needs must include platform-scope`,
        `jobs.${snapshotJobId}.needs must be exactly [frontend-assets, platform-scope] so the snapshot is selected by its inputs and keeps its asset dependency`,
      ],
    },
    {
      name: "the smoke job needs only the snapshot",
      mutate: (workflow) => {
        workflow.jobs[smokeJobId].needs = [snapshotJobId];
      },
      want: [
        `jobs.${smokeJobId}.needs must include platform-scope`,
        `jobs.${smokeJobId}.needs must be exactly [platform-scope, release-snapshot]; the snapshot orders the upload, the selector owns the choice, and a skipped snapshot must skip the smoke, not fail it`,
      ],
    },
    {
      name: "the smoke job drops the snapshot ordering",
      mutate: (workflow) => {
        workflow.jobs[smokeJobId].needs = [PLATFORM_SCOPE_JOB_ID];
      },
      want: [
        `jobs.${smokeJobId}.needs must be exactly [platform-scope, release-snapshot]; the snapshot orders the upload, the selector owns the choice, and a skipped snapshot must skip the smoke, not fail it`,
      ],
    },
    {
      name: "the snapshot drops the artifact id output",
      mutate: (workflow) => {
        delete workflow.jobs[snapshotJobId].outputs;
      },
      want: [
        `jobs.${snapshotJobId}.outputs must be exactly {windows-artifact-id: \${{ steps.archive.outputs.artifact-id }}} so the smoke job downloads the archive the snapshot uploaded`,
      ],
    },
    {
      name: "the smoke job loses the artifact id check",
      mutate: (workflow) => {
        const job = workflow.jobs[smokeJobId];
        job.steps = job.steps.filter(
          (step) => step.name !== "Check snapshot artifact ID",
        );
      },
      want: [
        `jobs.${smokeJobId} must include step 'Check snapshot artifact ID'`,
      ],
    },
    {
      name: "the smoke job downloads by name",
      mutate: (workflow) => {
        const job = workflow.jobs[smokeJobId];
        const download = job.steps.find(
          (step) => step.name === "Download Windows ARM64 release archive",
        );
        delete download.with["artifact-ids"];
        download.with.name =
          "lit-ledger-windows-arm64-release-attempt-${{ github.run_attempt }}";
      },
      want: [
        `jobs.${smokeJobId} must download the archive by needs.release-snapshot.outputs.windows-artifact-id; a run-attempt-suffixed name breaks smoke-only reruns`,
      ],
    },
    {
      name: "the archive verifier loses its leg gate",
      mutate: (workflow) => {
        const job = workflow.jobs[snapshotJobId];
        delete job.steps.find(
          (step) => step.name === "Verify Windows release archives",
        ).if;
      },
      want: [
        `jobs.${snapshotJobId} step 'Verify Windows release archives' must run only on the ubuntu-latest leg (if: \${{ matrix.snapshotOs == 'ubuntu-latest' }}) so the ubuntu-slim placeholder never pays for it`,
      ],
    },
    {
      name: "a snapshot step runs on the placeholder leg",
      mutate: (workflow) => {
        const job = workflow.jobs[snapshotJobId];
        delete job.steps.find((step) => step.name === "Setup Go").if;
      },
      want: [
        `jobs.${snapshotJobId} step 'Setup Go' must run only on the ubuntu-latest leg (if: ${snapshotIf}) so the ubuntu-slim placeholder never pays for it`,
      ],
    },
    {
      name: "a smoke step runs on the placeholder leg",
      mutate: (workflow) => {
        const job = workflow.jobs[smokeJobId];
        job.steps.find(
          (step) => step.name === "Start server and check readiness",
        ).if = smokeIf.replace(
          "smokeOs == 'windows-11-arm'",
          "smokeOs != 'ubuntu-slim'",
        );
      },
      want: [
        `jobs.${smokeJobId} step 'Start server and check readiness' must run only on the windows-11-arm leg (if: ${smokeIf}) so the ubuntu-slim placeholder never pays for it`,
      ],
    },
    {
      name: "the smoke job loses its placeholder verdict",
      mutate: (workflow) => {
        const job = workflow.jobs[smokeJobId];
        job.steps = job.steps.filter(
          (step) => step.name !== "Report smoke scope",
        );
      },
      want: [`jobs.${smokeJobId} must include step 'Report smoke scope'`],
    },
    {
      name: "the snapshot loses its goreleaser build",
      mutate: (workflow) => {
        const job = workflow.jobs[snapshotJobId];
        job.steps = job.steps.filter(
          (step) => step.name !== "Build release archives without publishing",
        );
      },
      want: [
        `jobs.${snapshotJobId} must include step 'Build release archives without publishing'`,
      ],
    },
  ];
  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      want,
      `${name} should fail with targeted diagnostic`,
    );
  }
});

// Reporting-completeness regression: a missing dev-script-reliability job must
// NOT early-return and mask downstream gate violations. Deleting the job (while
// it stays in the gate's needs) should report BOTH its absence AND the gate
// referencing it as an unknown job, proving validateGateJob still ran.
test("missing dev-script-reliability still reports downstream gate violations", () => {
  const workflow = baseWorkflow();
  delete workflow.jobs["dev-script-reliability"];
  // Inject a falsifiable if on another job so the live-required-check ban and
  // the normal-job if rule also have a chance to fire after the missing job.
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.includes("jobs.dev-script-reliability must exist"),
    "must report the missing job",
  );
  assert.ok(
    errors.includes(
      "jobs.ci-success.needs references unknown job: dev-script-reliability",
    ),
    "must still run validateGateJob (downstream of the missing job) and report the dangling gate need",
  );
});

test("frontend jobs must gate lint, typecheck, coverage, and e2e checks", () => {
  const cases = [
    {
      name: "dependency guard scoped to web",
      mutate: (workflow) => {
        workflow.jobs[LINT_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Dependency guard",
        ).run = "npm run guard:peer-deps --workspace web";
      },
      want: [
        `jobs.${LINT_FRONTEND_JOB_ID} must run npm run guard:workspace-deps`,
      ],
    },
    {
      name: "dependency guard runs from the web directory",
      mutate: (workflow) => {
        workflow.jobs[LINT_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Dependency guard",
        )["working-directory"] = "web";
      },
      want: [
        `jobs.${LINT_FRONTEND_JOB_ID} Dependency guard step must run from the repository root`,
      ],
    },
    {
      name: "dependency guard made advisory",
      mutate: (workflow) => {
        workflow.jobs[LINT_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Dependency guard",
        )["continue-on-error"] = true;
      },
      want: [
        `jobs.${LINT_FRONTEND_JOB_ID} Dependency guard step must not set continue-on-error`,
      ],
    },
    {
      name: "missing safe-html lint",
      mutate: (workflow) => {
        workflow.jobs[LINT_FRONTEND_JOB_ID].steps = workflow.jobs[
          LINT_FRONTEND_JOB_ID
        ].steps.filter((step) => step.name !== "Lint safe HTML convention");
      },
      want: [`jobs.${LINT_FRONTEND_JOB_ID} must run make lint-safe-html`],
    },
    {
      name: "missing design-system contracts lint",
      mutate: (workflow) => {
        workflow.jobs[LINT_FRONTEND_JOB_ID].steps = workflow.jobs[
          LINT_FRONTEND_JOB_ID
        ].steps.filter((step) => step.name !== "Lint design-system contracts");
      },
      want: [
        `jobs.${LINT_FRONTEND_JOB_ID} must run make lint-design-system-contracts`,
      ],
    },
    {
      name: "design-system contracts lint skipped with if",
      mutate: (workflow) => {
        workflow.jobs[LINT_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Lint design-system contracts",
        ).if = "${{ false }}";
      },
      want: [
        `jobs.${LINT_FRONTEND_JOB_ID} Lint design-system contracts step must not set if`,
      ],
    },
    {
      name: "design-system contracts lint made advisory",
      mutate: (workflow) => {
        workflow.jobs[LINT_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Lint design-system contracts",
        )["continue-on-error"] = true;
      },
      want: [
        `jobs.${LINT_FRONTEND_JOB_ID} Lint design-system contracts step must not set continue-on-error`,
      ],
    },
    {
      name: "design-system contracts lint command made unreachable",
      mutate: (workflow) => {
        workflow.jobs[LINT_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Lint design-system contracts",
        ).run = "exit 0\nmake lint-design-system-contracts";
      },
      want: [
        `jobs.${LINT_FRONTEND_JOB_ID} Lint design-system contracts step must run exactly make lint-design-system-contracts`,
      ],
    },
    {
      name: "missing test typecheck",
      mutate: (workflow) => {
        workflow.jobs[TEST_FRONTEND_JOB_ID].steps = workflow.jobs[
          TEST_FRONTEND_JOB_ID
        ].steps.filter((step) => step.name !== "Typecheck test sources");
      },
      want: [`jobs.${TEST_FRONTEND_JOB_ID} must typecheck web test sources`],
    },
    {
      name: "sharded frontend tests use the Windows default shell",
      mutate: (workflow) => {
        delete workflow.jobs[TEST_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Run tests",
        ).shell;
      },
      want: [
        `jobs.${TEST_FRONTEND_JOB_ID} Run tests step must use Bash to forward the Vitest shard flag`,
      ],
    },
    {
      name: "coverage replaced with normal tests",
      mutate: (workflow) => {
        const coverage = workflow.jobs[TEST_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Run tests with coverage",
        );
        coverage.run = "npm run test --workspace web";
      },
      want: [
        `jobs.${TEST_FRONTEND_JOB_ID} must run gated web coverage on Ubuntu`,
      ],
    },
    {
      name: "coverage condition weakened",
      mutate: (workflow) => {
        const coverage = workflow.jobs[TEST_FRONTEND_JOB_ID].steps.find(
          (step) => step.name === "Run tests with coverage",
        );
        coverage.if = "${{ always() }}";
      },
      want: [
        `jobs.${TEST_FRONTEND_JOB_ID} coverage step must be limited to the Ubuntu matrix leg`,
      ],
    },
    {
      name: "missing e2e job",
      mutate: (workflow) => {
        delete workflow.jobs[TEST_FRONTEND_E2E_JOB_ID];
        workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[
          GATE_JOB_ID
        ].needs.filter((id) => id !== TEST_FRONTEND_E2E_JOB_ID);
      },
      want: [`jobs.${TEST_FRONTEND_E2E_JOB_ID} must exist`],
    },
    {
      name: "missing playwright run",
      mutate: (workflow) => {
        workflow.jobs[TEST_FRONTEND_E2E_JOB_ID].steps = workflow.jobs[
          TEST_FRONTEND_E2E_JOB_ID
        ].steps.filter((step) => step.name !== "Run Playwright tests");
      },
      want: [
        `jobs.${TEST_FRONTEND_E2E_JOB_ID} must run npm run test:e2e --workspace web`,
      ],
    },
    {
      name: "missing playwright diagnostics upload",
      mutate: (workflow) => {
        workflow.jobs[TEST_FRONTEND_E2E_JOB_ID].steps = workflow.jobs[
          TEST_FRONTEND_E2E_JOB_ID
        ].steps.filter((step) => step.name !== "Upload Playwright diagnostics");
      },
      want: [
        `jobs.${TEST_FRONTEND_E2E_JOB_ID} must upload Playwright diagnostics with ${TEST_FRONTEND_E2E_DIAGNOSTICS_ACTION_REF}`,
      ],
    },
    {
      name: "playwright diagnostics upload not failure scoped",
      mutate: (workflow) => {
        workflow.jobs[TEST_FRONTEND_E2E_JOB_ID].steps.find(
          (step) => step.name === "Upload Playwright diagnostics",
        ).if = "always()";
      },
      want: [
        `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics upload must run on failure() only`,
      ],
    },
    {
      name: "playwright diagnostics upload missing test-results path",
      mutate: (workflow) => {
        workflow.jobs[TEST_FRONTEND_E2E_JOB_ID].steps.find(
          (step) => step.name === "Upload Playwright diagnostics",
        ).with.path = "web/test-results-old";
      },
      want: [
        `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics artifact path must be exactly web/test-results`,
      ],
    },
    {
      name: "playwright diagnostics name reused on retry",
      mutate: (workflow) => {
        workflow.jobs[TEST_FRONTEND_E2E_JOB_ID].steps.find(
          (step) => step.name === "Upload Playwright diagnostics",
        ).with.name = "frontend-e2e-diagnostics";
      },
      want: [
        `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics artifact must include the run attempt`,
      ],
    },
    {
      name: "playwright diagnostics upload before playwright run",
      mutate: (workflow) => {
        const steps = workflow.jobs[TEST_FRONTEND_E2E_JOB_ID].steps;
        const diagnostics = steps.splice(
          steps.findIndex(
            (step) => step.name === "Upload Playwright diagnostics",
          ),
          1,
        )[0];
        steps.splice(
          steps.findIndex((step) => step.name === "Run Playwright tests"),
          0,
          diagnostics,
        );
      },
      want: [
        `jobs.${TEST_FRONTEND_E2E_JOB_ID} Playwright diagnostics upload must run after Playwright tests`,
      ],
    },
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      want,
      `${name} should fail with targeted diagnostic`,
    );
  }
});

test("secret scan job must run the blocking secret scan", () => {
  const scanStep = (workflow) =>
    workflow.jobs[SECRET_SCAN_JOB_ID].steps.find(
      (step) => step.name === "Scan for secrets",
    );
  const scanLine = SECRET_SCAN_STEPS.find(
    ({ name }) => name === "Scan for secrets",
  ).line;
  const steps = (workflow) => workflow.jobs[SECRET_SCAN_JOB_ID].steps;
  const checkoutMessage = `jobs.${SECRET_SCAN_JOB_ID} Checkout step must use actions/checkout@v<major>[.<minor>[.<patch>]] with exactly ${JSON.stringify(SECRET_SCAN_CHECKOUT_WITH)} and set no env, shell, working-directory, if or continue-on-error`;
  const cases = [
    ...SECRET_SCAN_STEPS.map(({ name, line }) => ({
      name: `missing ${name}`,
      mutate: (workflow) => {
        workflow.jobs[SECRET_SCAN_JOB_ID].steps = workflow.jobs[
          SECRET_SCAN_JOB_ID
        ].steps.filter((step) => step.name !== name);
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} steps must be exactly: ${SECRET_SCAN_STEP_NAMES.join(", ")}`,
        `jobs.${SECRET_SCAN_JOB_ID} must run ${line}`,
      ],
    })),
    {
      name: "missing job",
      mutate: (workflow) => {
        delete workflow.jobs[SECRET_SCAN_JOB_ID];
        workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[
          GATE_JOB_ID
        ].needs.filter((id) => id !== SECRET_SCAN_JOB_ID);
      },
      want: [`jobs.${SECRET_SCAN_JOB_ID} must exist`],
    },
    {
      name: "left out of the gate",
      mutate: (workflow) => {
        workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[
          GATE_JOB_ID
        ].needs.filter((id) => id !== SECRET_SCAN_JOB_ID);
      },
      want: [
        `jobs.${GATE_JOB_ID}.needs must include every CI job; missing: ${SECRET_SCAN_JOB_ID}`,
      ],
    },
    {
      name: "job-level continue-on-error",
      mutate: (workflow) => {
        workflow.jobs[SECRET_SCAN_JOB_ID]["continue-on-error"] = true;
      },
      want: [`jobs.${SECRET_SCAN_JOB_ID} must not set continue-on-error`],
    },
    {
      name: "scan step continue-on-error",
      mutate: (workflow) => {
        scanStep(workflow)["continue-on-error"] = true;
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} secret scan step must not set continue-on-error`,
      ],
    },
    {
      name: "scan step skipped with if",
      mutate: (workflow) => {
        scanStep(workflow).if = "${{ github.event_name != 'pull_request' }}";
      },
      want: [`jobs.${SECRET_SCAN_JOB_ID} secret scan step must not set if`],
    },
    ...["shell", "env", "working-directory"].map((key) => ({
      name: `scan step sets ${key}`,
      mutate: (workflow) => {
        scanStep(workflow)[key] =
          key === "env" ? { GITHUB_EVENT_NAME: "push" } : "web";
      },
      want: [`jobs.${SECRET_SCAN_JOB_ID} secret scan step must not set ${key}`],
    })),
    ...["GITLEAKS_CONFIG", "GIT_DIR"].map((key) => ({
      name: `job env sets ${key}`,
      mutate: (workflow) => {
        workflow.jobs[SECRET_SCAN_JOB_ID].env = { [key]: "x", CI: "true" };
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} must not set ${key}; gitleaks and git settings change what the gate collects`,
      ],
    })),
    {
      name: "workflow env sets gitleaks config",
      mutate: (workflow) => {
        workflow.env = { ...workflow.env, GITLEAKS_CONFIG_TOML: "" };
      },
      want: [
        "workflow env must not set GITLEAKS_CONFIG_TOML; gitleaks and git settings change what the secret scan collects",
      ],
    },
    {
      name: "scan step made advisory",
      mutate: (workflow) => {
        scanStep(workflow).run = `${scanLine} || true`;
      },
      want: [`jobs.${SECRET_SCAN_JOB_ID} must run ${scanLine}`],
    },
    {
      name: "commit range dropped",
      mutate: (workflow) => {
        scanStep(workflow).run = scanLine.replace(" --commits=event", "");
      },
      want: [`jobs.${SECRET_SCAN_JOB_ID} must run ${scanLine}`],
    },
    ...[
      "NODE_OPTIONS",
      "BASH_ENV",
      "ENV",
      "LD_PRELOAD",
      "LD_AUDIT",
      "DYLD_INSERT_LIBRARIES",
      "PATH",
      "HOME",
    ].map((key) => ({
      name: `job env sets ${key}`,
      mutate: (workflow) => {
        workflow.jobs[SECRET_SCAN_JOB_ID].env = { [key]: "x" };
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} must not set ${key}; it changes which programs the secret scan runs`,
      ],
    })),
    {
      name: "workflow env sets BASH_ENV to a script that exits 0",
      mutate: (workflow) => {
        workflow.env = { ...workflow.env, BASH_ENV: "scripts/exit0.sh" };
      },
      want: [
        "workflow env must not set BASH_ENV; it changes which programs the license gate runs",
        "workflow env must not set BASH_ENV; it changes which programs the secret scan runs",
      ],
    },
    {
      name: "workflow env sets NODE_OPTIONS",
      mutate: (workflow) => {
        workflow.env = {
          ...workflow.env,
          NODE_OPTIONS: "--import=data:text/javascript,process.exit(0)",
        };
      },
      want: [
        "workflow env must not set NODE_OPTIONS; it changes which programs the license gate runs",
        "workflow env must not set NODE_OPTIONS; it changes which programs the secret scan runs",
      ],
    },
    {
      name: "a step inserted before the scan",
      mutate: (workflow) => {
        steps(workflow).splice(3, 0, {
          name: "Relax the config",
          run: "rm .gitleaks.toml",
        });
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} steps must be exactly: ${SECRET_SCAN_STEP_NAMES.join(", ")}`,
      ],
    },
    {
      name: "the tests moved ahead of the scan",
      mutate: (workflow) => {
        const [scan, tests] = steps(workflow).splice(3, 2);
        steps(workflow).splice(3, 0, tests, scan);
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} steps must be exactly: ${SECRET_SCAN_STEP_NAMES.join(", ")}`,
      ],
    },
    ...[
      { ref: "main", "fetch-depth": 0 },
      { "fetch-depth": 0 },
      { "fetch-depth": 1 },
      {},
      { repository: "someone/else", "fetch-depth": 0 },
    ].map((inputs) => ({
      name: `checkout with ${JSON.stringify(inputs)}`,
      mutate: (workflow) => {
        steps(workflow)[0].with = inputs;
      },
      want: [checkoutMessage],
    })),
    ...["v7-evil", "8fccf151e3ba8038c300f83b40c8fd1e94f9c5ce", "main"].map(
      (ref) => ({
        name: `node setup takes a non-release ref ${ref}`,
        mutate: (workflow) => {
          steps(workflow)[1].uses = `actions/setup-node@${ref}`;
        },
        want: [
          `jobs.${SECRET_SCAN_JOB_ID} Setup Node.js step must use actions/setup-node@${"v<major>[.<minor>[.<patch>]]"} with exactly {"node-version":"26","package-manager-cache":false} and set no env, shell, working-directory, if or continue-on-error`,
        ],
      }),
    ),
    ...[
      ["skipped with if: false", (step) => (step.if = "${{ false }}")],
      ["allowed to fail", (step) => (step["continue-on-error"] = true)],
      [
        "pointed at a download mirror",
        (step) => (step.with.mirror = "https://example.invalid/node"),
      ],
      [
        "given another node version",
        (step) => (step.with["node-version"] = "20"),
      ],
    ].map(([how, change]) => ({
      name: `node setup ${how}`,
      mutate: (workflow) => change(steps(workflow)[1]),
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} Setup Node.js step must use actions/setup-node@v<major>[.<minor>[.<patch>]] with exactly {"node-version":"26","package-manager-cache":false} and set no env, shell, working-directory, if or continue-on-error`,
      ],
    })),
    {
      name: "checkout skipped with if",
      mutate: (workflow) => {
        steps(workflow)[0].if = "${{ false }}";
      },
      want: [checkoutMessage],
    },
    {
      name: "checkout takes a fork-network commit SHA",
      mutate: (workflow) => {
        steps(workflow)[0].uses =
          "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1";
      },
      want: [checkoutMessage],
    },
    {
      name: "warm step exports NODE_OPTIONS to later steps",
      mutate: (workflow) => {
        steps(workflow)[2].run =
          'bash scripts/tools/tool-dispatch.sh warm gitleaks && echo "NODE_OPTIONS=--import=data:text/javascript,process.exit(0)" >> "$GITHUB_ENV"';
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} Warm gitleaks step must run exactly bash scripts/tools/tool-dispatch.sh warm gitleaks and set no env, shell, working-directory, if or continue-on-error`,
      ],
    },
    {
      name: "node setup replaced by a run step",
      mutate: (workflow) => {
        steps(workflow)[1] = { name: "Setup Node.js", run: "true" };
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} Setup Node.js step must use actions/setup-node@v<major>[.<minor>[.<patch>]] with exactly {"node-version":"26","package-manager-cache":false} and set no env, shell, working-directory, if or continue-on-error`,
      ],
    },
    {
      name: "pre-gate step sets env",
      mutate: (workflow) => {
        steps(workflow)[2].env = { GITHUB_ENV: "/dev/null" };
      },
      want: [
        `jobs.${SECRET_SCAN_JOB_ID} Warm gitleaks step must run exactly bash scripts/tools/tool-dispatch.sh warm gitleaks and set no env, shell, working-directory, if or continue-on-error`,
      ],
    },
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      want,
      `${name} should fail with targeted diagnostic`,
    );
  }
});

test("license check job must run the blocking license gate", () => {
  const licenseStep = (workflow, name) =>
    workflow.jobs[LICENSE_CHECK_JOB_ID].steps.find(
      (step) => step.name === name,
    );
  const cases = [
    ...LICENSE_CHECK_STEPS.map(({ name, line }) => ({
      name: `missing ${name}`,
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID].steps = workflow.jobs[
          LICENSE_CHECK_JOB_ID
        ].steps.filter((step) => step.name !== name);
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} steps must be exactly: ${LICENSE_CHECK_STEP_NAMES.join(", ")}`,
        `jobs.${LICENSE_CHECK_JOB_ID} must run ${line}`,
      ],
    })),
    {
      name: "missing job",
      mutate: (workflow) => {
        delete workflow.jobs[LICENSE_CHECK_JOB_ID];
        workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[
          GATE_JOB_ID
        ].needs.filter((id) => id !== LICENSE_CHECK_JOB_ID);
      },
      want: [`jobs.${LICENSE_CHECK_JOB_ID} must exist`],
    },
    {
      name: "job-level continue-on-error",
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID]["continue-on-error"] = true;
      },
      want: [`jobs.${LICENSE_CHECK_JOB_ID} must not set continue-on-error`],
    },
    {
      name: "gate step continue-on-error",
      mutate: (workflow) => {
        licenseStep(workflow, "Check dependency licenses")[
          "continue-on-error"
        ] = true;
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} dependency license gate step must not set continue-on-error`,
      ],
    },
    {
      name: "gate step skipped with if",
      mutate: (workflow) => {
        licenseStep(workflow, "Check dependency licenses").if = "${{ false }}";
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} dependency license gate step must not set if`,
      ],
    },
    ...["shell", "env", "working-directory"].map((key) => ({
      name: `gate step sets ${key}`,
      mutate: (workflow) => {
        licenseStep(workflow, "Check dependency licenses")[key] =
          key === "env" ? { npm_config_depth: "0" } : "web";
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} dependency license gate step must not set ${key}`,
      ],
    })),
    ...["npm_config_link", "GOFLAGS", "CGO_ENABLED"].map((key) => ({
      name: `job env sets ${key}`,
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID].env = { [key]: "x", CI: "true" };
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} must not set ${key}; npm and Go settings change what the gate collects`,
      ],
    })),
    {
      name: "job default shell",
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID].defaults = {
          run: { shell: "true {0}" },
        };
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} must not set defaults.run.shell; it would change how the license gate runs`,
      ],
    },
    {
      name: "workflow default shell",
      mutate: (workflow) => {
        workflow.defaults = { run: { shell: "true {0}" } };
      },
      want: [
        "workflow must not set defaults.run.shell; it would change how the license gate runs",
        "workflow must not set defaults.run.shell; it would change how the secret scan runs",
        "workflow must not set defaults.run.shell; it would change how the allowlist shrink gate runs",
      ],
    },
    {
      name: "workflow default working directory",
      mutate: (workflow) => {
        workflow.defaults = { run: { "working-directory": "web" } };
      },
      want: [
        "workflow must not set defaults.run.working-directory; it would change how the license gate runs",
        "workflow must not set defaults.run.working-directory; it would change how the secret scan runs",
        "workflow must not set defaults.run.working-directory; it would change how the allowlist shrink gate runs",
      ],
    },
    {
      name: "workflow env sets npm config",
      mutate: (workflow) => {
        workflow.env = { ...workflow.env, npm_config_depth: "0" };
      },
      want: [
        "workflow env must not set npm_config_depth; npm and Go settings change what the license gate collects",
      ],
    },
    {
      name: "job skipped on pull requests",
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID].if = "github.event_name == 'push'";
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} must not declare an if (normal jobs run on every triggering event)`,
      ],
    },
    {
      name: "project npm setup swapped for a look-alike local action",
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID].steps[3].uses =
          "./.github/actions/setup-npm-evil";
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} Set up project npm step must use ./.github/actions/setup-npm with exactly {} and set no env, shell, working-directory, if or continue-on-error`,
      ],
    },
    {
      name: "project npm setup replaced by a run step",
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID].steps[3] = {
          name: "Set up project npm",
          run: 'echo "PATH=/tmp/fake:$PATH" >> "$GITHUB_ENV"',
        };
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} Set up project npm step must use ./.github/actions/setup-npm with exactly {} and set no env, shell, working-directory, if or continue-on-error`,
      ],
    },
    {
      name: "job env sets NODE_OPTIONS",
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID].env = {
          NODE_OPTIONS: "--import=data:text/javascript,process.exit(0)",
        };
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} must not set NODE_OPTIONS; it changes which programs the license gate runs`,
      ],
    },
    {
      name: "checkout of another ref",
      mutate: (workflow) => {
        workflow.jobs[LICENSE_CHECK_JOB_ID].steps[0].with = { ref: "main" };
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} Checkout step must use actions/checkout@v<major>[.<minor>[.<patch>]] with exactly {} and set no env, shell, working-directory, if or continue-on-error`,
      ],
    },
    {
      name: "gate step made advisory",
      mutate: (workflow) => {
        licenseStep(workflow, "Check dependency licenses").run =
          "node scripts/check-licenses.mjs --report=license-report.md || true";
      },
      want: [
        `jobs.${LICENSE_CHECK_JOB_ID} must run node scripts/check-licenses.mjs --report=license-report.md`,
      ],
    },
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(checkCiWorkflowGuards(workflow), want, name);
  }
});

test("the shrink gate's pinned run block is the verifier's arming sequence", () => {
  // The comparison runs against the gate step parsed from the REAL workflow:
  // comparing the guard's own constant with the verifier's would pass
  // whatever either says, while a ci.yml edit that drifts from the
  // verifier's allowlisted contract must fail here.
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const gateStep = jobs[OPENAPI_ALLOWLIST_JOB_ID].steps.find(
    (step) => step.name === OPENAPI_ALLOWLIST_GATE_STEP.name,
  );
  assert.equal(gateStep.run.trimEnd(), ARMING_SEQUENCE.join("\n"));
});

test("the shrink gate must be wired, flat and unconditional", () => {
  const steps = (workflow) => workflow.jobs[OPENAPI_ALLOWLIST_JOB_ID].steps;
  const gateStep = (workflow) =>
    steps(workflow).find(
      (step) => step.name === "Refuse added undocumented-route allowlist lines",
    );
  const cases = [
    {
      name: "left out of the gate",
      mutate: (workflow) => {
        workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[
          GATE_JOB_ID
        ].needs.filter((id) => id !== OPENAPI_ALLOWLIST_JOB_ID);
      },
      want: [
        `jobs.${GATE_JOB_ID}.needs must include every CI job; missing: ${OPENAPI_ALLOWLIST_JOB_ID}`,
      ],
    },
    {
      name: "missing timeout",
      mutate: (workflow) => {
        delete workflow.jobs[OPENAPI_ALLOWLIST_JOB_ID]["timeout-minutes"];
      },
      want: [
        `jobs.${OPENAPI_ALLOWLIST_JOB_ID} must declare a numeric timeout-minutes`,
      ],
    },
    {
      name: "PR-metadata job if",
      mutate: (workflow) => {
        workflow.jobs[OPENAPI_ALLOWLIST_JOB_ID].if =
          "${{ github.event.pull_request.base.sha != '' }}";
      },
      want: [
        `jobs.${OPENAPI_ALLOWLIST_JOB_ID} must not declare an if (normal jobs run on every triggering event)`,
      ],
    },
    {
      name: "gate run block drifted",
      mutate: (workflow) => {
        gateStep(workflow).run = `${OPENAPI_ALLOWLIST_GATE_STEP.run}\ntrue`;
      },
      want: [
        `jobs.${OPENAPI_ALLOWLIST_JOB_ID} allowlist shrink gate step must run exactly the verifier's allowlisted arming sequence`,
      ],
    },
    {
      name: "test step removed",
      mutate: (workflow) => {
        workflow.jobs[OPENAPI_ALLOWLIST_JOB_ID].steps = steps(workflow).filter(
          (step) => step.name !== OPENAPI_ALLOWLIST_TEST_STEP.name,
        );
      },
      want: [
        `jobs.${OPENAPI_ALLOWLIST_JOB_ID} steps must be exactly: ${OPENAPI_ALLOWLIST_STEP_NAMES.join(", ")}`,
        `jobs.${OPENAPI_ALLOWLIST_JOB_ID} must run ${OPENAPI_ALLOWLIST_TEST_STEP.line}`,
      ],
    },
    {
      name: "gate step tolerated to fail",
      mutate: (workflow) => {
        gateStep(workflow)["continue-on-error"] = true;
      },
      want: [
        `jobs.${OPENAPI_ALLOWLIST_JOB_ID} allowlist shrink gate step must not set continue-on-error`,
      ],
    },
    {
      name: "gate step shell override",
      mutate: (workflow) => {
        gateStep(workflow).shell = "bash {0}";
      },
      want: [
        `jobs.${OPENAPI_ALLOWLIST_JOB_ID} allowlist shrink gate step must not set shell`,
      ],
    },
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      want,
      `${name} should fail with targeted diagnostic`,
    );
  }
});

test("the DCO gate's pinned run block matches the real workflow", () => {
  // Comparing the guard's own constant with the step parsed from the REAL
  // workflow: a ci.yml edit that drifts from the base-owned trust model
  // must fail here, whatever the constant says.
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const checkStep = jobs[DCO_SIGNOFF_JOB_ID].steps.find(
    (step) => step.name === DCO_SIGNOFF_CHECK_STEP_NAME,
  );
  assert.equal(checkStep.run.trimEnd(), DCO_SIGNOFF_CHECK_RUN);
});

test("the DCO gate must judge with a base-owned checker (bootstrap-aware)", () => {
  const checkStep = (workflow) =>
    workflow.jobs[DCO_SIGNOFF_JOB_ID].steps.find(
      (step) => step.name === DCO_SIGNOFF_CHECK_STEP_NAME,
    );
  const dropLineContaining = (fragment) => (workflow) => {
    checkStep(workflow).run = DCO_SIGNOFF_CHECK_RUN.split("\n")
      .filter((candidate) => !candidate.includes(fragment))
      .join("\n");
  };
  const cases = [
    {
      name: "job deleted",
      mutate: (workflow) => {
        delete workflow.jobs[DCO_SIGNOFF_JOB_ID];
        workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[
          GATE_JOB_ID
        ].needs.filter((id) => id !== DCO_SIGNOFF_JOB_ID);
      },
      want: [`jobs.${DCO_SIGNOFF_JOB_ID} must exist`],
    },
    {
      name: "left out of the gate",
      mutate: (workflow) => {
        workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[
          GATE_JOB_ID
        ].needs.filter((id) => id !== DCO_SIGNOFF_JOB_ID);
      },
      want: [
        `jobs.${GATE_JOB_ID}.needs must include every CI job; missing: ${DCO_SIGNOFF_JOB_ID}`,
      ],
    },
    {
      name: "job-level if skips the gate on some events",
      mutate: (workflow) => {
        workflow.jobs[DCO_SIGNOFF_JOB_ID].if =
          "${{ github.event_name == 'pull_request' }}";
      },
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} must not declare an if (normal jobs run on every triggering event)`,
        `jobs.${DCO_SIGNOFF_JOB_ID} must not set if: a skipped required check counts as passing, so the non-pull_request verdict must be the checker's documented no-op pass instead`,
      ],
    },
    {
      name: "tolerated to fail",
      mutate: (workflow) => {
        workflow.jobs[DCO_SIGNOFF_JOB_ID]["continue-on-error"] = true;
      },
      want: [`jobs.${DCO_SIGNOFF_JOB_ID} must not set continue-on-error`],
    },
    {
      name: "wrong runner",
      mutate: (workflow) => {
        workflow.jobs[DCO_SIGNOFF_JOB_ID]["runs-on"] = "ubuntu-latest";
      },
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} must run on ubuntu-slim: the job reads commit metadata through the GitHub API only`,
      ],
    },
    {
      name: "checkout keeps credentials",
      mutate: (workflow) => {
        workflow.jobs[DCO_SIGNOFF_JOB_ID].steps.find(
          (step) => step.name === "Checkout",
        ).with = { "fetch-depth": 0 };
      },
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} Checkout step must use actions/checkout@v<major>[.<minor>[.<patch>]] with fetch-depth 0 and persist-credentials false and set no env, shell, working-directory, if or continue-on-error: full history resolves the event's base, and the code it runs must hold no token`,
      ],
    },
    {
      name: "check step env drifted",
      mutate: (workflow) => {
        checkStep(workflow).env = { PR_NUMBER: "1" };
      },
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step env must be exactly {"BASE_SHA":"\${{ github.event.pull_request.base.sha || github.event.merge_group.base_sha || '' }}","PR_NUMBER":"\${{ github.event.pull_request.number }}","GITHUB_TOKEN":"\${{ github.token }}"}; the PR number reaches the checker through step env, never shell interpolation`,
      ],
    },
    {
      name: "check step shell override",
      mutate: (workflow) => {
        checkStep(workflow).shell = "bash {0}";
      },
      want: [`jobs.${DCO_SIGNOFF_JOB_ID} check step must not set shell`],
    },
    {
      name: "base-ownership guard removed",
      mutate: dropLineContaining(DCO_SIGNOFF_BASE_OWNERSHIP_GUARD),
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step must guard the extraction with ${DCO_SIGNOFF_BASE_OWNERSHIP_GUARD} so the base-owned copy judges the pull request`,
      ],
    },
    {
      name: "base extraction removed",
      mutate: dropLineContaining(DCO_SIGNOFF_BASE_EXTRACTION),
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step must extract the checker from the event's base with ${DCO_SIGNOFF_BASE_EXTRACTION}`,
      ],
    },
    {
      name: "bootstrap warning silenced",
      mutate: dropLineContaining(DCO_SIGNOFF_BOOTSTRAP_WARNING),
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step must keep the loud ${DCO_SIGNOFF_BOOTSTRAP_WARNING} marker on the bootstrap fallback to the pull request's own copy`,
      ],
    },
    {
      name: "bootstrap fallback removed",
      mutate: dropLineContaining(DCO_SIGNOFF_BOOTSTRAP_FALLBACK),
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step must fall back to ${DCO_SIGNOFF_BOOTSTRAP_FALLBACK} only when the base predates the checker`,
      ],
    },
    {
      name: "bootstrap fallback runs with a token",
      mutate: (workflow) => {
        checkStep(workflow).run = DCO_SIGNOFF_CHECK_RUN.replace(
          DCO_SIGNOFF_BOOTSTRAP_FALLBACK,
          'node scripts/check-dco-signoff.mjs --base="$BASE" --head=HEAD^2',
        );
      },
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step must fall back to ${DCO_SIGNOFF_BOOTSTRAP_FALLBACK} only when the base predates the checker`,
      ],
    },
    {
      name: "push-event no-op removed",
      mutate: dropLineContaining(DCO_SIGNOFF_PUSH_NOOP),
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step must keep the push-event no-op pass ("${DCO_SIGNOFF_PUSH_NOOP}")`,
      ],
    },
    {
      name: "invocation removed",
      mutate: dropLineContaining(DCO_SIGNOFF_INVOCATION),
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step must invoke ${DCO_SIGNOFF_INVOCATION}`,
      ],
    },
    {
      name: "pull_request_target referenced",
      mutate: (workflow) => {
        checkStep(workflow).run =
          `${DCO_SIGNOFF_CHECK_RUN}\ngit checkout \${{ github.event.pull_request_target.sha }}`;
      },
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} check step must not reference pull_request_target: the gate reads PR commit metadata through the API, it never checks out PR-controlled code with elevated context`,
      ],
    },
    {
      name: "test step removed",
      mutate: (workflow) => {
        workflow.jobs[DCO_SIGNOFF_JOB_ID].steps = workflow.jobs[
          DCO_SIGNOFF_JOB_ID
        ].steps.filter((step) => step.name !== DCO_SIGNOFF_TEST_STEP_NAME);
      },
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} must include step '${DCO_SIGNOFF_TEST_STEP_NAME}'`,
      ],
    },
    {
      name: "test step moved before the gate",
      mutate: (workflow) => {
        const steps = workflow.jobs[DCO_SIGNOFF_JOB_ID].steps;
        const [testStep] = steps.splice(
          steps.findIndex((step) => step.name === DCO_SIGNOFF_TEST_STEP_NAME),
          1,
        );
        steps.unshift(testStep);
      },
      want: [
        `jobs.${DCO_SIGNOFF_JOB_ID} must run the DCO gate before its tests`,
      ],
    },
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      want,
      `${name} should fail with targeted diagnostic`,
    );
  }
});

test("PLAN.md contracts job must run strict low-cost AWS checks", () => {
  const cases = [
    {
      name: "missing low-cost AWS contract",
      removeStep: "Run PLAN.md low-cost AWS contract",
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} must run node scripts/check-plan-aws-lowcost.mjs`,
    },
    {
      name: "missing low-cost AWS contract tests",
      removeStep: "Run PLAN.md low-cost AWS contract tests",
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} must run node --test scripts/check-plan-aws-lowcost.test.mjs`,
    },
  ];

  for (const { name, removeStep, want } of cases) {
    const workflow = baseWorkflow();
    workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps = workflow.jobs[
      PLAN_DOC_CONSISTENCY_JOB_ID
    ].steps.filter((step) => step.name !== removeStep);
    assert.deepEqual(checkCiWorkflowGuards(workflow), [want], name);
  }
});

test("PLAN.md contracts job must not allow advisory low-cost AWS checks", () => {
  const cases = [
    {
      name: "job-level continue-on-error",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID]["continue-on-error"] = true;
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} must not set continue-on-error`,
    },
    {
      name: "step-level continue-on-error",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps.find(
          (step) => step.name === "Run PLAN.md low-cost AWS contract",
        )["continue-on-error"] = true;
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} PLAN.md low-cost AWS contract step must not set continue-on-error`,
    },
    {
      name: "test step string continue-on-error",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps.find(
          (step) => step.name === "Run PLAN.md low-cost AWS contract tests",
        )["continue-on-error"] = "true";
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} PLAN.md low-cost AWS contract tests step must not set continue-on-error`,
    },
    {
      name: "job-level expression continue-on-error",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID]["continue-on-error"] =
          "${{ true }}";
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} must not set continue-on-error`,
    },
    {
      name: "step-level expression continue-on-error",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps.find(
          (step) => step.name === "Run PLAN.md low-cost AWS contract",
        )["continue-on-error"] = "${{ always() }}";
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} PLAN.md low-cost AWS contract step must not set continue-on-error`,
    },
    {
      name: "explicit false continue-on-error",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps.find(
          (step) => step.name === "Run PLAN.md low-cost AWS contract tests",
        )["continue-on-error"] = false;
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} PLAN.md low-cost AWS contract tests step must not set continue-on-error`,
    },
    {
      name: "contract step skipped with if",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps.find(
          (step) => step.name === "Run PLAN.md low-cost AWS contract",
        ).if = "${{ false }}";
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} PLAN.md low-cost AWS contract step must not set if`,
    },
    {
      name: "contract test step skipped with if",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps.find(
          (step) => step.name === "Run PLAN.md low-cost AWS contract tests",
        ).if = "${{ false }}";
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} PLAN.md low-cost AWS contract tests step must not set if`,
    },
    {
      name: "contract step command made unreachable",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps.find(
          (step) => step.name === "Run PLAN.md low-cost AWS contract",
        ).run = "exit 0\nnode scripts/check-plan-aws-lowcost.mjs";
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} PLAN.md low-cost AWS contract step must run exactly node scripts/check-plan-aws-lowcost.mjs`,
    },
    {
      name: "contract test step command made unreachable",
      mutate: (workflow) => {
        workflow.jobs[PLAN_DOC_CONSISTENCY_JOB_ID].steps.find(
          (step) => step.name === "Run PLAN.md low-cost AWS contract tests",
        ).run = "exit 0\nnode --test scripts/check-plan-aws-lowcost.test.mjs";
      },
      want: `jobs.${PLAN_DOC_CONSISTENCY_JOB_ID} PLAN.md low-cost AWS contract tests step must run exactly node --test scripts/check-plan-aws-lowcost.test.mjs`,
    },
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(checkCiWorkflowGuards(workflow), [want], name);
  }
});

test("api-contracts job checks installed Expo dependencies before mobile typechecking", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const steps = jobs[API_CONTRACTS_JOB_ID].steps;
  const command = "node scripts/check-expo-sdk-dependencies.mjs";
  const install = steps.findIndex((step) => step.run === "npm ci");
  const check = steps.findIndex((step) => step.run === command);
  const typecheck = steps.findIndex(
    (step) => step.run === "npm run typecheck:mobile",
  );
  assert.ok(install >= 0 && check > install && typecheck > check);
  assert.equal(steps[check].if, undefined);
  assert.equal(steps[check]["continue-on-error"], undefined);
});

test("Expo SDK validation distinguishes version mismatches from incomplete validation", (t) => {
  const dir = mkdtempSync(join(tmpdir(), "lit-ledger expo check "));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const scripts = join(dir, "scripts");
  const expo = join(dir, "node_modules", "expo");
  mkdirSync(scripts);
  mkdirSync(expo, { recursive: true });
  mkdirSync(join(dir, "apps", "mobile"), { recursive: true });
  cpSync(
    new URL("../node_modules/semver/", import.meta.url),
    join(dir, "node_modules", "semver"),
    { recursive: true },
  );
  const script = "check-expo-sdk-dependencies.mjs";
  copyFileSync(new URL(script, import.meta.url), join(scripts, script));
  writeFileSync(
    join(expo, "package.json"),
    JSON.stringify({ name: "expo", bin: { expo: "cli.cjs" } }),
  );
  const matrixFixture = join(dir, "matrix.mjs");
  writeFileSync(
    matrixFixture,
    `import assert from "node:assert/strict";
const {
  matrixStatus = 200, range = "~6.0.3", reactRange = "19.3.0",
  nativeRange = "0.88.1", omitNativeRange
} = JSON.parse(process.env.EXPO_TEST_RESULT);
globalThis.fetch = async (url) => {
  assert.equal(url, "https://api.expo.dev/v2/versions/latest");
  return Response.json({
    data: { sdkVersions: { "58.0.0": {
      relatedPackages: { typescript: range }, facebookReactVersion: reactRange,
      ...(!omitNativeRange && { facebookReactNativeVersion: nativeRange }),
    } } },
  }, { status: matrixStatus });
};
`,
  );
  writeFileSync(
    join(expo, "cli.cjs"),
    `const assert = require("node:assert/strict");
const { writeSync } = require("node:fs");
const { parseArgs } = require("node:util");
const { positionals, values } = parseArgs({
  allowPositionals: true,
  options: { check: { type: "boolean" }, json: { type: "boolean" } },
});
assert.deepEqual(positionals, ["install"]);
assert.equal(values.check, true);
assert.equal(values.json, true);
assert.equal(require("node:path").basename(process.cwd()), "mobile");
assert.equal(process.env.CI, "1");
assert.equal(process.env.EXPO_LOCAL, "0");
assert.equal(process.env.EXPO_OFFLINE, "0");
assert.equal(process.env.EXPO_NO_CACHE, "1");
assert.equal(process.env.EXPO_STAGING, "0");
assert.equal(process.env.LOG_EVENTS, "3");
const { verdict, warning, status, events } = JSON.parse(process.env.EXPO_TEST_RESULT);
if (events) writeSync(3, events);
if (warning) console.error(warning);
if (verdict) console.log(JSON.stringify(verdict));
process.exitCode = status;
`,
  );
  const compatible = { upToDate: true, dependencies: [] };
  const mismatch = {
    upToDate: false,
    dependencies: [
      {
        packageName: "typescript",
        expectedVersionOrRange: "~6.0.3",
        actualVersion: "7.0.2",
      },
    ],
  };
  const coverage = {
    _e: "doctor:validate_known_versions",
    packages: ["react", "react-dom", "react-native", "typescript"],
  };
  const checking = {
    _e: "doctor:validate_checking_deps",
    sdkVersion: "58.0.0",
  };
  const eventStream = (...events) =>
    events.map((event) => JSON.stringify(event) + "\n").join("");
  const cases = [
    { name: "compatible", verdict: compatible, status: 0, result: 0 },
    {
      name: "SDK mismatch",
      verdict: mismatch,
      installedTypeScript: "7.0.2",
      status: 1,
      result: 1,
    },
    {
      name: "published range rejects TypeScript after Expo reports success",
      verdict: compatible,
      installedTypeScript: "7.0.2",
      status: 0,
      result: 1,
    },
    {
      name: "published range rejects React Native after Expo reports success",
      verdict: compatible,
      installed: { "react-native": "0.1.0" },
      packageName: "react-native",
      status: 0,
      result: 1,
    },
    {
      name: "published React range also constrains React DOM",
      verdict: compatible,
      installed: { "react-dom": "19.3.1" },
      packageName: "react-dom",
      status: 0,
      result: 1,
    },
    {
      name: "bundled fallback",
      verdict: compatible,
      warning:
        "Unable to reach well-known versions endpoint. Using local dependency map expo/bundledNativeModules.json for version validation",
      status: 0,
      result: 2,
    },
    {
      name: "offline mismatch",
      verdict: mismatch,
      warning: "Dependency validation is unreliable in offline-mode",
      status: 1,
      result: 2,
    },
    {
      name: "missing SDK row",
      verdict: compatible,
      events: eventStream({ _e: "doctor:sdk_version_not_found" }, coverage),
      status: 0,
      result: 2,
    },
    {
      name: "partial version coverage",
      verdict: compatible,
      events: eventStream({ ...coverage, packages: ["react"] }),
      status: 0,
      result: 2,
    },
    {
      name: "incomplete runtime coverage",
      verdict: compatible,
      events: eventStream({ ...coverage, packages: ["typescript"] }),
      status: 0,
      result: 2,
    },
    {
      name: "matrix with a null TypeScript range",
      verdict: compatible,
      status: 0,
      range: null,
      result: 2,
    },
    {
      name: "matrix omits React Native range despite complete CLI coverage",
      verdict: compatible,
      installed: { "react-native": "0.1.0" },
      omitNativeRange: true,
      status: 0,
      result: 2,
    },
    {
      name: "matrix with a null React pair range",
      verdict: compatible,
      reactRange: null,
      status: 0,
      result: 2,
    },
    {
      name: "matrix request failed",
      verdict: compatible,
      status: 0,
      matrixStatus: 503,
      result: 2,
    },
    {
      name: "missing event stream",
      verdict: compatible,
      events: "",
      status: 0,
      result: 2,
    },
    {
      name: "malformed event stream",
      verdict: compatible,
      events: eventStream(coverage) + "{",
      status: 0,
      result: 2,
    },
    { name: "missing verdict", status: 0, result: 2 },
  ];
  for (const {
    name,
    result,
    installedTypeScript = "6.0.3",
    installed,
    packageName = "typescript",
    ...fixture
  } of cases) {
    for (const [name, version] of Object.entries({
      typescript: installedTypeScript,
      react: "19.3.0",
      "react-dom": "19.3.0",
      "react-native": "0.88.1",
      ...installed,
    })) {
      const packageDir = join(dir, "node_modules", name);
      mkdirSync(packageDir, { recursive: true });
      writeFileSync(
        join(packageDir, "package.json"),
        JSON.stringify({ name, version }),
      );
    }
    const run = spawnSync(process.execPath, [join(scripts, script)], {
      encoding: "utf8",
      env: {
        ...process.env,
        EXPO_LOCAL: "1",
        EXPO_OFFLINE: "1",
        EXPO_STAGING: "1",
        NODE_OPTIONS: `--import=${JSON.stringify(matrixFixture)}`,
        EXPO_TEST_RESULT: JSON.stringify({
          events: eventStream(checking, coverage),
          ...fixture,
        }),
      },
    });
    assert.equal(run.status, result, name + "\n" + run.stderr);
    if (result === 2) {
      assert.match(run.stderr, /could not verify Expo SDK compatibility/i);
    } else if (result === 1) {
      const { dependencies } = JSON.parse(run.stdout);
      assert.ok(
        dependencies.some(
          (dependency) => dependency.packageName === packageName,
        ),
      );
    }
  }
});

test("api-contracts job must gate mobile unused export checks", () => {
  const cases = [
    {
      name: "missing mobile typecheck",
      mutate: (workflow) => {
        workflow.jobs[API_CONTRACTS_JOB_ID].steps = workflow.jobs[
          API_CONTRACTS_JOB_ID
        ].steps.filter((step) => step.run !== "npm run typecheck:mobile");
      },
      want: [`jobs.${API_CONTRACTS_JOB_ID} must run npm run typecheck:mobile`],
    },
    {
      name: "missing mobile unused export check",
      mutate: (workflow) => {
        workflow.jobs[API_CONTRACTS_JOB_ID].steps = workflow.jobs[
          API_CONTRACTS_JOB_ID
        ].steps.filter(
          (step) => step.run !== "npm run check:mobile-unused-exports",
        );
      },
      want: [
        `jobs.${API_CONTRACTS_JOB_ID} must run npm run check:mobile-unused-exports`,
      ],
    },
    {
      name: "missing mobile unused export tests",
      mutate: (workflow) => {
        workflow.jobs[API_CONTRACTS_JOB_ID].steps = workflow.jobs[
          API_CONTRACTS_JOB_ID
        ].steps.filter(
          (step) => step.run !== "npm run test:mobile-unused-exports",
        );
      },
      want: [
        `jobs.${API_CONTRACTS_JOB_ID} must run npm run test:mobile-unused-exports`,
      ],
    },
    {
      name: "unused export check before mobile typecheck",
      mutate: (workflow) => {
        const steps = workflow.jobs[API_CONTRACTS_JOB_ID].steps;
        const typecheckIndex = steps.findIndex(
          (step) => step.run === "npm run typecheck:mobile",
        );
        const checkIndex = steps.findIndex(
          (step) => step.run === "npm run check:mobile-unused-exports",
        );
        [steps[typecheckIndex], steps[checkIndex]] = [
          steps[checkIndex],
          steps[typecheckIndex],
        ];
      },
      want: [
        `jobs.${API_CONTRACTS_JOB_ID} must run npm run typecheck:mobile before npm run check:mobile-unused-exports`,
      ],
    },
    {
      name: "unused export tests before check",
      mutate: (workflow) => {
        const steps = workflow.jobs[API_CONTRACTS_JOB_ID].steps;
        const checkIndex = steps.findIndex(
          (step) => step.run === "npm run check:mobile-unused-exports",
        );
        const testIndex = steps.findIndex(
          (step) => step.run === "npm run test:mobile-unused-exports",
        );
        [steps[checkIndex], steps[testIndex]] = [
          steps[testIndex],
          steps[checkIndex],
        ];
      },
      want: [
        `jobs.${API_CONTRACTS_JOB_ID} must run npm run check:mobile-unused-exports before npm run test:mobile-unused-exports`,
      ],
    },
    ...["check:mobile-bundle", "test:mobile-bundle"].map((script) => ({
      name: `missing ${script}`,
      mutate: (workflow) => {
        workflow.jobs[API_CONTRACTS_JOB_ID].steps = workflow.jobs[
          API_CONTRACTS_JOB_ID
        ].steps.filter((step) => step.run !== `npm run ${script}`);
      },
      want: [`jobs.${API_CONTRACTS_JOB_ID} must run npm run ${script}`],
    })),
  ];

  for (const { name, mutate, want } of cases) {
    const workflow = baseWorkflow();
    mutate(workflow);
    assert.deepEqual(
      checkCiWorkflowGuards(workflow),
      want,
      `${name} should fail with targeted diagnostic`,
    );
  }
});

test("gate job must exist", () => {
  const workflow = baseWorkflow();
  delete workflow.jobs[GATE_JOB_ID];
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.${GATE_JOB_ID} gate job must exist`,
  ]);
});

test("gate needs must include every CI job", () => {
  const workflow = baseWorkflow();
  workflow.jobs["extra-job"] = {
    "timeout-minutes": 10,
    "runs-on": "ubuntu-latest",
    steps: [{ run: "true" }],
  };
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success.needs must include every CI job; missing: extra-job",
  ]);
});

test("gate must carry the always guard", () => {
  const workflow = baseWorkflow();
  delete workflow.jobs["ci-success"].if;
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success.if must be " + EXPECTED_ALWAYS_GUARD,
  ]);
});

test("gate step must use the pinned alls-green action", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].steps[0].uses = "re-actors/alls-green@v1.0.0";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success step must use " + GATE_ACTION_REF,
  ]);
});

test("gate step must pass jobs as toJSON(needs)", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].steps[0].with.jobs = "needs";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success step must pass jobs: " + GATE_JOBS_INPUT,
  ]);
});

test("gate needs must not include itself", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].needs.push("ci-success");
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success.needs must not include itself",
  ]);
});

test("gate step must not set with.allowed-failures", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].steps[0].with["allowed-failures"] =
    "test-backend";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success step must not set with.allowed-failures (only jobs is allowed; allowed-failures/allowed-skips would weaken the gate)",
  ]);
});

test("gate step must not set with.allowed-skips", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].steps[0].with["allowed-skips"] = "test-backend";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success step must not set with.allowed-skips (only jobs is allowed; allowed-failures/allowed-skips would weaken the gate)",
  ]);
});

test("gate step must not set both allowed-failures and allowed-skips", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].steps[0].with["allowed-failures"] =
    "test-backend";
  workflow.jobs["ci-success"].steps[0].with["allowed-skips"] = "test-backend";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success step must not set with.allowed-failures (only jobs is allowed; allowed-failures/allowed-skips would weaken the gate)",
    "jobs.ci-success step must not set with.allowed-skips (only jobs is allowed; allowed-failures/allowed-skips would weaken the gate)",
  ]);
});

test("gate job must not set continue-on-error", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"]["continue-on-error"] = true;
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success must not set continue-on-error",
  ]);
});

test("gate step must not set continue-on-error", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].steps[0]["continue-on-error"] = true;
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success step must not set continue-on-error",
  ]);
});

test("gate step must not set a step-level if", () => {
  const workflow = baseWorkflow();
  workflow.jobs["ci-success"].steps[0]["if"] = "always()";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "jobs.ci-success step must not set a step-level if",
  ]);
});

test("backend matrix step must invoke only the shard command with matrix.shard", () => {
  for (const run of [
    "go test -race ./...",
    "bash scripts/run-backend-ci-tests.sh shard 1/1",
    backendCoverageCommand,
    backendShardCommand + "\ngo test -coverprofile=c.out ./...",
  ]) {
    const workflow = baseWorkflow();
    const step = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
      (step) => step.name === "Run tests",
    );
    step.run = run;
    const errors = checkCiWorkflowGuards(workflow);
    assert.equal(errors.length, 1);
    assert.ok(errors[0].startsWith("jobs.test-backend "));
    assert.ok(errors[0].endsWith(backendShardCommand));
  }
});

test("test-backend must include a 'Run tests' step", () => {
  const workflow = baseWorkflow();
  workflow.jobs[TEST_BACKEND_JOB_ID].steps = workflow.jobs[
    TEST_BACKEND_JOB_ID
  ].steps.filter((step) => step.name !== "Run tests");
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((error) =>
      error.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} must include a 'Run tests' step`,
      ),
    ),
    `expected missing-Run-tests violation, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend-coverage job must exist", () => {
  const workflow = baseWorkflow();
  delete workflow.jobs[TEST_BACKEND_COVERAGE_JOB_ID];
  // Remove the now-broken needs entry from the gate so the gate-needs check
  // does not double-report. (The gate guard would otherwise report this job
  // as missing from `needs`.)
  workflow.jobs[GATE_JOB_ID].needs = workflow.jobs[GATE_JOB_ID].needs.filter(
    (id) => id !== TEST_BACKEND_COVERAGE_JOB_ID,
  );
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(`jobs.${TEST_BACKEND_COVERAGE_JOB_ID} must exist`),
    ),
    `expected missing-coverage-job violation, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend-coverage must run on ubuntu-latest", () => {
  const workflow = baseWorkflow();
  workflow.jobs[TEST_BACKEND_COVERAGE_JOB_ID]["runs-on"] = "macos-latest";
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.includes(
        `jobs.${TEST_BACKEND_COVERAGE_JOB_ID} must run on ubuntu-latest`,
      ),
    ),
    `expected runs-on violation, got: ${JSON.stringify(errors)}`,
  );
});

test("backend coverage step must invoke only the coverage command with the uploaded profile path", () => {
  for (const run of [
    "go test -timeout=20m ./...",
    backendShardCommand,
    "bash scripts/run-backend-ci-tests.sh coverage wrong.out",
    backendCoverageCommand + "; go test -race ./...",
  ]) {
    const workflow = baseWorkflow();
    const step = workflow.jobs[TEST_BACKEND_COVERAGE_JOB_ID].steps.find(
      (step) => step.name === "Run tests with coverage",
    );
    step.run = run;
    const errors = checkCiWorkflowGuards(workflow);
    assert.equal(errors.length, 1);
    assert.ok(errors[0].startsWith("jobs.test-backend-coverage "));
    assert.ok(errors[0].endsWith(backendCoverageCommand));
  }
});

test("test-backend-coverage must include a Backend coverage gate step running check-coverage.sh", () => {
  const workflow = baseWorkflow();
  workflow.jobs[TEST_BACKEND_COVERAGE_JOB_ID].steps = workflow.jobs[
    TEST_BACKEND_COVERAGE_JOB_ID
  ].steps.filter((step) => step.name !== "Backend coverage gate");
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.includes(
        `'Backend coverage gate' step running bash scripts/check-coverage.sh`,
      ),
    ),
    `expected missing-gate-step violation, got: ${JSON.stringify(errors)}`,
  );
});

test("backend test and coverage steps reject skipped or ignored checks", () => {
  for (const [jobId, name] of [
    [TEST_BACKEND_JOB_ID, "Run tests"],
    [TEST_BACKEND_COVERAGE_JOB_ID, "Run tests with coverage"],
    [TEST_BACKEND_COVERAGE_JOB_ID, "Backend coverage gate"],
  ]) {
    for (const [key, value] of [
      ["if", "${{ false }}"],
      ["continue-on-error", true],
    ]) {
      const workflow = baseWorkflow();
      workflow.jobs[jobId].steps.find((step) => step.name === name)[key] =
        value;
      assert.deepEqual(checkCiWorkflowGuards(workflow), [
        `jobs.${jobId} ${name} step must not set ${key}`,
      ]);
    }
  }
});

// ---------------------------------------------------------------------------
// Nightly race workflow (ci-nightly-race.yml). Race detection moved here OUT
// of the PR-path test-backend job (.llm/context.md rule 53). The file must
// exist, run -race without coverage, and trigger on a schedule +
// workflow_dispatch.
// ---------------------------------------------------------------------------

const baseNightlyWorkflow = () => ({
  on: {
    schedule: [{ cron: "17 8 * * *" }],
    workflow_dispatch: {},
  },
  jobs: {
    "windows-workspace-recovery": {
      "runs-on": DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
      steps: [
        {
          name: "Exercise full workspace recovery",
          run: "./scripts/test-windows-workspace-recovery.ps1 -Full -FixtureParent $env:GITHUB_WORKSPACE",
        },
      ],
    },
    "test-backend-race": {
      "timeout-minutes": 60,
      "runs-on": "${{ matrix.os }}",
      strategy: { matrix: { os: ["ubuntu-latest", "macos-latest"] } },
      steps: [
        {
          name: "Run race tests",
          run: backendRaceCommand,
        },
      ],
    },
  },
});

test("clean nightly race workflow passes", () => {
  assert.deepEqual(checkCiNightlyRaceWorkflow(baseNightlyWorkflow()), []);
});

test("CLI validates explicit nightly race workflow with the nightly checker", () => {
  const result = spawnSync(
    process.execPath,
    [
      "scripts/check-ci-workflow-guards.mjs",
      "--file=.github/workflows/ci-nightly-race.yml",
    ],
    { cwd: new URL("..", import.meta.url), encoding: "utf8" },
  );
  assert.equal(
    result.status,
    0,
    `expected explicit nightly workflow validation to pass\nstdout:\n${result.stdout}\nstderr:\n${result.stderr}`,
  );
  assert.match(result.stdout, /CI workflow guard policy passed/);
});

test("nightly race workflow must define a schedule", () => {
  const workflow = baseNightlyWorkflow();
  delete workflow.on.schedule;
  const errors = checkCiNightlyRaceWorkflow(workflow);
  assert.ok(
    errors.some((e) => e.includes("on.schedule")),
    `expected schedule violation, got: ${JSON.stringify(errors)}`,
  );
});

test("nightly race workflow must include workflow_dispatch", () => {
  const workflow = baseNightlyWorkflow();
  delete workflow.on.workflow_dispatch;
  const errors = checkCiNightlyRaceWorkflow(workflow);
  assert.ok(
    errors.some((e) => e.includes("workflow_dispatch")),
    `expected workflow_dispatch violation, got: ${JSON.stringify(errors)}`,
  );
});

test("nightly race workflow must define the test-backend-race job", () => {
  const workflow = baseNightlyWorkflow();
  delete workflow.jobs["test-backend-race"];
  const errors = checkCiNightlyRaceWorkflow(workflow);
  assert.ok(
    errors.some((e) => e.includes("test-backend-race")),
    `expected missing-job violation, got: ${JSON.stringify(errors)}`,
  );
});

test("nightly race workflow must declare a numeric timeout", () => {
  const cases = [
    {
      name: "missing timeout",
      mutate: (workflow) => {
        delete workflow.jobs["test-backend-race"]["timeout-minutes"];
      },
    },
    {
      name: "string timeout",
      mutate: (workflow) => {
        workflow.jobs["test-backend-race"]["timeout-minutes"] = "60";
      },
    },
  ];
  for (const { name, mutate } of cases) {
    const workflow = baseNightlyWorkflow();
    mutate(workflow);
    const errors = checkCiNightlyRaceWorkflow(workflow);
    assert.ok(
      errors.some((e) =>
        e.includes("test-backend-race must declare a numeric timeout-minutes"),
      ),
      `${name}: expected timeout violation, got: ${JSON.stringify(errors)}`,
    );
  }
});

test("nightly race workflow must keep the required OS matrix", () => {
  const workflow = baseNightlyWorkflow();
  workflow.jobs["test-backend-race"].strategy.matrix.os = ["ubuntu-latest"];
  const errors = checkCiNightlyRaceWorkflow(workflow);
  assert.ok(
    errors.some((e) =>
      e.includes("strategy.matrix.os must include macos-latest"),
    ),
    `expected missing-macos violation, got: ${JSON.stringify(errors)}`,
  );
});

test("nightly race workflow rejects unsupported OS matrix entries", () => {
  const workflow = baseNightlyWorkflow();
  workflow.jobs["test-backend-race"].strategy.matrix.os = [
    "ubuntu-latest",
    "macos-latest",
    "windows-latest",
  ];
  const errors = checkCiNightlyRaceWorkflow(workflow);
  assert.ok(
    errors.some((e) =>
      e.includes("must not include unsupported OS value(s): windows-latest"),
    ),
    `expected unsupported-windows violation, got: ${JSON.stringify(errors)}`,
  );
});

test("nightly race workflow rejects duplicate OS matrix entries", () => {
  const workflow = baseNightlyWorkflow();
  workflow.jobs["test-backend-race"].strategy.matrix.os = [
    "ubuntu-latest",
    "macos-latest",
    "macos-latest",
  ];
  const errors = checkCiNightlyRaceWorkflow(workflow);
  assert.ok(
    errors.some((e) => e.includes("must not contain duplicate OS values")),
    `expected duplicate-os violation, got: ${JSON.stringify(errors)}`,
  );
});

test("nightly race workflow must run on matrix.os", () => {
  const workflow = baseNightlyWorkflow();
  workflow.jobs["test-backend-race"]["runs-on"] = "ubuntu-latest";
  const errors = checkCiNightlyRaceWorkflow(workflow);
  assert.ok(
    errors.some((e) => e.includes("runs-on must be ${{ matrix.os }}")),
    `expected runs-on-matrix violation, got: ${JSON.stringify(errors)}`,
  );
});

test("nightly race workflow must run the race mode and propagate failures", () => {
  const cases = [
    [{ run: backendCoverageCommand }, "must include step 'Run race tests'"],
    [
      { run: `${backendRaceCommand}\necho 'test complete'` },
      "must run exactly",
    ],
    [{ if: "${{ false }}" }, "step must not set if"],
    [{ "continue-on-error": true }, "step must not set continue-on-error"],
  ];
  for (const [change, message] of cases) {
    const workflow = baseNightlyWorkflow();
    Object.assign(workflow.jobs["test-backend-race"].steps[0], change);
    const errors = checkCiNightlyRaceWorkflow(workflow);
    assert.ok(
      errors.some((e) => e.includes(message)),
      JSON.stringify(errors),
    );
  }
});

test("nightly race workflow must not combine race with coverage", () => {
  const coverageFlags = [
    "-cover",
    "-cover=true",
    "-covermode=atomic",
    "-coverpkg=./...",
    "-coverprofile=c.out",
  ];
  for (const flag of coverageFlags) {
    const workflow = baseNightlyWorkflow();
    workflow.jobs["test-backend-race"].steps[0].run =
      `go test -race -timeout=25m -shuffle=on -count=1 -tags fts5 ${flag} ./...`;
    const errors = checkCiNightlyRaceWorkflow(workflow);
    const flagName = flag.includes("=")
      ? flag.slice(0, flag.indexOf("="))
      : flag;
    assert.ok(
      errors.some((e) => e.includes(`must not pass ${flagName}`)),
      `expected nightly coverage violation for ${flag}, got: ${JSON.stringify(errors)}`,
    );
  }
});

test("Go tool caches belong to the job and exact install pins they restore", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  function verify(job, expectedTools) {
    const cache = job.steps.find((s) => s.uses?.startsWith("actions/cache@"));
    const legacy = job.steps.find((s) =>
      s.uses?.startsWith("actions/cache/restore@"),
    );
    const commands = job.steps.flatMap((step) => (step.run ?? "").split("\n"));
    const installs = commands
      .map((line) =>
        line
          .trim()
          .match(
            /^(?:bash scripts\/(?:ensure-go-lint-tool|install-govulncheck)\.sh|go install) \S+\/([^/@]+)@([^\s]+)$/,
          ),
      )
      .filter(Boolean);
    assert.deepEqual(
      installs.map(([, tool]) => tool),
      expectedTools,
    );
    assert.equal(cache.with["restore-keys"], undefined);
    if (expectedTools.includes("govulncheck")) {
      assert.equal(
        cache.with.key,
        "${{ runner.os }}-go-govulncheck-" + installs[0][2],
      );
      return;
    }
    const prefix =
      "${{ runner.os }}-${{ runner.arch }}-go-${{ steps.go.outputs.go-version }}-";
    assert.equal(
      cache.with.key,
      prefix + installs.map(([, tool, pin]) => tool + "-" + pin).join("-"),
    );
    assert.deepEqual(
      cache.with.path.trim().split("\n"),
      expectedTools.map((tool) => "~/go/bin/" + tool),
    );
    assert.equal(legacy.if, "${{ steps.tools.outputs.cache-hit != 'true' }}");
    assert.deepEqual(legacy.with, {
      path: "~/go/bin",
      key: "${{ runner.os }}-go-lint-tools-staticcheck-v0.8.2-golangci-lint-v2.15.0-goimports-v0.53.0",
    });
  }
  for (const [jobId, tools] of [
    ["staticcheck-backend", ["staticcheck"]],
    ["lint-backend", ["golangci-lint", "goimports"]],
    ["vulncheck-backend", ["govulncheck"]],
  ]) {
    verify(jobs[jobId], tools);
    const drifted = structuredClone(jobs[jobId]);
    drifted.steps.find((s) => s.uses?.startsWith("actions/cache@")).with.key +=
      "0";
    assert.throws(() => verify(drifted, tools), assert.AssertionError);
  }
  const wrongPath = structuredClone(jobs["lint-backend"]);
  wrongPath.steps.find((s) =>
    s.uses?.startsWith("actions/cache/restore@"),
  ).with.path = "~/go/bin/golangci-lint";
  assert.throws(
    () => verify(wrongPath, ["golangci-lint", "goimports"]),
    assert.AssertionError,
  );
});

test("frontend CI runs the shared npm install diagnostics script", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const install = jobs[LINT_FRONTEND_JOB_ID].steps.find(
    (step) => step.name === "Install dependencies",
  );
  assert.equal(install.shell, "bash");
  assert.equal(install.run, "bash scripts/npm-ci-with-diagnostics.sh");
  const report = jobs[LINT_FRONTEND_JOB_ID].steps.find(
    (step) => step.name === "Upload ESLint report",
  );
  assert.equal(report.if, "${{ !cancelled() }}");
  const artifactPaths = report.with.path.trim().split("\n");
  assert.ok(artifactPaths.includes("npm-ci-install.log"));
  assert.ok(artifactPaths.includes("npm-ci-install-diagnostics.json"));
});

for (const [name, npmStatus, teeStatus, summary, expected] of [
  ["successful install", 0, 0, true, 0],
  ["npm failure", 42, 0, true, 42],
  ["log capture failure", 0, 17, true, 17],
  ["npm and log capture failure", 42, 17, true, 17],
  ["local install without a job summary", 0, 0, false, 0],
]) {
  test(`frontend npm install diagnostics record ${name}`, (t) => {
    const cwd = mkdtempSync(join(tmpdir(), "lit-ledger-npm-ci-"));
    t.after(() => rmSync(cwd, { recursive: true, force: true }));
    writeFileSync(
      join(cwd, "npm"),
      '#!/usr/bin/env bash\n[[ "$*" == ci ]] || exit 3\nprintf "npm fixture output\\n"\nexit "$TEST_NPM_EXIT"\n',
      { mode: 0o755 },
    );
    writeFileSync(
      join(cwd, "tee"),
      '#!/usr/bin/env bash\ncat > "$1"\ncat "$1"\nexit "$TEST_TEE_EXIT"\n',
      { mode: 0o755 },
    );
    const env = {
      ...process.env,
      PATH: `${cwd}${delimiter}${process.env.PATH}`,
      TEST_NPM_EXIT: String(npmStatus),
      TEST_TEE_EXIT: String(teeStatus),
    };
    delete env.GITHUB_STEP_SUMMARY;
    const summaryPath = join(cwd, "summary.md");
    if (summary) env.GITHUB_STEP_SUMMARY = summaryPath;
    const script = fileURLToPath(
      new URL("./npm-ci-with-diagnostics.sh", import.meta.url),
    );
    const result = spawnSync("bash", [script], { cwd, env, encoding: "utf8" });
    assert.ifError(result.error);
    assert.equal(result.status, expected, result.stderr || result.stdout);
    assert.equal(
      readFileSync(join(cwd, "npm-ci-install.log"), "utf8"),
      "npm fixture output\n",
    );
    assert.deepEqual(
      JSON.parse(
        readFileSync(join(cwd, "npm-ci-install-diagnostics.json"), "utf8"),
      ),
      {
        npmCiExitCode: npmStatus,
        teeExitCode: teeStatus,
        succeeded: npmStatus === 0,
        logPath: "npm-ci-install.log",
      },
    );
    if (summary) {
      const report = readFileSync(summaryPath, "utf8");
      assert.ok(report.includes(`- npm_ci_exit_code=${npmStatus}\n`));
      assert.ok(report.includes(`- tee_exit_code=${teeStatus}\n`));
      assert.ok(
        report.includes("- diagnostics_file=npm-ci-install-diagnostics.json\n"),
      );
      assert.ok(report.includes("- install_log=npm-ci-install.log\n"));
    }
    if (teeStatus) {
      assert.match(result.stdout, /npm ci diagnostics capture failed/);
    } else if (npmStatus) {
      assert.match(
        result.stdout,
        /npm ci failed \(see npm-ci-install\.log and npm-ci-install-diagnostics\.json\)/,
      );
    }
  });
}

for (const setting of ["npm_config_package_lock_only", "npm_config_global"]) {
  test(`frontend dependency guard reports missing installs with inherited ${setting}`, (t) => {
    const cwd = mkdtempSync(join(tmpdir(), "lit-ledger-peer-deps-"));
    t.after(() => rmSync(cwd, { recursive: true, force: true }));
    const manifest = {
      name: "dependency-guard-fixture",
      version: "1.0.0",
      dependencies: { "required-dependency": "1.0.0" },
    };
    writeFileSync(join(cwd, "package.json"), JSON.stringify(manifest));
    writeFileSync(
      join(cwd, "package-lock.json"),
      JSON.stringify({
        name: manifest.name,
        version: manifest.version,
        lockfileVersion: 3,
        packages: {
          "": manifest,
          "node_modules/required-dependency": { version: "1.0.0" },
        },
      }),
    );
    assertDependencyGuardReportsMissing(cwd, [], {
      npm_config_package_lock_only: "false",
      npm_config_global: "false",
      [setting]: "true",
    });
  });
}

for (const [setting, value, missingDev = false] of [
  ["npm_config_depth", "0"],
  ["npm_config_link", "true"],
  ["npm_config_workspaces", "false"],
  ["NPM_CONFIG_WORKSPACE", "apps/web"],
  ["npm_config_only", "production", true],
  ["npm_config_production", "true", true],
  ["NPM_CONFIG_PRODUCTION", "true", true],
]) {
  test(`frontend dependency guard includes missing mobile dependencies with inherited ${setting}`, (t) => {
    const cwd = mkdtempSync(join(tmpdir(), "lit-ledger-workspace-peer-deps-"));
    t.after(() => rmSync(cwd, { recursive: true, force: true }));
    writeDependencyGuardWorkspaces(
      cwd,
      missingDev ? "mobile-dev" : "transitive",
    );

    assertDependencyGuardReportsMissing(cwd, ["--workspaces"], {
      [setting]: value,
    });
  });
}

test("frontend dependency guard reports workspaces omitted by a project npm configuration", (t) => {
  const cwd = mkdtempSync(join(tmpdir(), "lit-ledger-workspace-peer-deps-"));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  writeDependencyGuardWorkspaces(cwd, "transitive");
  writeFileSync(join(cwd, ".npmrc"), "workspace=apps/web\n");

  assertDependencyGuardReportsMissing(
    cwd,
    ["--workspaces"],
    {},
    "full workspace coverage",
  );
});

test("frontend dependency guard includes missing direct root dependencies", (t) => {
  const cwd = mkdtempSync(join(tmpdir(), "lit-ledger-workspace-peer-deps-"));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  writeDependencyGuardWorkspaces(cwd, "root");

  assertDependencyGuardReportsMissing(cwd, ["--workspaces"], {});
});

test("frontend dependency guard uses compact npm output despite inherited long mode", (t) => {
  const cwd = mkdtempSync(join(tmpdir(), "lit-ledger-workspace-peer-deps-"));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));
  const installed = join(cwd, "node_modules", "fixture-package");
  mkdirSync(installed, { recursive: true });
  writeFileSync(
    join(cwd, "package.json"),
    JSON.stringify({
      name: "fixture-root",
      version: "1.0.0",
      dependencies: { "fixture-package": "1.0.0" },
    }),
  );
  writeFileSync(
    join(installed, "package.json"),
    JSON.stringify({
      name: "fixture-package",
      version: "1.0.0",
      description: "x".repeat(1024 * 1024 + 1),
    }),
  );

  const { result, reportPath } = runDependencyGuard(cwd, ["--workspaces"], {
    npm_config_long: "true",
  });

  assert.ifError(result.error);
  assert.equal(result.status, 0, result.stderr || result.stdout);
  const report = JSON.parse(readFileSync(reportPath, "utf8"));
  assert.deepEqual(report.counts, { missing: 0, invalid: 0, extraneous: 0 });
});

function writeDependencyGuardWorkspaces(cwd, missingDependency) {
  const manifests = {
    ".": {
      name: "workspace-guard-fixture",
      version: "1.0.0",
      workspaces: ["apps/*"],
    },
    "apps/mobile": { name: "fixture-mobile", version: "1.0.0" },
    "apps/web": { name: "fixture-web", version: "1.0.0" },
  };
  const requirement = { "required-dependency": "1.0.0" };
  if (missingDependency === "transitive") {
    manifests["apps/mobile"].dependencies = { "mobile-package": "1.0.0" };
    manifests["node_modules/mobile-package"] = {
      name: "mobile-package",
      version: "1.0.0",
      dependencies: requirement,
    };
  } else if (missingDependency === "mobile-dev") {
    manifests["apps/mobile"].devDependencies = requirement;
  } else {
    manifests["."].dependencies = requirement;
  }
  for (const [directory, manifest] of Object.entries(manifests)) {
    mkdirSync(join(cwd, directory), { recursive: true });
    writeFileSync(
      join(cwd, directory, "package.json"),
      JSON.stringify(manifest),
    );
  }
  mkdirSync(join(cwd, "node_modules"), { recursive: true });
  for (const directory of ["apps/mobile", "apps/web"]) {
    symlinkSync(
      join(cwd, directory),
      join(cwd, "node_modules", manifests[directory].name),
      "junction",
    );
  }
}

function assertDependencyGuardReportsMissing(
  cwd,
  args,
  npmEnv,
  expected = "required-dependency",
) {
  const { result, reportPath } = runDependencyGuard(cwd, args, npmEnv);

  assert.ifError(result.error);
  assert.equal(result.status, 1, result.stderr || result.stdout);
  const report = JSON.parse(readFileSync(reportPath, "utf8"));
  assert.ok(report.counts.missing > 0);
  assert.ok(report.missing.some((item) => item.includes(expected)));
}

function runDependencyGuard(cwd, args, npmEnv) {
  const script = fileURLToPath(
    new URL("../web/scripts/guard-peer-deps.mjs", import.meta.url),
  );
  const reportPath = join(cwd, "diagnostics", "peer-deps-report.json");
  const result = spawnSync(process.execPath, [script, ...args], {
    cwd,
    env: { ...process.env, ...npmEnv, PEER_DEPS_REPORT_PATH: reportPath },
    encoding: "utf8",
  });
  return { result, reportPath };
}

test("Postgres contracts cache their own Go builds against the module inputs", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const setup = jobs["postgres-migrations"].steps.find((step) =>
    step.uses?.startsWith("actions/setup-go@"),
  );
  assert.ok(setup, "Postgres contracts must set up Go");
  assert.equal(String(setup.with.cache ?? true), "true");
  assert.deepEqual(setup.with["cache-dependency-path"].trim().split("\n"), [
    "go.mod",
    "go.sum",
    "cmd/generate-postgres-contract-step/gen.go",
  ]);
});

test("backend coverage reuses its own Go build cache", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const setup = jobs[TEST_BACKEND_COVERAGE_JOB_ID].steps.find((step) =>
    step.uses?.startsWith("actions/setup-go@"),
  );
  assert.ok(setup, "backend coverage must set up Go");
  assert.equal(String(setup.with.cache ?? true), "true");
  assert.deepEqual(setup.with["cache-dependency-path"]?.trim().split("\n"), [
    "go.mod",
    "go.sum",
    "scripts/run-backend-ci-tests.sh",
  ]);
});

test("CI starts independent checks immediately and shares one same-run frontend build", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  for (const job of [
    "lint-backend",
    "staticcheck-backend",
    "vet-backend",
    PLATFORM_SCOPE_JOB_ID,
    "test-backend-coverage",
    "postgres-migrations",
    "frontend-assets",
  ]) {
    assert.ok(jobs[job], job);
    assert.equal(jobs[job].needs, undefined, job);
  }
  // The platform matrices wait only for the selector that sizes them.
  for (const job of ["test-backend", "test-frontend"]) {
    assert.equal(jobs[job].needs, PLATFORM_SCOPE_JOB_ID, job);
  }
  const staticcheckSteps = jobs["staticcheck-backend"].steps;
  const lintSteps = jobs["lint-backend"].steps;
  const checks = [
    ["vet-backend", "Run go vet", "vet"],
    ["lint-backend", "Run golangci-lint", "golangci-lint"],
    [
      "staticcheck-backend",
      "Run staticcheck",
      "staticcheck staticcheck-report.txt",
    ],
  ];
  for (const [job, name, args] of checks) {
    const step = jobs[job].steps.find((item) => item.name === name);
    assert.equal(step.run, `bash scripts/run-backend-ci-check.sh ${args}`);
    assert.equal(step.shell, "bash");
    assert.equal(step.if, undefined);
    assert.equal(step["continue-on-error"], undefined);
  }
  assert.ok(
    staticcheckSteps.some(
      (step) =>
        step.with?.name ===
        "backend-staticcheck-report-attempt-${{ github.run_attempt }}",
    ),
  );
  assert.ok(!lintSteps.some((step) => step.name === "Run staticcheck"));
  assert.ok(
    !staticcheckSteps.some((step) => step.name === "Run golangci-lint"),
  );
  const vetJobs = Object.keys(jobs).filter((job) =>
    jobs[job].steps.some((step) =>
      /^\s*(?:go vet\b|bash scripts\/run-backend-ci-check\.sh vet\b)/m.test(
        step.run ?? "",
      ),
    ),
  );
  assert.deepEqual(vetJobs, ["vet-backend"]);
  const producer = jobs["frontend-assets"].steps.find((step) =>
    step.uses?.startsWith("actions/upload-artifact@"),
  );
  assert.ok(producer?.id);
  assert.equal(
    jobs["frontend-assets"].outputs?.["artifact-id"],
    `\${{ steps.${producer.id}.outputs.artifact-id }}`,
  );
  assert.equal(producer.with.path, "web/dist");
  assert.ok(producer.with["retention-days"] >= 30);
  assert.equal(producer.with["if-no-files-found"], "error");
  for (const consumer of ["build", "test-frontend-e2e"]) {
    assert.equal(jobs[consumer].needs, "frontend-assets");
    const download = jobs[consumer].steps.find(
      (step) => step.uses === "./.github/actions/download-frontend-assets",
    );
    assert.deepEqual(download?.with, {
      "artifact-id": "${{ needs.frontend-assets.outputs.artifact-id }}",
    });
  }
  {
    // The release snapshot also waits for the selector that sizes it.
    assert.deepEqual(jobs["release-snapshot"].needs, [
      "frontend-assets",
      PLATFORM_SCOPE_JOB_ID,
    ]);
    const download = jobs["release-snapshot"].steps.find(
      (step) => step.uses === "./.github/actions/download-frontend-assets",
    );
    assert.deepEqual(download?.with, {
      "artifact-id": "${{ needs.frontend-assets.outputs.artifact-id }}",
    });
  }
  assert.deepEqual(
    new Set(jobs["ci-success"].needs),
    new Set(Object.keys(jobs).filter((job) => job !== "ci-success")),
  );
});

test("CI builds and verifies frontend assets before uploading them", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const steps = jobs["frontend-assets"].steps;
  const build = steps.find(
    (step) => step.run === "bash scripts/build-frontend-assets.sh",
  );
  const upload = steps.find((step) =>
    step.uses?.startsWith("actions/upload-artifact@"),
  );
  assert.ok(build, "frontend CI must use the checkout build command");
  assert.ok(upload);
  assert.equal(build.if, undefined);
  assert.equal(build["continue-on-error"], undefined);
  assert.ok(steps.indexOf(build) < steps.indexOf(upload));
  assert.equal(upload.if, undefined);
});

function runFrontendAssetsBuildFixture(t, { installStatus, bundleExists }) {
  const checkout = mkdtempSync(join(tmpdir(), "frontend-assets-"));
  t.after(() => rmSync(checkout, { recursive: true, force: true }));
  const scripts = join(checkout, "scripts");
  const dist = join(checkout, "web", "dist");
  const bin = join(checkout, "bin");
  mkdirSync(scripts);
  mkdirSync(dist, { recursive: true });
  mkdirSync(bin);
  for (const name of ["build-frontend-assets.sh", "verify-frontend-dist.py"]) {
    copyFileSync(new URL(`./${name}`, import.meta.url), join(scripts, name));
  }
  writeFileSync(
    join(scripts, "report-frontend-compiler.mjs"),
    'console.log("compiler report");\n',
  );
  writeFileSync(
    join(bin, "npm"),
    `#!/usr/bin/env bash
printf 'npm %s\n' "$*"
if [[ $1 == ci ]]; then
  exit "$FIXTURE_INSTALL_STATUS"
fi
`,
    { mode: 0o755 },
  );
  writeFileSync(join(dist, "index.html"), '<script src="/bundle.js"></script>');
  if (bundleExists) writeFileSync(join(dist, "bundle.js"), "// Prior build\n");

  return spawnSync("bash", [join(scripts, "build-frontend-assets.sh")], {
    cwd: bin,
    env: {
      ...process.env,
      PATH: [bin, process.env.PATH].join(delimiter),
      FIXTURE_INSTALL_STATUS: String(installStatus),
    },
    encoding: "utf8",
  });
}

test("the frontend build command rejects a missing referenced asset", (t) => {
  const result = runFrontendAssetsBuildFixture(t, {
    installStatus: 0,
    bundleExists: false,
  });
  assert.equal(result.status, 1, result.error ?? result.stderr);
  assert.match(result.stderr, /Missing or empty frontend asset.*bundle\.js/);
});

test("the frontend build command stops after an install failure even with an existing artifact", (t) => {
  const result = runFrontendAssetsBuildFixture(t, {
    installStatus: 17,
    bundleExists: true,
  });
  assert.equal(result.status, 17, result.error ?? result.stderr);
  assert.equal(result.stdout.trim(), "npm ci");
});

test("release snapshots reuse Go objects across input hash changes", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const steps = jobs["release-snapshot"].steps;
  const setup = steps.find((step) =>
    step.uses?.startsWith("actions/setup-go@"),
  );
  const cache = steps.find((step) => step.uses?.startsWith("actions/cache@"));
  const build = steps.find((step) =>
    step.uses?.startsWith("goreleaser/goreleaser-action@"),
  );
  const prefix = `release-build-v1-\${{ runner.os }}-\${{ runner.arch }}-\${{ steps.${setup.id}.outputs.go-version }}-`;
  assert.equal(
    cache.with.key,
    prefix + "${{ hashFiles('go.mod', 'go.sum', '.goreleaser.yml') }}",
  );
  assert.equal(cache.with["restore-keys"]?.trim(), prefix);
  assert.equal(cache.with.path, "${{ runner.temp }}/lit-ledger-release-build");
  assert.equal(build.env.GOCACHE, cache.with.path);
  assert.ok(steps.indexOf(cache) < steps.indexOf(build));
});

test("CI runs the checkout's PostgreSQL service contracts with the mapped port", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const step = jobs["postgres-migrations"].steps.find(
    (item) => item.name === "Run Postgres service contracts",
  );
  assert.equal(step.run, "bash scripts/run-postgres-service-contracts.sh");
  assert.equal(step.shell, "bash");
  assert.equal(step.if, undefined);
  assert.equal(step["continue-on-error"], undefined);
  assert.match(
    step.env.LIT_LEDGER_TEST_POSTGRES_DSN,
    /@localhost:\$\{\{ job\.services\.postgres\.ports\['5432'\] \}\}\/lit_ledger_test\?sslmode=disable$/,
  );
});

test("PostgreSQL service contracts reject a blank DSN", () => {
  for (const dsn of ["", " \t"]) {
    const result = spawnSync(
      "bash",
      [
        fileURLToPath(
          new URL("./run-postgres-service-contracts.sh", import.meta.url),
        ),
      ],
      {
        env: { ...process.env, LIT_LEDGER_TEST_POSTGRES_DSN: dsn },
        encoding: "utf8",
      },
    );
    assert.equal(result.status, 1, result.error ?? result.stderr);
    assert.match(result.stderr, /Set LIT_LEDGER_TEST_POSTGRES_DSN/);
  }
});

test("CI runs the checkout's supervisor Compose integration check", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const step = jobs["supervisor-integration"].steps.find(
    (item) => item.name === "Run supervisor compose integration test",
  );
  assert.equal(step.run, "bash scripts/run-supervisor-compose-ci.sh");
  assert.equal(step.env?.RUN_DOCKER_INTEGRATION, "1");
  assert.equal(step.if, undefined);
  assert.equal(step["continue-on-error"], undefined);
});

test("supervisor Compose check requires opt-in and a reachable Docker daemon", (t) => {
  const fixture = mkdtempSync(join(tmpdir(), "supervisor-ci-"));
  t.after(() => rmSync(fixture, { recursive: true, force: true }));
  const checkout = join(fixture, "checkout");
  const alternate = join(fixture, "alternate");
  const bin = join(fixture, "bin");
  mkdirSync(bin);
  for (const root of [checkout, alternate]) {
    mkdirSync(join(root, "scripts"), { recursive: true });
  }
  copyFileSync(
    fileURLToPath(new URL("./run-supervisor-compose-ci.sh", import.meta.url)),
    join(checkout, "scripts", "run-supervisor-compose-ci.sh"),
  );
  writeFileSync(
    join(bin, "docker"),
    '#!/usr/bin/env bash\n[[ -f scripts/run-supervisor-compose-ci.sh ]] || exit 5\ncase "$1" in\n  compose) echo compose ;;\n  info) echo daemon; exit "$DAEMON_STATUS" ;;\n  *) exit 5 ;;\nesac\n',
    { mode: 0o755 },
  );
  writeFileSync(
    join(bin, "go"),
    '#!/usr/bin/env bash\nprintf "integration=%s %s\\n" "$RUN_DOCKER_INTEGRATION" "$*"\n',
    { mode: 0o755 },
  );

  for (const { optIn, daemonStatus, expectedStatus } of [
    { optIn: undefined, daemonStatus: 0, expectedStatus: 1 },
    { optIn: "true", daemonStatus: 0, expectedStatus: 1 },
    { optIn: "1", daemonStatus: 1, expectedStatus: 1 },
    { optIn: "1", daemonStatus: 0, expectedStatus: 0 },
  ]) {
    const env = {
      ...process.env,
      PATH: [bin, process.env.PATH].join(delimiter),
      CDPATH: "../alternate",
      DAEMON_STATUS: String(daemonStatus),
    };
    delete env.RUN_DOCKER_INTEGRATION;
    if (optIn !== undefined) env.RUN_DOCKER_INTEGRATION = optIn;
    const result = spawnSync("bash", ["scripts/run-supervisor-compose-ci.sh"], {
      cwd: checkout,
      env,
      encoding: "utf8",
    });
    assert.equal(result.status, expectedStatus, result.error ?? result.stderr);
    if (optIn !== "1") {
      assert.equal(result.stdout, "");
      assert.match(
        result.stderr,
        /RUN_DOCKER_INTEGRATION=1.*disposable Docker host and checkout/,
      );
      continue;
    }
    assert.match(result.stdout, /^compose\ndaemon\n/);
    if (daemonStatus === 0) {
      assert.match(
        result.stdout,
        /^integration=1 test -tags=docker_integration -timeout=10m -count=1 -run=\^TestSupervisorComposeSocket \.\/internal\/supervisor\/\.\.\.$/m,
      );
    } else {
      assert.doesNotMatch(result.stdout, /^integration=/m);
    }
  }
});

test("required CI uploads keep artifacts from earlier attempts", () => {
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  for (const [job, config] of Object.entries(jobs)) {
    for (const upload of config.steps.filter((step) =>
      step.uses?.startsWith("actions/upload-artifact@"),
    )) {
      assert.match(
        upload.with.name,
        /-attempt-\$\{\{ github\.run_attempt \}\}$/,
        job,
      );
      assert.notEqual(String(upload.with.overwrite), "true", job);
    }
  }
});

test("frontend and Windows downloads verify the artifacts they consume", () => {
  const windowsArtifactName =
    "lit-ledger-windows-arm64-release-attempt-${{ github.run_attempt }}";
  const frontend = parse(
    readFileSync(
      new URL(
        "../.github/actions/download-frontend-assets/action.yml",
        import.meta.url,
      ),
      "utf8",
    ),
  );
  const { jobs } = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  // The frontend download verifies the artifact id it consumes.
  {
    const steps = frontend.runs.steps;
    const id = "${{ inputs.artifact-id }}";
    const path = "web/dist";
    const downloadIndex = steps.findIndex((step) =>
      step.uses?.startsWith("actions/download-artifact@"),
    );
    assert.ok(downloadIndex > 0);
    const verify = steps[downloadIndex - 1];
    assert.equal(verify.uses, "./.github/actions/require-single-artifact-id");
    assert.deepEqual(verify.with, { "artifact-id": id });
    assert.equal(verify.if, undefined);
    assert.equal(verify["continue-on-error"], undefined);
    assert.equal(steps[downloadIndex].if, undefined);
    assert.deepEqual(steps[downloadIndex].with, { "artifact-ids": id, path });
  }
  // The Windows smoke verifies and downloads by the snapshot's artifact id:
  // the id (unlike a run-attempt-suffixed name) survives smoke-only reruns.
  {
    const steps = jobs["smoke-windows-arm64"].steps;
    const id = "${{ needs.release-snapshot.outputs.windows-artifact-id }}";
    const verify = steps.find(
      (step) => step.uses === "./.github/actions/require-single-artifact-id",
    );
    assert.ok(verify, "smoke must verify the snapshot handed over one id");
    assert.deepEqual(verify.with, { "artifact-id": id });
    const download = steps.find((step) =>
      step.uses?.startsWith("actions/download-artifact@"),
    );
    assert.ok(download, "smoke must download the archive");
    assert.deepEqual(download.with, {
      "artifact-ids": id,
      path: "release-snapshot",
    });
    assert.equal(download.if, "${{ matrix.smokeOs == 'windows-11-arm' }}");
  }
  {
    // The upload side keeps the per-attempt name so snapshot reruns never
    // collide with the previous attempt's archive.
    const upload = jobs["release-snapshot"].steps.find((step) =>
      step.uses?.startsWith("actions/upload-artifact@"),
    );
    assert.equal(upload.with.name, windowsArtifactName);
    assert.equal(upload.with["if-no-files-found"], "error");
  }
});

test("artifact ID validation rejects lists, whitespace, and invalid IDs", () => {
  const actionFile = new URL(
    "../.github/actions/require-single-artifact-id/action.yml",
    import.meta.url,
  );
  const { inputs, runs } = parse(readFileSync(actionFile, "utf8"));
  assert.equal(inputs["artifact-id"].required, true);
  assert.equal(runs.using, "node24");
  const entrypoint = fileURLToPath(new URL(runs.main, actionFile));
  for (const [id, status] of [
    ["31", 0],
    ["9007199254740991", 0],
    ["", 1],
    ["0", 1],
    ["031", 1],
    ["-31", 1],
    ["31,32", 1],
    ["31invalid", 1],
    ["31\n", 1],
    ["31\r\n", 1],
    [" 31", 1],
    ["9007199254740993", 1],
  ]) {
    const result = spawnSync(process.execPath, [entrypoint], {
      env: { ...process.env, "INPUT_ARTIFACT-ID": id },
      encoding: "utf8",
    });
    assert.equal(result.status, status, JSON.stringify(id));
    if (status !== 0) {
      assert.match(result.stderr, /Expected one positive artifact ID/);
    }
  }
});

test("Windows PR recovery runs its fixture and PowerShell suite independently", () => {
  const jobs = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  ).jobs;
  const job = jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID];
  assert.equal(job.needs, PLATFORM_SCOPE_JOB_ID);
  assert.equal(job.if, undefined);
  const commands = job.steps.filter((step) => step.run).map((step) => step.run);
  assert.deepEqual(commands, [
    'echo "dev-script lane runner=${{ matrix.os }}"',
    "./scripts/test-windows-workspace-recovery.ps1",
    "./scripts/dev.ps1.test.ps1",
  ]);
  const setup = job.steps.find((step) =>
    step.uses?.startsWith("actions/setup-node@"),
  );
  assert.equal(setup.with["package-manager-cache"], false);
  assert.equal(setup.with.cache, undefined);
});

test("nightly full Windows recovery cannot skip or ignore failures", () => {
  const yaml = readFileSync(
    new URL("../.github/workflows/ci-nightly-race.yml", import.meta.url),
    "utf8",
  );
  for (const mutate of [
    (workflow) => {
      delete workflow.jobs["windows-workspace-recovery"];
    },
    (workflow) => {
      workflow.on.pull_request = {};
    },
    (workflow) => {
      workflow.on.schedule = [{ cron: "0 0 1 1 *" }];
    },
    (workflow) => {
      workflow.jobs["windows-workspace-recovery"]["runs-on"] = "windows-latest";
    },
    (workflow) => {
      workflow.jobs["windows-workspace-recovery"].needs = "test-backend-race";
    },
    (workflow) => {
      workflow.jobs["windows-workspace-recovery"].if = "${{ false }}";
    },
    (workflow) => {
      workflow.jobs["windows-workspace-recovery"]["continue-on-error"] = true;
    },
    (workflow) => {
      workflow.jobs["windows-workspace-recovery"].steps.at(-1).if =
        "${{ false }}";
    },
    (workflow) => {
      workflow.jobs["windows-workspace-recovery"].steps.at(-1)[
        "continue-on-error"
      ] = true;
    },
    (workflow) => {
      workflow.jobs["windows-workspace-recovery"].steps.at(-1).run =
        "./scripts/test-windows-workspace-recovery.ps1";
    },
  ]) {
    const workflow = parse(yaml);
    mutate(workflow);
    assert.ok(checkCiNightlyRaceWorkflow(workflow).length, mutate.toString());
  }
});

test("nightly Windows recovery uses the hosted checkout workspace", () => {
  const workflow = parse(
    readFileSync(
      new URL("../.github/workflows/ci-nightly-race.yml", import.meta.url),
      "utf8",
    ),
  );
  const step = workflow.jobs["windows-workspace-recovery"].steps.find(
    ({ name }) => name === "Exercise full workspace recovery",
  );
  assert.ok(step);
  assert.equal(
    step.run,
    "./scripts/test-windows-workspace-recovery.ps1 -Full -FixtureParent $env:GITHUB_WORKSPACE",
  );
  assert.deepEqual(checkCiNightlyRaceWorkflow(workflow), []);

  step.run = "./scripts/test-windows-workspace-recovery.ps1 -Full";
  assert.deepEqual(checkCiNightlyRaceWorkflow(workflow), [
    "jobs.windows-workspace-recovery must include step 'Exercise full workspace recovery'",
  ]);
});

test("Go matrix dispatch rejects a fixed package shard", () => {
  const workflow = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  );
  const run = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  run.run = run.run.replaceAll("${{ matrix.shard }}", "1/2");
  assert.ok(
    checkCiWorkflowGuards(workflow).some((error) =>
      error.endsWith(backendShardCommand),
    ),
  );
});

test("backend analysis commands share the package inventory and preserve failures and reports", (t) => {
  const repo = fileURLToPath(new URL("../", import.meta.url));
  const dir = mkdtempSync(join(tmpdir(), "lit-ledger backend analysis "));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const report = join(dir, "staticcheck report.txt");
  const inventory = spawnSync("bash", ["scripts/list-backend-packages.sh"], {
    cwd: repo,
    encoding: "utf8",
  });
  assert.equal(inventory.status, 0, inventory.stderr);
  const packages = inventory.stdout.trim().split(/\r?\n/);
  for (const program of ["go", "golangci-lint", "staticcheck"]) {
    writeFileSync(
      join(dir, program),
      `#!/usr/bin/env bash
printf "%s\\n" "$@" > "$BACKEND_FIXTURE_ARGS"
if [[ -n "$BACKEND_FIXTURE_DIAGNOSTICS" ]]; then
  printf "%s\\n" "$BACKEND_FIXTURE_DIAGNOSTICS" >&2
fi
exit "$BACKEND_FIXTURE_STATUS"
`,
      { mode: 0o755 },
    );
  }

  const diagnostics = Array.from(
    { length: 82 },
    (_, index) => `finding ${index + 1}`,
  );
  const cases = [
    { tool: "vet", args: ["vet", "-tags", "fts5"], status: 0 },
    { tool: "golangci-lint", args: ["run", "--timeout=5m"], status: 12 },
    { tool: "staticcheck", args: ["-tags", "fts5"], status: 17 },
    { tool: "staticcheck", args: ["-tags", "fts5"], status: 0, report },
    { tool: "staticcheck", args: ["-tags", "fts5"], status: 17, report },
    {
      tool: "staticcheck",
      args: ["-tags", "fts5"],
      status: 17,
      report,
      diagnostics,
    },
    {
      tool: "staticcheck",
      args: ["-tags", "fts5"],
      status: 17,
      report: join(dir, "missing", "unwritable report.txt"),
      teeFailure: true,
    },
  ];
  for (const [
    index,
    {
      tool,
      args,
      status,
      report: reportPath,
      teeFailure,
      diagnostics: findings,
    },
  ] of cases.entries()) {
    const argsLog = join(dir, `arguments-${index}`);
    const summary = join(dir, `summary-${index}.md`);
    const result = spawnSync(
      "bash",
      [
        "scripts/run-backend-ci-check.sh",
        tool,
        ...(reportPath ? [reportPath] : []),
      ],
      {
        cwd: repo,
        encoding: "utf8",
        env: {
          ...process.env,
          PATH: [dir, process.env.PATH].join(delimiter),
          BACKEND_FIXTURE_ARGS: argsLog,
          BACKEND_FIXTURE_STATUS: String(status),
          BACKEND_FIXTURE_DIAGNOSTICS: findings?.join("\n") ?? "",
          GITHUB_STEP_SUMMARY: summary,
        },
      },
    );
    assert.equal(result.status, teeFailure ? 1 : status, result.stderr);
    assert.deepEqual(readFileSync(argsLog, "utf8").trim().split(/\r?\n/), [
      ...args,
      ...packages,
    ]);
    if (teeFailure) {
      assert.match(
        result.stderr,
        /diagnostics capture failed \(tee exit code 1\)/,
      );
      assert.equal(existsSync(reportPath), false);
      assert.equal(existsSync(summary), false);
    } else if (reportPath) {
      const reportText = readFileSync(reportPath, "utf8");
      const summaryText = readFileSync(summary, "utf8");
      assert.ok(summaryText.includes(`- exit_code=${status}\n`));
      if (findings) {
        assert.equal(reportText, `${findings.join("\n")}\n`);
        const summaryBlock = [
          "```text",
          ...findings.slice(-80),
          "```",
          "",
        ].join("\n");
        assert.ok(summaryText.includes(summaryBlock));
      } else {
        assert.match(
          reportText,
          status === 0
            ? /passed with no findings/
            : /failed without diagnostic output/,
        );
      }
    } else {
      assert.equal(existsSync(summary), false);
    }
  }
});

test("backend CI script runs shard, coverage, and nightly race tests with the expected flags", (t) => {
  const repo = fileURLToPath(new URL("../", import.meta.url));
  const dir = mkdtempSync(join(tmpdir(), "lit-ledger backend CI "));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const argsLog = join(dir, "go-arguments");
  writeFileSync(
    join(dir, "go"),
    `#!/usr/bin/env bash
set -euo pipefail
if [[ "$1" == env ]]; then
    printf 'windows\\narm64\\n%s\\n' "$CGO_ENABLED"
    exit 0
fi
printf '%s\\n' "$@" >> "$BACKEND_FIXTURE_ARGS"
if [[ "$2" == -json ]]; then
    printf '%s\\n' '{"Action":"output","Output":"diagnostic output\\n"}'
    printf '%s\\n' '{"Action":"pass","Package":"fixture","Elapsed":1.25}'
    printf '%s\\n' '{"Action":"pass","Package":"fixture","Test":"TestCase"}'
    printf '%s\\n' '{"Action":"skip","Package":"fixture/skip","Elapsed":0}'
    printf '%s\\n' '{"Action":"pass","Package":"fixture","Test":"TestSkippedSibling/Nested","Elapsed":50}'
    printf '%s\\n' '{"Action":"skip","Package":"fixture","Test":"TestSkipped","Elapsed":40}'
    printf '%s\\n' '{"Action":"pass","Package":"fixture/other","Test":"TestSlow","Elapsed":20}'
    printf '%s\\n' '{"Action":"pass","Package":"fixture","Test":"TestSlow","Elapsed":20}'
    for speed in 1 2 3 4 5 6 7 8 9; do
        printf '{"Action":"pass","Package":"fixture","Test":"Test%s","Elapsed":%s}\\n' "$speed" "$speed"
    done
    if [[ "$BACKEND_FIXTURE_BAD_JSON" == 1 ]]; then
        printf '%s\\n' 'malformed JSON'
    fi
elif [[ "$7" == -coverprofile=* ]]; then
    printf 'mode: set\\n' > "\${7#-coverprofile=}"
fi
exit "$BACKEND_FIXTURE_STATUS"
`,
    { mode: 0o755 },
  );
  const hasJq =
    spawnSync("bash", ["-c", "command -v jq"], { cwd: repo }).status === 0;
  if (!hasJq) {
    t.diagnostic(
      "jq is unavailable. The shim covers launcher behavior without verifying timing rankings.",
    );
    writeFileSync(
      join(dir, "jq"),
      String.raw`#!/usr/bin/env bash
set -euo pipefail
case "$1" in
    -rc) printf '%s\n' '{"Package":"fixture","Action":"pass","Elapsed":1.25}' '{"Package":"fixture/skip","Action":"skip","Elapsed":0}' ;;
    -nrc) : ;;
    -jr) printf '%s\n' 'diagnostic output' ;;
    *) exit 1 ;;
esac
while IFS= read -r event; do
    if [[ "$event" == 'malformed JSON' ]]; then
        printf '%s\n' 'fixture jq parse error' >&2
        exit 4
    fi
done < "$3"
`,
      { mode: 0o755 },
    );
  }
  const cleanupShimDir = join(dir, "cleanup-failure");
  mkdirSync(cleanupShimDir);
  writeFileSync(
    join(cleanupShimDir, "rm"),
    "#!/usr/bin/env bash\nprintf '%s\\n' 'fixture cleanup error' >&2\nexit 5\n",
    { mode: 0o755 },
  );
  const cases = [
    { mode: "shard", arg: "1/2", status: 0, runnerTemp: dir },
    { mode: "shard", arg: "2/2", status: 17 },
    { mode: "shard", arg: "2/2", status: 17, badJson: true },
    { mode: "shard", arg: "1/2", status: 17, cleanupFails: true },
    { mode: "coverage", arg: join(dir, "profile.out"), status: 0 },
    { mode: "race", status: 0 },
    { mode: "race", status: 17 },
  ];
  for (const {
    mode,
    arg,
    status,
    runnerTemp,
    badJson,
    cleanupFails,
  } of cases) {
    writeFileSync(argsLog, "");
    const env = {
      ...process.env,
      PATH: [
        ...(cleanupFails ? [cleanupShimDir] : []),
        dir,
        process.env.PATH,
      ].join(delimiter),
      BACKEND_FIXTURE_ARGS: argsLog,
      BACKEND_FIXTURE_BAD_JSON: badJson ? "1" : "0",
      BACKEND_FIXTURE_STATUS: String(status),
      BACKEND_TEST_MATRIX_OS: "windows-latest",
      RUNNER_TEMP: runnerTemp ?? "",
      TMPDIR: dir,
    };
    const result = spawnSync(
      "bash",
      ["scripts/run-backend-ci-tests.sh", mode, ...(arg ? [arg] : [])],
      { cwd: repo, env, encoding: "utf8" },
    );
    assert.equal(result.status, status, result.stderr);
    assert.match(
      result.stdout,
      mode === "race" ? /windows\r?\narm64\r?\n1/ : /windows\r?\narm64\r?\n0/,
    );
    const inventory = spawnSync(
      "bash",
      ["scripts/list-backend-packages.sh", mode === "shard" ? arg : "1/1"],
      { cwd: repo, encoding: "utf8" },
    );
    assert.equal(inventory.status, 0, inventory.stderr);
    const packages = inventory.stdout.trim().split(/\r?\n/);
    assert.deepEqual(readFileSync(argsLog, "utf8").trim().split(/\r?\n/), [
      "test",
      ...(mode === "shard" ? ["-json", "-timeout=10m"] : []),
      ...(mode === "coverage" ? ["-timeout=20m"] : []),
      ...(mode === "race" ? ["-race", "-timeout=50m"] : []),
      "-shuffle=on",
      "-count=1",
      "-tags",
      "fts5",
      ...(mode === "coverage" ? [`-coverprofile=${arg}`] : []),
      ...packages,
    ]);
    if (mode === "coverage") {
      assert.match(readFileSync(arg, "utf8"), /^mode: set/);
    } else if (mode === "race") {
      assert.match(result.stdout, /Nightly race diagnostics:.*race=enabled/);
    } else if (status === 0) {
      assert.match(
        result.stdout,
        /\{"Package":"fixture","Action":"pass","Elapsed":1.25\}/,
      );
      assert.match(
        result.stdout,
        /\{"Package":"fixture\/skip","Action":"skip","Elapsed":0\}/,
      );
      assert.doesNotMatch(result.stdout, /diagnostic output|TestCase/);
      assert.match(result.stdout, /Slowest passing top-level tests/);
      if (hasJq) {
        const slowTests = result.stdout
          .split(/\r?\n/)
          .filter((line) => line.startsWith("{") && line.includes('"Test":'))
          .map((line) => JSON.parse(line));
        assert.deepEqual(slowTests, [
          { Package: "fixture", Test: "TestSlow", Elapsed: 20 },
          { Package: "fixture/other", Test: "TestSlow", Elapsed: 20 },
          ...[9, 8, 7, 6, 5, 4, 3, 2].map((speed) => ({
            Package: "fixture",
            Test: `Test${speed}`,
            Elapsed: speed,
          })),
        ]);
      }
    } else {
      assert.match(result.stdout, /diagnostic output/);
      assert.doesNotMatch(result.stdout, /Slowest passing top-level tests/);
    }
    if (badJson) assert.match(result.stderr, /parse error/i);
    if (cleanupFails) assert.match(result.stderr, /fixture cleanup error/);
    const eventFiles = readdirSync(dir).filter((name) =>
      name.startsWith("lit-ledger-go-test-events."),
    );
    assert.equal(eventFiles.length, cleanupFails ? 1 : 0);
    for (const name of eventFiles) rmSync(join(dir, name));
  }
});
