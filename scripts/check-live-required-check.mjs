#!/usr/bin/env node
// Verify the live GitHub repository rules really enforce the single CI Success
// gate. This is intentionally read-only and runs in CI with the workflow token
// so a PR cannot look green when active GitHub rulesets have drifted away from
// the committed .github/rulesets/main.json. Classic branch-protection audits
// stay in scripts/apply-rulesets.sh because that endpoint needs admin access.
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

export const DEFAULT_BRANCH = "main";
export const DEFAULT_RULESET_FILE = ".github/rulesets/main.json";
export const GITHUB_API_VERSION = "2022-11-28";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

const asArray = (value) => (Array.isArray(value) ? value : []);

export const rawRulesetRequiredChecks = (ruleset) => {
  const checks = [];
  for (const rule of asArray(ruleset?.rules)) {
    if (rule?.type !== "required_status_checks") {
      continue;
    }
    for (const check of asArray(rule?.parameters?.required_status_checks)) {
      if (typeof check?.context === "string") {
        checks.push(check.context);
      }
    }
  }
  return checks;
};

export const rulesetRequiredChecks = (ruleset) =>
  [...new Set(rawRulesetRequiredChecks(ruleset))].sort();

export const classicRequiredChecks = (classic) => {
  if (!classic) {
    return [];
  }
  const contexts = asArray(classic.contexts).filter(
    (context) => typeof context === "string",
  );
  const checks = asArray(classic.checks)
    .map((check) => check?.context)
    .filter((context) => typeof context === "string");
  return [...new Set([...contexts, ...checks])].sort();
};

const globToRegExp = (pattern) =>
  new RegExp(
    `^${pattern.replace(/[.+^${}()|[\]\\]/g, "\\$&").replaceAll("*", ".*")}$`,
  );

export const rulesetAppliesToBranch = (
  ruleset,
  branch = DEFAULT_BRANCH,
  defaultBranch = DEFAULT_BRANCH,
) => {
  if (ruleset?.target !== undefined && ruleset.target !== "branch") {
    return false;
  }
  if (ruleset?.enforcement !== "active" && ruleset?.enforcement !== "enabled") {
    return false;
  }
  const ref = `refs/heads/${branch}`;
  const defaultRef = `refs/heads/${defaultBranch}`;
  const refName = ruleset?.conditions?.ref_name;
  const includes = asArray(refName?.include);
  const excludes = asArray(refName?.exclude);
  const matches = (pattern) =>
    pattern === "~ALL" ||
    (pattern === "~DEFAULT_BRANCH" && ref === defaultRef) ||
    pattern === ref ||
    pattern === branch ||
    (typeof pattern === "string" && globToRegExp(pattern).test(ref));
  if (excludes.some(matches)) {
    return false;
  }
  return includes.length === 0 || includes.some(matches);
};

export const branchRulesRequiredChecks = (rules) => {
  const checks = [];
  for (const rule of asArray(rules)) {
    if (rule?.type !== "required_status_checks") {
      continue;
    }
    for (const check of asArray(rule?.parameters?.required_status_checks)) {
      if (typeof check?.context === "string") {
        checks.push(check.context);
      }
    }
  }
  return [...new Set(checks)].sort();
};

const sameSet = (actual, expected) =>
  actual.length === expected.length &&
  actual.every((value, index) => value === expected[index]);

export const validateLiveRequiredCheck = ({
  desiredRuleset,
  liveRulesets,
  branchRules,
  classicProtection,
  branch = DEFAULT_BRANCH,
  defaultBranch = DEFAULT_BRANCH,
}) => {
  const errors = [];
  const rawExpectedChecks = rawRulesetRequiredChecks(desiredRuleset);
  if (rawExpectedChecks.length !== 1 || rawExpectedChecks[0].trim() === "") {
    errors.push(
      `${DEFAULT_RULESET_FILE} must define exactly one non-blank required status check`,
    );
    return errors;
  }
  const [expected] = rawExpectedChecks;
  const desiredName = desiredRuleset?.name;
  if (typeof desiredName !== "string" || desiredName.trim() === "") {
    errors.push(`${DEFAULT_RULESET_FILE} must define a non-blank ruleset name`);
    return errors;
  }

  const applyingRulesets = asArray(liveRulesets).filter((ruleset) =>
    rulesetAppliesToBranch(ruleset, branch, defaultBranch),
  );
  const managed = applyingRulesets.filter(
    (ruleset) => ruleset.name === desiredName,
  );
  if (managed.length !== 1) {
    errors.push(
      `live rulesets applying to ${branch} must contain exactly one active '${desiredName}' ruleset; found ${managed.length}`,
    );
  } else {
    const rawManagedChecks = rawRulesetRequiredChecks(managed[0]);
    if (rawManagedChecks.length !== 1 || rawManagedChecks[0].trim() === "") {
      errors.push(
        `live ruleset '${desiredName}' must define exactly one non-blank required status check; found ${rawManagedChecks.length}`,
      );
    }
    const managedChecks = rulesetRequiredChecks(managed[0]);
    if (!sameSet(managedChecks, [expected])) {
      errors.push(
        `live ruleset '${desiredName}' must require only '${expected}'; found: ${managedChecks.join(", ") || "<none>"}`,
      );
    }
  }

  for (const ruleset of applyingRulesets) {
    if (ruleset.name === desiredName) {
      continue;
    }
    const checks = rulesetRequiredChecks(ruleset);
    if (checks.length > 0) {
      errors.push(
        `live ruleset '${ruleset.name ?? ruleset.id ?? "<unnamed>"}' also requires status checks on ${branch}: ${checks.join(", ")}`,
      );
    }
  }

  const classic = classicRequiredChecks(classicProtection);
  if (classic.length > 0) {
    errors.push(
      `classic branch protection also requires status checks on ${branch}: ${classic.join(", ")}`,
    );
  }

  const activeBranchChecks = branchRulesRequiredChecks(branchRules);
  if (!sameSet(activeBranchChecks, [expected])) {
    errors.push(
      `active rules returned by GitHub for branch '${branch}' must require only '${expected}'; found: ${activeBranchChecks.join(", ") || "<none>"}`,
    );
  }

  return errors;
};

