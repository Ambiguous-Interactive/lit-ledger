#!/usr/bin/env node
import test from "node:test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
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
  FORBIDDEN_PULL_REQUEST_TYPE,
  GATE_ACTION_REF,
  GATE_JOB_ID,
  GATE_JOBS_INPUT,
  LINT_FRONTEND_JOB_ID,
  LIVE_REQUIRED_CHECK_JOB_ID,
  PLAN_DOC_CONSISTENCY_JOB_ID,
  TEST_BACKEND_COVERAGE_JOB_ID,
  TEST_BACKEND_JOB_ID,
  TEST_FRONTEND_E2E_DIAGNOSTICS_ACTION_REF,
  TEST_FRONTEND_E2E_JOB_ID,
  TEST_FRONTEND_JOB_ID,
  checkCiNightlyRaceWorkflow,
  checkCiWorkflowGuards,
  jobRequiresDiagnosticsGuard,
} from "./check-ci-workflow-guards.mjs";

// The fixture models cancellable diagnostics and an unconditional gate.
// Ruleset drift runs in its own workflow.
const shardSelector =
  'if ! backend_packages_raw="$(bash scripts/list-backend-packages.sh "${{ matrix.shard }}")"; then\n  exit 1\nfi';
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
    "test-backend": {
      "timeout-minutes": 60,
      if: EXPECTED_DIAGNOSTICS_GUARD,
      needs: ["lint-workflows"],
      "runs-on": "${{ matrix.os }}",
      strategy: {
        matrix: {
          include: [
            { os: "ubuntu-latest", shard: "1/1" },
            { os: "macos-latest", shard: "1/1" },
            { os: "windows-latest", shard: "1/2" },
            { os: "windows-latest", shard: "2/2" },
          ],
        },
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
          run: [
            shardSelector,
            "go test -timeout=10m -shuffle=on -count=1 -tags fts5 ./...",
          ].join("\n"),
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
          run: "go test -timeout=20m -shuffle=on -count=1 -tags fts5 -coverprofile=coverage-ubuntu-latest.out ./...",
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
    "test-frontend": {
      "timeout-minutes": 30,
      if: EXPECTED_DIAGNOSTICS_GUARD,
      needs: "lint-frontend",
      "runs-on": "${{ matrix.os }}",
      strategy: {
        matrix: {
          include: [
            { os: "ubuntu-latest", shard: "1/1" },
            { os: "macos-latest", shard: "1/1" },
            { os: "windows-latest", shard: "1/2" },
            { os: "windows-latest", shard: "2/2" },
          ],
        },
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
            name: "frontend-e2e-diagnostics",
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
      ],
    },
    [DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID]: {
      "timeout-minutes": 10,
      "runs-on": DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER,
      steps: [
        { name: "Setup Node.js", uses: "actions/setup-node@v7" },
        {
          name: "Exercise workspace recovery fixture",
          run: "./scripts/test-windows-workspace-recovery.ps1",
        },
        {
          name: "Run dev.ps1 PowerShell tests",
          run: "./scripts/dev.ps1.test.ps1",
        },
      ],
    },
    "ci-success": {
      "timeout-minutes": 10,
      if: EXPECTED_ALWAYS_GUARD,
      needs: [
        "lint-workflows",
        "test-backend",
        "test-backend-coverage",
        "lint-frontend",
        PLAN_DOC_CONSISTENCY_JOB_ID,
        "test-frontend",
        "test-frontend-e2e",
        "frontend-assets",
        "dev-script-reliability",
        API_CONTRACTS_JOB_ID,
        DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID,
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

test("every platform shard and reliability group must run exactly once", () => {
  for (const jobId of [
    "test-backend",
    "test-frontend",
    "dev-script-reliability",
  ]) {
    const workflow = baseWorkflow();
    const matrix = workflow.jobs[jobId].strategy.matrix;
    const axis = matrix.include ?? matrix.group;
    axis[axis.length - 1] = axis[0];
    assert.ok(
      checkCiWorkflowGuards(workflow).some(
        (error) => error.includes(jobId) && error.includes("inventory"),
      ),
      jobId,
    );
  }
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
  const cases = [
    {
      name: "wrong runner",
      mutate: (workflow) => {
        workflow.jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID]["runs-on"] =
          "windows-latest";
      },
      want: [
        `jobs.${DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID} must run on ${DEV_SCRIPT_RELIABILITY_WINDOWS_RUNNER}`,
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
  const command =
    "EXPO_OFFLINE=1 npm exec --offline --workspace @lit-ledger/mobile -- expo install --check";
  const install = steps.findIndex((step) => step.run === "npm ci");
  const check = steps.findIndex((step) => step.run === command);
  const typecheck = steps.findIndex(
    (step) => step.run === "npm run typecheck:mobile",
  );
  assert.ok(install >= 0 && check > install && typecheck > check);
  assert.equal(steps[check].if, undefined);
  assert.equal(steps[check]["continue-on-error"], undefined);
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

// ---------------------------------------------------------------------------
// Race / coverage cadence policy (.llm/context.md rule 53).
// The PR/push/merge_group `test-backend` job MUST NOT pass -race or
// -coverprofile (their combined 10x + atomic-mode tax drove Ubuntu wall time
// to ~25m on baseline run 26410873805). Race detection moved to
// ci-nightly-race.yml; coverage moved to a sibling test-backend-coverage job
// (ubuntu-only, no -race). Comments and diagnostic echos may legitimately
// mention these flags; only the actual `go test` invocation is policy-bearing.
// ---------------------------------------------------------------------------

test("test-backend may carry the race/coverage policy comments and diagnostic echos", () => {
  const workflow = baseWorkflow();
  workflow.jobs[TEST_BACKEND_JOB_ID].steps.push({
    name: "Run tests",
    run: [
      shardSelector,
      "# PR/push/merge_group cadence intentionally runs WITHOUT -race and",
      "# WITHOUT -coverprofile (atomic mode); both moved off the hot path.",
      'echo "Backend test diagnostics: race=disabled CGO_ENABLED=0 shuffle=on count=1"',
      "go test -timeout=10m -shuffle=on -count=1 -tags fts5 ./...",
    ].join("\n"),
  });
  // Replace the original Run tests step to avoid duplicate-name churn.
  const steps = workflow.jobs[TEST_BACKEND_JOB_ID].steps;
  workflow.jobs[TEST_BACKEND_JOB_ID].steps = steps.filter(
    (step, idx) =>
      idx === 0 || step.name !== "Run tests" || idx === steps.length - 1,
  );
  assert.deepEqual(checkCiWorkflowGuards(workflow), []);
});

test("test-backend Run tests step must not pass -race to go test", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  runStep.run =
    "go test -race -timeout=10m -shuffle=on -count=1 -tags fts5 ./...";
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -race`,
      ),
    ),
    `expected -race violation, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend Run tests step must not pass -coverprofile to go test", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  runStep.run =
    "go test -timeout=10m -shuffle=on -count=1 -tags fts5 -coverprofile=c.out ./...";
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -coverprofile`,
      ),
    ),
    `expected -coverprofile violation, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend must include a 'Run tests' step", () => {
  const workflow = baseWorkflow();
  workflow.jobs[TEST_BACKEND_JOB_ID].steps = workflow.jobs[
    TEST_BACKEND_JOB_ID
  ].steps.filter((step) => step.name !== "Run tests");
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.includes(
      `jobs.${TEST_BACKEND_JOB_ID} must include a 'Run tests' step`,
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

test("test-backend-coverage Run tests with coverage step must pass -coverprofile", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_COVERAGE_JOB_ID].steps.find(
    (step) => step.name === "Run tests with coverage",
  );
  runStep.run = "go test -timeout=20m -shuffle=on -count=1 -tags fts5 ./...";
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.includes(`'Run tests with coverage' step must pass -coverprofile`),
    ),
    `expected missing-coverprofile violation, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend-coverage Run tests with coverage step must not pass -race", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_COVERAGE_JOB_ID].steps.find(
    (step) => step.name === "Run tests with coverage",
  );
  runStep.run =
    "go test -race -timeout=20m -shuffle=on -count=1 -tags fts5 -coverprofile=c.out ./...";
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) => e.includes(`step must not pass -race`)),
    `expected -race violation on coverage job, got: ${JSON.stringify(errors)}`,
  );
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
        `'Backend coverage gate' step that runs scripts/check-coverage.sh`,
      ),
    ),
    `expected missing-gate-step violation, got: ${JSON.stringify(errors)}`,
  );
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
          run: "go test -race -timeout=25m -shuffle=on -count=1 -tags fts5 ./...",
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

test("nightly race workflow must run go test with -race", () => {
  const workflow = baseNightlyWorkflow();
  workflow.jobs["test-backend-race"].steps[0].run =
    "go test -timeout=25m -shuffle=on -count=1 -tags fts5 ./...";
  const errors = checkCiNightlyRaceWorkflow(workflow);
  assert.ok(
    errors.some((e) => e.includes("must run `go test -race`")),
    `expected missing-race violation, got: ${JSON.stringify(errors)}`,
  );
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

// Regression guards (adversarial review of session 074). Bypass classes that
// were previously possible but are now closed; these tests pin them shut.

test("test-backend forbids quoted -race in the go test invocation", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  // Shell treats "-race", '-race' and -race identically as a positional arg
  // for `go test`, so the guard must too.
  runStep.run =
    'go test "-race" -timeout=10m -shuffle=on -count=1 -tags fts5 ./...';
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -race`,
      ),
    ),
    `expected -race violation for quoted flag, got: ${JSON.stringify(errors)}`,
  );

  runStep.run =
    "go test '-race' -timeout=10m -shuffle=on -count=1 -tags fts5 ./...";
  const errors2 = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors2.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -race`,
      ),
    ),
    `expected -race violation for single-quoted flag, got: ${JSON.stringify(errors2)}`,
  );
});

test("test-backend forbids -race in a second go test invocation within the same run-block", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  // Two invocations in the same step: the first is clean, the second smuggles
  // -race. The guard MUST scan every invocation, not just the first.
  runStep.run = [
    "go test -timeout=5m -shuffle=on -count=1 -tags fts5 ./internal/contracts/...",
    "go test -race -timeout=10m -shuffle=on -count=1 -tags fts5 ./internal/db/...",
  ].join("\n");
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -race`,
      ),
    ),
    `expected -race violation for second invocation, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend forbids -coverprofile in a second go test invocation within the same run-block", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  runStep.run = [
    "go test -timeout=5m -shuffle=on -count=1 -tags fts5 ./internal/contracts/...",
    "go test -timeout=10m -shuffle=on -count=1 -tags fts5 -coverprofile=c.out ./internal/db/...",
  ].join("\n");
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -coverprofile`,
      ),
    ),
    `expected -coverprofile violation for second invocation, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend tolerates =value style: -tags=fts5 is not confused with a forbidden flag", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  // Sanity: the `-tags=fts5` form (which is shell-equivalent to `-tags fts5`)
  // and benign args do NOT register as -race or -coverprofile.
  runStep.run = [
    shardSelector,
    "go test -timeout=10m -shuffle=on -count=1 -tags=fts5 ./...",
  ].join("\n");
  assert.deepEqual(checkCiWorkflowGuards(workflow), []);
});

// Round-2 adversarial regression guards. Closes three additional bypass
// classes the second-round reviewer found in the first hardening pass.

test("test-backend forbids -race smuggled via trailing-whitespace-in-quote", () => {
  // Bash treats `"-race "` as a single shell argument (`-race ` literally),
  // but the prior tokenizer skipped quote-stripping when the token had
  // trailing whitespace, so the literal `"-race"` would survive token match.
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  runStep.run =
    'go test "-race " -timeout=10m -shuffle=on -count=1 -tags fts5 ./...';
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -race`,
      ),
    ),
    `expected -race violation for half-open-quoted token, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend forbids -race wrapped in `eval`", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  runStep.run = 'eval "go test -race -timeout=10m -count=1 -tags fts5 ./..."';
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -race`,
      ),
    ),
    `expected -race violation for eval wrapper, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend forbids -race wrapped in `bash -c`", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  runStep.run =
    'bash -c "go test -race -timeout=10m -count=1 -tags fts5 ./..."';
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -race`,
      ),
    ),
    `expected -race violation for bash -c wrapper, got: ${JSON.stringify(errors)}`,
  );
});

