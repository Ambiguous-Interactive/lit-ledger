#!/usr/bin/env node
import test from "node:test";
import assert from "node:assert/strict";

import {
  EXPECTED_ALWAYS_GUARD,
  EXPECTED_CANCEL_IN_PROGRESS,
  EXPECTED_GUARD,
  checkCiWorkflowGuards,
  jobRequiresAlwaysGuard,
} from "./check-ci-workflow-guards.mjs";

const baseWorkflow = () => ({
  on: {
    pull_request: {
      types: [
        "opened",
        "synchronize",
        "reopened",
        "edited",
        "ready_for_review",
      ],
    },
  },
  concurrency: {
    "cancel-in-progress": EXPECTED_CANCEL_IN_PROGRESS,
  },
  jobs: {
    "lint-workflows": {
      if: EXPECTED_GUARD,
      "runs-on": "ubuntu-latest",
      steps: [{ run: "true" }],
    },
    "test-backend": {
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
    "dev-script-reliability": {
      if: EXPECTED_GUARD,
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
  },
});

test("clean workflow passes", () => {
  assert.deepEqual(checkCiWorkflowGuards(baseWorkflow()), []);
});

test("all pull_request workflows must include edited activity", () => {
  const workflow = baseWorkflow();
  workflow.on.pull_request.types = ["opened", "synchronize", "reopened"];
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    "pull_request.types must include edited so base-branch edits can refresh required checks",
  ]);
});

test("concurrency cancellation must preserve edited-event guard", () => {
  const workflow = baseWorkflow();
  workflow.concurrency["cancel-in-progress"] = true;
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `concurrency.cancel-in-progress must be ${EXPECTED_CANCEL_IN_PROGRESS}`,
  ]);
});

test("normal jobs must carry the edited/base-change guard", () => {
  const workflow = baseWorkflow();
  workflow.jobs["new-normal-job"] = {
    "runs-on": "ubuntu-latest",
    steps: [{ run: "true" }],
  };
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.new-normal-job.if must be ${EXPECTED_GUARD}`,
  ]);
});

test("needs diagnostics jobs require always plus edited/base-change guard", () => {
  const workflow = baseWorkflow();
  workflow.jobs["test-backend"].if = EXPECTED_GUARD;
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.test-backend.if must be ${EXPECTED_ALWAYS_GUARD}`,
  ]);
});

test("plain always guard is rejected for diagnostics jobs", () => {
  const workflow = baseWorkflow();
  workflow.jobs["test-backend"].if = "always()";
  assert.deepEqual(checkCiWorkflowGuards(workflow), [
    `jobs.test-backend.if must be ${EXPECTED_ALWAYS_GUARD}`,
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

test("expression normalization tolerates multiline GitHub expressions", () => {
  const workflow = baseWorkflow();
  workflow.jobs["lint-workflows"].if =
    "${{ github.event_name != 'pull_request' || github.event.action != 'edited'\n      || github.event.changes.base != null }}";
  workflow.jobs["test-backend"].if =
    "${{ always() && (github.event_name != 'pull_request' || github.event.action\n      != 'edited' || github.event.changes.base != null) }}";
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
