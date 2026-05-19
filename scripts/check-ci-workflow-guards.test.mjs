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