test("test-backend forbids -race after semicolon-chained command on same line", () => {
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  // Reviewer noted this likely works under the prior regex; pin it down.
  runStep.run =
    "go test -timeout=5m -count=1 -tags fts5 ./internal/contracts; go test -race -timeout=10m -count=1 -tags fts5 ./internal/db";
  const errors = checkCiWorkflowGuards(workflow);
  assert.ok(
    errors.some((e) =>
      e.startsWith(
        `jobs.${TEST_BACKEND_JOB_ID} 'Run tests' step must not pass -race`,
      ),
    ),
    `expected -race violation for semicolon-chained invocation, got: ${JSON.stringify(errors)}`,
  );
});

test("`cargo test` and similar non-go-test commands do NOT trigger the policy", () => {
  // Sanity: the new word-boundary in `extractGoTestInvocations` must not
  // false-positive on `cargo test`, `mygo test`, etc. (Tooling outside Go is
  // out of scope for rule 53.)
  const workflow = baseWorkflow();
  const runStep = workflow.jobs[TEST_BACKEND_JOB_ID].steps.find(
    (step) => step.name === "Run tests",
  );
  runStep.run = [
    shardSelector,
    "cargo test --release -- --include-ignored # -race here is irrelevant",
    "go test -timeout=10m -shuffle=on -count=1 -tags fts5 ./...",
  ].join("\n");
  assert.deepEqual(checkCiWorkflowGuards(workflow), []);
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
            /^(?:bash scripts\/ensure-go-lint-tool\.sh|go install) \S+\/([^/@]+)@([^\s]+)$/,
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
    "test-backend",
    "test-backend-coverage",
    "postgres-migrations",
    "test-frontend",
    "frontend-assets",
  ]) {
    assert.ok(jobs[job], job);
    assert.equal(jobs[job].needs, undefined, job);
  }
  const staticcheckSteps = jobs["staticcheck-backend"].steps;
  const lintSteps = jobs["lint-backend"].steps;
  assert.ok(staticcheckSteps.some((step) => step.name === "Run staticcheck"));
  assert.ok(
    staticcheckSteps.some(
      (step) => step.with?.name === "backend-staticcheck-report",
    ),
  );
  assert.ok(lintSteps.some((step) => step.name === "Run golangci-lint"));
  assert.ok(!lintSteps.some((step) => step.name === "Run staticcheck"));
  assert.ok(
    !staticcheckSteps.some((step) => step.name === "Run golangci-lint"),
  );
  const vetJobs = Object.keys(jobs).filter((job) =>
    jobs[job].steps.some((step) => /^\s*go vet /m.test(step.run ?? "")),
  );
  assert.deepEqual(vetJobs, ["vet-backend"]);
  const vet = jobs["vet-backend"].steps.find(
    (step) => step.name === "Run go vet",
  );
  assert.equal(vet.if, undefined);
  assert.equal(vet["continue-on-error"], undefined);
  assert.ok(vet.run.includes("$(bash scripts/list-backend-packages.sh)"));
  assert.ok(
    vet.run.trimEnd().endsWith('go vet -tags fts5 "${backend_packages[@]}"'),
  );
  const producer = jobs["frontend-assets"].steps.find((step) =>
    step.uses?.startsWith("actions/upload-artifact@"),
  );
  assert.equal(producer.with.path, "web/dist");
  assert.ok(producer.with["retention-days"] >= 30);
  assert.equal(producer.with["if-no-files-found"], "error");
  for (const consumer of ["build", "test-frontend-e2e"]) {
    assert.equal(jobs[consumer].needs, "frontend-assets");
    const download = jobs[consumer].steps.find((step) =>
      step.uses?.startsWith("actions/download-artifact@"),
    );
    assert.deepEqual(download.with, {
      name: producer.with.name,
      path: "web/dist",
    });
  }
  assert.deepEqual(
    new Set(jobs["ci-success"].needs),
    new Set(Object.keys(jobs).filter((job) => job !== "ci-success")),
  );
});

test("Windows PR recovery runs its fixture and PowerShell suite independently", () => {
  const jobs = parse(
    readFileSync(
      new URL("../.github/workflows/ci.yml", import.meta.url),
      "utf8",
    ),
  ).jobs;
  const job = jobs[DEV_SCRIPT_RELIABILITY_WINDOWS_JOB_ID];
  assert.equal(job.needs, undefined);
  assert.equal(job.if, undefined);
  const commands = job.steps.filter((step) => step.run).map((step) => step.run);
  assert.deepEqual(commands, [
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
      error.includes("select packages for matrix.shard"),
    ),
  );
});
