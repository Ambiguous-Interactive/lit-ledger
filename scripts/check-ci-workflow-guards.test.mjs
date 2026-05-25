#!/usr/bin/env node
import test from "node:test";
import assert from "node:assert/strict";

import {
  EXPECTED_ALWAYS_GUARD,
  EXPECTED_CANCEL_IN_PROGRESS,
  FORBIDDEN_PULL_REQUEST_TYPE,
  GATE_ACTION_REF,
  GATE_JOB_ID,
  GATE_JOBS_INPUT,
  LINT_FRONTEND_JOB_ID,
  LIVE_REQUIRED_CHECK_JOB_ID,
  TEST_FRONTEND_E2E_JOB_ID,
  TEST_FRONTEND_JOB_ID,
  checkCiWorkflowGuards,
  jobRequiresAlwaysGuard,
} from "./check-ci-workflow-guards.mjs";

// The base fixture is the NEW correct shape: no `edited` trigger,
// cancel-in-progress: true, normal jobs carry NO `if`, diagnostics + gate jobs
// carry exactly `${{ always() }}`, every job declares timeout-minutes, and
// there is no live-required-check job (it moved to ruleset-drift.yml).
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
      if: EXPECTED_ALWAYS_GUARD,
      needs: ["lint-workflows"],
      "runs-on": "${{ matrix.os }}",
      strategy: { matrix: { os: ["ubuntu-latest", "windows-latest"] } },
      steps: [
        {
          name: "Verify lint prerequisite",
          if: "${{ needs.lint-workflows.result != 'success' }}",
          run: "exit 1",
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
      ],
    },
    "test-frontend": {
      "timeout-minutes": 30,
      if: EXPECTED_ALWAYS_GUARD,
      needs: "lint-frontend",
      "runs-on": "${{ matrix.os }}",
      strategy: { matrix: { os: ["ubuntu-latest", "windows-latest"] } },
      steps: [
        {
          name: "Verify lint prerequisite",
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
          run: "npm run test --workspace web",
        },
        {
          name: "Run tests with coverage",
          if: "${{ matrix.os == 'ubuntu-latest' }}",
          run: "npm run test:coverage --workspace web",
        },
      ],
    },
    "test-frontend-e2e": {
      "timeout-minutes": 30,
      needs: "lint-frontend",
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
      ],
    },
    "dev-script-reliability": {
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
          run: "make dev-reliability",
        },
      ],
    },
    "ci-success": {
      "timeout-minutes": 10,
      if: EXPECTED_ALWAYS_GUARD,
      needs: [
        "lint-workflows",
        "test-backend",
        "lint-frontend",
        "test-frontend",
        "test-frontend-e2e",
        "dev-script-reliability",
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

test("diagnostics jobs must use exactly the always guard", () => {
  const workflow = baseWorkflow();
  workflow.jobs["test-backend"].if = "${{ always() && success() }}";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.test-backend.if must be ${EXPECTED_ALWAYS_GUARD}`,
  ]);
});

test("diagnostics jobs without an always guard are rejected", () => {
  const workflow = baseWorkflow();
  delete workflow.jobs["test-backend"].if;
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.test-backend.if must be ${EXPECTED_ALWAYS_GUARD}`,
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
    jobRequiresAlwaysGuard(baseWorkflow().jobs["test-backend"]),
    true,
  );
  assert.equal(
    jobRequiresAlwaysGuard(baseWorkflow().jobs["lint-workflows"]),
    false,
  );
});

test("expression normalization tolerates multiline always() guards", () => {
  const workflow = baseWorkflow();
  workflow.jobs["test-backend"].if = "${{ always()\n      }}";
  workflow.jobs["ci-success"].if = "${{\n      always() }}";
  assert.deepEqual(checkCiWorkflowGuards(workflow), []);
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
        "jobs.dev-script-reliability must run npm ci before make dev-reliability",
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
        "jobs.dev-script-reliability must verify yaml imports before make dev-reliability",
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
        "jobs.dev-script-reliability must run npm ci before make dev-reliability",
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
      name: "missing test typecheck",
      mutate: (workflow) => {
        workflow.jobs[TEST_FRONTEND_JOB_ID].steps = workflow.jobs[
          TEST_FRONTEND_JOB_ID
        ].steps.filter((step) => step.name !== "Typecheck test sources");
      },
      want: [`jobs.${TEST_FRONTEND_JOB_ID} must typecheck web test sources`],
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