const parseArgs = (argv) => {
  const options = {
    branch: process.env.GITHUB_BASE_REF || DEFAULT_BRANCH,
    repo: process.env.GITHUB_REPOSITORY || "",
    rulesetFile: DEFAULT_RULESET_FILE,
  };
  for (const arg of argv) {
    if (arg === "--help" || arg === "-h") {
      options.help = true;
    } else if (arg.startsWith("--repo=")) {
      options.repo = arg.slice("--repo=".length);
    } else if (arg.startsWith("--branch=")) {
      options.branch = arg.slice("--branch=".length);
    } else if (arg.startsWith("--ruleset-file=")) {
      options.rulesetFile = arg.slice("--ruleset-file=".length);
    } else {
      throw new Error(`unknown argument: ${arg}`);
    }
  }
  return options;
};

const fetchGitHubJson = async (path, { token, allow404 = false } = {}) => {
  const apiBase = process.env.GITHUB_API_URL || "https://api.github.com";
  const response = await fetch(`${apiBase}${path}`, {
    headers: {
      Accept: "application/vnd.github+json",
      Authorization: `Bearer ${token}`,
      "User-Agent": "lit-ledger-live-required-check",
      "X-GitHub-Api-Version": GITHUB_API_VERSION,
    },
  });
  if (allow404 && response.status === 404) {
    return null;
  }
  if (!response.ok) {
    const text = await response.text();
    throw new Error(
      `GET ${path} failed: HTTP ${response.status} ${response.statusText}${text ? `: ${text.slice(0, 300)}` : ""}`,
    );
  }
  return response.json();
};

const fetchAllPages = async (path, options) => {
  const results = [];
  for (let page = 1; ; page += 1) {
    const separator = path.includes("?") ? "&" : "?";
    const pageItems = await fetchGitHubJson(
      `${path}${separator}per_page=100&page=${page}`,
      options,
    );
    if (!Array.isArray(pageItems) || pageItems.length === 0) {
      break;
    }
    results.push(...pageItems);
    if (pageItems.length < 100) {
      break;
    }
  }
  return results;
};

const main = async (args = cliArgs()) => {
  const options = parseArgs(args);
  if (options.help) {
    console.log(
      [
        "Usage: check-live-required-check.mjs [--repo=OWNER/REPO] [--branch=main] [--ruleset-file=PATH]",
        "",
        "Read-only CI guard: verifies GitHub's live rulesets/branch protection",
        "make CI Success the sole required status check for the target branch.",
      ].join("\n"),
    );
    return;
  }
  if (!/^[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+$/.test(options.repo)) {
    throw new Error(
      "target repo must be owner/name; pass --repo or set GITHUB_REPOSITORY",
    );
  }
  const token = process.env.GITHUB_TOKEN || process.env.GH_TOKEN;
  if (!token) {
    throw new Error(
      "GITHUB_TOKEN or GH_TOKEN is required for live verification",
    );
  }

  const [owner, repo] = options.repo.split("/");
  const encodedRepo = `${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`;
  const rulesetPath = resolve(repoRoot, options.rulesetFile);
  const desiredRuleset = JSON.parse(await readFile(rulesetPath, "utf8"));
  const rulesetSummaries = await fetchAllPages(
    `/repos/${encodedRepo}/rulesets?targets=branch&includes_parents=true`,
    { token },
  );
  const liveRulesets = await Promise.all(
    rulesetSummaries.map((ruleset) =>
      fetchGitHubJson(`/repos/${encodedRepo}/rulesets/${ruleset.id}`, {
        token,
      }),
    ),
  );
  const branchRules = await fetchAllPages(
    `/repos/${encodedRepo}/rules/branches/${encodeURIComponent(options.branch)}`,
    { token },
  );

  const errors = validateLiveRequiredCheck({
    desiredRuleset,
    liveRulesets,
    branchRules,
    // Intentionally null in production: reading classic branch protection
    // requires an admin-scoped token, which this read-only CI/scheduled check
    // (running on the workflow GITHUB_TOKEN) does not have. The classic-
    // protection audit therefore lives in scripts/apply-rulesets.sh (run by a
    // maintainer with admin). Here we only verify live rulesets + active branch
    // rules. validateLiveRequiredCheck's classicRequiredChecks branch is still
    // exercised by check-live-required-check.test.mjs.
    classicProtection: null,
    branch: options.branch,
  });
  if (errors.length > 0) {
    console.error(
      `Live required-check configuration violations (${errors.length}):`,
    );
    for (const error of errors) {
      console.error(`- ${error}`);
    }
    console.error(
      `Run: REPO=${options.repo} bash scripts/apply-rulesets.sh with an admin-capable token, then remove any classic/extra required checks reported by the audit.`,
    );
    process.exit(1);
  }
  console.log(
    `Live required-check configuration passed: CI Success is the sole required status check on ${options.repo}:${options.branch}`,
  );
};

if (isMainModule(import.meta.url)) {
  await main().catch((error) => {
    console.error(`check-live-required-check: ${error.message}`);
    process.exit(2);
  });
}
