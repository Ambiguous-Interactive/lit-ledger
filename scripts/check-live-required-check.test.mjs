#!/usr/bin/env node
import test from "node:test";
import assert from "node:assert/strict";

import {
  branchRulesRequiredChecks,
  classicRequiredChecks,
  rawRulesetRequiredChecks,
  rulesetAppliesToBranch,
  rulesetRequiredChecks,
  validateLiveRequiredCheck,
} from "./check-live-required-check.mjs";

const desiredRuleset = () => ({
  name: "main-required-checks",
  target: "branch",
  enforcement: "active",
  conditions: {
    ref_name: {
      include: ["refs/heads/main"],
      exclude: [],
    },
  },
  rules: [
    { type: "deletion" },
    {
      type: "required_status_checks",
      parameters: {
        required_status_checks: [{ context: "CI Success" }],
      },
    },
  ],
});

const branchRules = (contexts = ["CI Success"]) => [
  {
    type: "required_status_checks",
    parameters: {
      required_status_checks: contexts.map((context) => ({ context })),
    },
  },
];

const validInput = () => ({
  desiredRuleset: desiredRuleset(),
  liveRulesets: [desiredRuleset()],
  branchRules: branchRules(),
  classicProtection: null,
  branch: "main",
});

test("extracts required checks from rulesets, branch rules, and classic protection", () => {
  assert.deepEqual(rulesetRequiredChecks(desiredRuleset()), ["CI Success"]);
  const duplicateRuleset = desiredRuleset();
  duplicateRuleset.rules[1].parameters.required_status_checks.push({
    context: "CI Success",
  });
  assert.deepEqual(rawRulesetRequiredChecks(duplicateRuleset), [
    "CI Success",
    "CI Success",
  ]);
  assert.deepEqual(rulesetRequiredChecks(duplicateRuleset), ["CI Success"]);
  assert.deepEqual(branchRulesRequiredChecks(branchRules(["A", "A", "B"])), [
    "A",
    "B",
  ]);
  assert.deepEqual(
    classicRequiredChecks({
      contexts: ["Legacy"],
      checks: [{ context: "App Check" }, { app_id: 1 }],
    }),
    ["App Check", "Legacy"],
  );
});

test("ruleset branch matching handles exact refs, default branch, all, excludes, and inactive rulesets", () => {
  assert.equal(rulesetAppliesToBranch(desiredRuleset(), "main"), true);
  assert.equal(
    rulesetAppliesToBranch({
      ...desiredRuleset(),
      conditions: { ref_name: { include: ["~DEFAULT_BRANCH"], exclude: [] } },
    }),
    true,
  );
  assert.equal(
    rulesetAppliesToBranch({
      ...desiredRuleset(),
      conditions: {
        ref_name: { include: ["~ALL"], exclude: ["refs/heads/main"] },
      },
    }),
    false,
  );
  assert.equal(
    rulesetAppliesToBranch({ ...desiredRuleset(), enforcement: "evaluate" }),
    false,
  );
});

test("clean live configuration passes", () => {
  assert.deepEqual(validateLiveRequiredCheck(validInput()), []);
});

test("missing live managed ruleset fails even if committed ruleset is correct", () => {
  const input = validInput();
  input.liveRulesets = [];
  assert.deepEqual(validateLiveRequiredCheck(input), [
    "live rulesets applying to main must contain exactly one active 'main-required-checks' ruleset; found 0",
  ]);
});

test("active branch rules must prove GitHub applies CI Success to main", () => {
  const input = validInput();
  input.branchRules = [];
  assert.deepEqual(validateLiveRequiredCheck(input), [
    "active rules returned by GitHub for branch 'main' must require only 'CI Success'; found: <none>",
  ]);
});

test("classic branch protection required checks fail the sole-gate contract", () => {
  const input = validInput();
  input.classicProtection = {
    contexts: [],
    checks: [{ context: "CI Success", app_id: 15368 }],
  };
  assert.deepEqual(validateLiveRequiredCheck(input), [
    "classic branch protection also requires status checks on main: CI Success",
  ]);
});

test("other rulesets requiring checks fail even when they require CI Success", () => {
  const input = validInput();
  input.liveRulesets.push({
    ...desiredRuleset(),
    id: 7,
    name: "duplicate-required-checks",
  });
  assert.deepEqual(validateLiveRequiredCheck(input), [
    "live ruleset 'duplicate-required-checks' also requires status checks on main: CI Success",
  ]);
});

test("wrong or extra required checks fail with targeted diagnostics", () => {
  const input = validInput();
  input.liveRulesets[0].rules[1].parameters.required_status_checks.push({
    context: "Extra",
  });
  input.branchRules = branchRules(["CI Success", "Extra"]);
  assert.deepEqual(validateLiveRequiredCheck(input), [
    "live ruleset 'main-required-checks' must define exactly one non-blank required status check; found 2",
    "live ruleset 'main-required-checks' must require only 'CI Success'; found: CI Success, Extra",
    "active rules returned by GitHub for branch 'main' must require only 'CI Success'; found: CI Success, Extra",
  ]);
});

test("duplicate required checks inside the committed or live managed ruleset fail", () => {
  const badDesired = desiredRuleset();
  badDesired.rules[1].parameters.required_status_checks.push({
    context: "CI Success",
  });
  assert.deepEqual(
    validateLiveRequiredCheck({
      ...validInput(),
      desiredRuleset: badDesired,
    }),
    [
      ".github/rulesets/main.json must define exactly one non-blank required status check",
    ],
  );

  const input = validInput();
  input.liveRulesets[0].rules[1].parameters.required_status_checks.push({
    context: "CI Success",
  });
  assert.deepEqual(validateLiveRequiredCheck(input), [
    "live ruleset 'main-required-checks' must define exactly one non-blank required status check; found 2",
  ]);
});
