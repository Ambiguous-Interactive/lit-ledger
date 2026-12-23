#!/usr/bin/env node
// Selects the legs of the backend and frontend test matrices, the Windows
// ARM64 dev-script lane, and the release snapshot jobs in ci.yml.
//
// The Ubuntu test leg runs every test on every event. The macOS and Windows
// test legs guard against platform regressions (paths, line endings, case
// folding, process handling), so they run when a change touches a file those
// suites compile, read or execute. The Windows ARM64 dev-script lane and the
// release snapshot with its Windows ARM64 smoke follow the same rule for
// their own inputs. Anything this script cannot prove (an unlisted diff, an
// unknown event, a push without an earlier successful run) selects every
// lane.
//
// An unselected lane never drops its job: the matrix carries a placeholder
// leg that runs on ubuntu-slim instead of the paid runner. Every job always
// starts and reports a verdict to CI Success, which is what lets the gate
// stay strict (no allowed-skips).
//
// The input sets come from strace captures of the Linux suites (session 347)
// and from reading the scripts each selected job executes: every repository
// file that a suite compiles, reads or runs is listed below, with whole
// directories where a suite owns the directory. Re-run the capture in
// progress/session-347-ci-platform-scope.md when a test starts reading a
// file outside these sets.
//
// ci.yml itself counts for a suite only where it can change what that suite
// runs: everything outside the other jobs' blocks.
//
// ci.yml consumes the outputs through `fromJSON`, so each job always runs and
// reports a verdict to CI Success. A matrix is never empty: a skipped job
// would count as passing a required check.
import { execFileSync } from "node:child_process";
import { appendFileSync } from "node:fs";
import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

export const LINUX_LEG = Object.freeze({ os: "ubuntu-latest", shard: "1/1" });
export const PLATFORM_LEGS = Object.freeze([
  Object.freeze({ os: "macos-latest", shard: "1/1" }),
  Object.freeze({ os: "windows-latest", shard: "1/2" }),
  Object.freeze({ os: "windows-latest", shard: "2/2" }),
]);

// The Windows ARM64 dev-script lane runs the dev.ps1 PowerShell tests and the
// workspace recovery fixture when a change touches one of their inputs. Every
// other event runs a placeholder leg on ubuntu-slim, so the job always starts
// and reports a verdict to CI Success without paying for a Windows runner.
export const DEV_WINDOWS_LEG = Object.freeze({ os: "windows-11-arm" });
export const DEV_WINDOWS_UNSELECTED_LEG = Object.freeze({
  os: "ubuntu-slim",
});

// The release snapshot and the Windows ARM64 smoke share one selection: the
// smoke job downloads the archive built in the same run, so it must never run
// without the snapshot. A Go-only change selects neither, because the build
// job already cross-compiles five Go targets on every event; packaging is the
// snapshot's unique surface (see #314).
export const RELEASE_LEG = Object.freeze({
  snapshotOs: "ubuntu-latest",
  smokeOs: "windows-11-arm",
});
export const RELEASE_UNSELECTED_LEG = Object.freeze({
  snapshotOs: "ubuntu-slim",
  smokeOs: "ubuntu-slim",
});

export const CI_WORKFLOW_PATH = ".github/workflows/ci.yml";
export const SCOPE_JOB_ID = "platform-scope";
export const SUITE_JOB_IDS = Object.freeze({
  backend: "test-backend",
  frontend: "test-frontend",
  devWindows: "dev-script-reliability-windows",
  releaseSnapshot: "release-snapshot",
  releaseSmoke: "smoke-windows-arm64",
});

// Inputs of every suite: line-ending policy for the Windows checkout, and
// this selector.
export const SHARED_INPUTS = Object.freeze([
  ".gitattributes",
  "scripts/ci-platform-scope.mjs",
  "scripts/lib/cli-argv.mjs",
  "scripts/lib/esm-entrypoint.mjs",
]);

export const BACKEND_INPUTS = Object.freeze([
  "**/*.go",
  "go.mod",
  "go.sum",
  "cmd/**",
  "internal/**",
  "docker/**",
  "supervisor/**",
  "testdata/**",
  "web/dist/**",
  "docs/openapi.yaml",
  "docs/permissions/**",
  ".llm/context.md",
  ".llm/skills/go-sqlite-operations/SKILL.md",
  ".llm/skills/library-data-model/SKILL.md",
  "scripts/list-backend-packages.sh",
  "scripts/run-backend-ci-tests.sh",
  "scripts/lib/otel-bundled-env.sh",
  "scripts/tools/registry.json",
]);

export const FRONTEND_INPUTS = Object.freeze([
  ".github/actions/setup-npm/**",
  "web/src/**",
  "web/eslint-rules/**",
  "web/eslint.config.js",
  "web/.oxlintrc.json",
  "web/public/**",
  "web/package.json",
  "web/tsconfig*.json",
  "web/vite.config.ts",
  "web/vitest.config.ts",
  "packages/**",
  "package.json",
  "package-lock.json",
  ".npmrc",
  "apps/*/package.json",
  "scripts/tsc.mjs",
  "testdata/**",
  "internal/services/eventbus/topics.go",
]);

// The scripts and local actions the Windows ARM64 lane executes. Its dev.ps1
// tests run the launcher helpers against fake go/npm processes, and the
// recovery fixture writes its own package.json, so no Go, npm manifest or
// lockfile input selects the lane.
export const DEV_WINDOWS_INPUTS = Object.freeze([
  "scripts/dev.ps1",
  "scripts/dev.ps1.test.ps1",
  "scripts/test-windows-workspace-recovery.ps1",
  "scripts/clean-node-modules.ps1",
  ".github/actions/setup-npm/action.yml",
]);

// What the release snapshot verifies beyond the build job: the goreleaser
// packaging definition, the Windows archive verification, the smoke scripts,
// and the frontend asset build and download action that hand the snapshot
// the assets it archives.
export const RELEASE_INPUTS = Object.freeze([
  ".goreleaser.yml",
  "scripts/verify-windows-release-archives.sh",
  "scripts/smoke-release-binary.ps1",
  "scripts/smoke-release-binary.test.ps1",
  "scripts/build-frontend-assets.sh",
  ".github/actions/download-frontend-assets/action.yml",
  ".github/actions/require-single-artifact-id/action.yml",
]);

const ZERO_SHA = /^0+$/;
const SHA = /^[0-9a-f]{40}$/;

// `**/` matches zero or more directories, `**` anything, `*` one path segment.
const globToRegExp = (glob) => {
  let source = "";
  for (let index = 0; index < glob.length; index += 1) {
    const char = glob[index];
    if (char === "*" && glob[index + 1] === "*") {
      if (glob[index + 2] === "/") {
        source += "(?:.*/)?";
        index += 2;
      } else {
        source += ".*";
        index += 1;
      }
    } else if (char === "*") {
      source += "[^/]*";
    } else {
      source += char.replace(/[.+?^${}()|[\]\\]/g, "\\$&");
    }
  }
  return new RegExp(`^${source}$`);
};

const compile = (globs) =>
  globs.map((glob) => ({ glob, regex: globToRegExp(glob) }));
const SHARED_MATCHERS = compile(SHARED_INPUTS);
const SUITE_MATCHERS = {
  backend: [...SHARED_MATCHERS, ...compile(BACKEND_INPUTS)],
  frontend: [...SHARED_MATCHERS, ...compile(FRONTEND_INPUTS)],
  devWindows: [...SHARED_MATCHERS, ...compile(DEV_WINDOWS_INPUTS)],
  release: [...SHARED_MATCHERS, ...compile(RELEASE_INPUTS)],
};

const JOB_KEY = /^ {2}([A-Za-z0-9_-]+):\s*(?:#.*)?$/;

const JOBS_KEY = /^jobs:\s*(?:#.*)?$/;
const TOP_LEVEL_KEY = /^[^\s#]/;

// The exact needs value each suite job may declare. Anything else could make
// the job consume an output whose block the slice drops, so it counts as
// changed (fail open) instead.
const SUITE_NEED_LINES = {
  [SUITE_JOB_IDS.backend]: "    needs: platform-scope",
  [SUITE_JOB_IDS.frontend]: "    needs: platform-scope",
  [SUITE_JOB_IDS.devWindows]: "    needs: platform-scope",
  [SUITE_JOB_IDS.releaseSnapshot]:
    "    needs: [frontend-assets, platform-scope]",
  // The snapshot dependency orders the smoke job after the upload; the
  // steps consume no snapshot outputs, so the slice stays sound.
  [SUITE_JOB_IDS.releaseSmoke]: "    needs: [platform-scope, release-snapshot]",
};

// Jobs whose outputs a suite job consumes: their blocks must stay in the
// slice for it to describe what the suite runs.
const SUITE_EXTRA_KEEP = {
  [SUITE_JOB_IDS.releaseSnapshot]: ["frontend-assets"],
  [SUITE_JOB_IDS.releaseSmoke]: ["release-snapshot"],
};

// The suite a job belongs to. Both release jobs share one selection so the
// smoke job never runs without the snapshot that builds its artifact.
const SUITE_SCOPE = {
  [SUITE_JOB_IDS.backend]: "backend",
  [SUITE_JOB_IDS.frontend]: "frontend",
  [SUITE_JOB_IDS.devWindows]: "devWindows",
  [SUITE_JOB_IDS.releaseSnapshot]: "release",
  [SUITE_JOB_IDS.releaseSmoke]: "release",
};

// The workflow text that can change what `jobId` runs: everything except the
// blocks of other jobs. Null, which counts as a change, when the jobs cannot
// be told apart, or when the suite job needs more than the selector and its
// allowed dependency jobs.
export const workflowSlice = (text, jobId) => {
  if (typeof text !== "string") return null;
  const keep = new Set([
    SCOPE_JOB_ID,
    jobId,
    ...(SUITE_EXTRA_KEEP[jobId] ?? []),
  ]);
  const seen = new Set();
  const kept = [];
  let inJobs = false;
  let job = null;
  for (const line of text.replace(/\r\n/g, "\n").split("\n")) {
    if (TOP_LEVEL_KEY.test(line)) {
      inJobs = JOBS_KEY.test(line);
      job = null;
    } else if (inJobs) {
      const key = line.match(JOB_KEY);
      if (key) {
        if (seen.has(key[1])) return null;
        seen.add(key[1]);
        job = key[1];
      }
    }
    if (job === null || keep.has(job)) kept.push(line);
    if (
      job === jobId &&
      /^ {4}needs:/.test(line) &&
      line !== SUITE_NEED_LINES[jobId]
    ) {
      return null;
    }
  }
  if (![...keep].every((id) => seen.has(id))) return null;
  return kept.join("\n");
};

const workflowChanged = (workflow, jobId) => {
  const base = workflowSlice(workflow?.base, jobId);
  const head = workflowSlice(workflow?.head, jobId);
  return base === null || head === null || base !== head;
};

const suiteScope = (suite, files, workflow) => {
  if (files === null) {
    return { platform: true, trigger: null };
  }
  const jobIds = Object.values(SUITE_JOB_IDS).filter(
    (jobId) => SUITE_SCOPE[jobId] === suite,
  );
  for (const file of files) {
    if (file === CI_WORKFLOW_PATH) {
      for (const jobId of jobIds) {
        if (workflowChanged(workflow, jobId)) {
          return {
            platform: true,
            trigger: {
              file,
              glob: `ci.yml outside the jobs other than ${[SCOPE_JOB_ID, ...(SUITE_EXTRA_KEEP[jobId] ?? []), jobId].join(" and ")}`,
            },
          };
        }
      }
      continue;
    }
    const matcher = SUITE_MATCHERS[suite].find(({ regex }) => regex.test(file));
    if (matcher)
      return { platform: true, trigger: { file, glob: matcher.glob } };
  }
  return { platform: false, trigger: null };
};

const platformMatrixFor = ({ platform }) => ({
  include: platform ? [LINUX_LEG, ...PLATFORM_LEGS] : [LINUX_LEG],
});

const laneMatrixFor =
  (selectedLeg, unselectedLeg) =>
  ({ platform }) => ({
    include: [platform ? selectedLeg : unselectedLeg],
  });

const devWindowsMatrixFor = laneMatrixFor(
  DEV_WINDOWS_LEG,
  DEV_WINDOWS_UNSELECTED_LEG,
);
const releaseMatrixFor = laneMatrixFor(RELEASE_LEG, RELEASE_UNSELECTED_LEG);

// `files` is the complete list of changed paths, or null when the list is
// unknown. Null selects every lane. `workflow` holds the base and head text
// of ci.yml when it changed; without it a ci.yml change selects every lane.
export const selectMatrices = (files, workflow = null) => {
  if (files !== null && !Array.isArray(files)) {
    throw new TypeError("changed files must be an array or null");
  }
  const backend = suiteScope("backend", files, workflow);
  const frontend = suiteScope("frontend", files, workflow);
  const devWindows = suiteScope("devWindows", files, workflow);
  const releaseScope = suiteScope("release", files, workflow);
  const release = { ...releaseScope, matrix: releaseMatrixFor(releaseScope) };
  return {
    backend: { ...backend, matrix: platformMatrixFor(backend) },
    frontend: { ...frontend, matrix: platformMatrixFor(frontend) },
    devWindows: { ...devWindows, matrix: devWindowsMatrixFor(devWindows) },
    release,
    // The smoke job shares the release selection and matrix: it downloads the
    // archive the snapshot builds in the same run.
    releaseSmoke: { ...release, matrix: release.matrix },
  };
};

const runGit = (args) =>
  execFileSync("git", args, {
    encoding: "utf8",
    // A mass rename must not overflow the default 1 MiB buffer.
    maxBuffer: 256 * 1024 * 1024,
    stdio: ["ignore", "pipe", "pipe"],
  });

const showFile = (git, commit, path) => {
  try {
    return git(["show", `${commit}:${path}`]);
  } catch {
    return null;
  }
};

const diffChanges = (git, base, head, reason) => {
  const files = git([
    "diff",
    "--no-renames",
    "--name-only",
    "-z",
    base,
    head,
    "--",
  ])
    .split("\0")
    .filter(Boolean);
  const workflow = files.includes(CI_WORKFLOW_PATH)
    ? {
        base: showFile(git, base, CI_WORKFLOW_PATH),
        head: showFile(git, head, CI_WORKFLOW_PATH),
      }
    : null;
  return { files, workflow, reason };
};

// The last commit on the branch whose CI push run succeeded. Its platform
// legs either passed or were proven unnecessary the same way, so a push
// that changes no platform input since then needs no platform legs.
export const findVerifiedPushBase = async ({ env, fetchImpl = fetch }) => {
  const {
    GITHUB_API_URL,
    GITHUB_REPOSITORY,
    GITHUB_REF_NAME,
    GITHUB_RUN_ID,
    GH_TOKEN,
  } = env;
  if (!GITHUB_API_URL || !GITHUB_REPOSITORY || !GITHUB_REF_NAME || !GH_TOKEN) {
    return { sha: null, reason: "the GitHub API context is incomplete" };
  }
  const query = new URLSearchParams({
    branch: GITHUB_REF_NAME,
    event: "push",
    status: "success",
    per_page: "10",
  });
  const url = `${GITHUB_API_URL}/repos/${GITHUB_REPOSITORY}/actions/workflows/ci.yml/runs?${query}`;
  let response;
  try {
    response = await fetchImpl(url, {
      headers: {
        Accept: "application/vnd.github+json",
        Authorization: `Bearer ${GH_TOKEN}`,
        "X-GitHub-Api-Version": "2022-11-28",
      },
    });
  } catch (error) {
    return {
      sha: null,
      reason: `the workflow run query failed: ${error.message}`,
    };
  }
  if (!response.ok) {
    return {
      sha: null,
      reason: `the workflow run query returned HTTP ${response.status}`,
    };
  }
  const body = await response.json();
  const run = (body?.workflow_runs ?? []).find(
    (candidate) =>
      String(candidate?.id) !== String(GITHUB_RUN_ID) &&
      candidate?.conclusion === "success" &&
      SHA.test(candidate?.head_sha ?? ""),
  );
  if (!run) {
    return {
      sha: null,
      reason: `no successful CI push run on ${GITHUB_REF_NAME}`,
    };
  }
  return { sha: run.head_sha, reason: `last successful CI push run ${run.id}` };
};

// Lists the files the event changes, or null with the reason it cannot.
export const listChangedFiles = async ({
  eventName,
  env,
  git = runGit,
  findPushBase = findVerifiedPushBase,
}) => {
  if (eventName === "pull_request") {
    // actions/checkout checks out the PR's test merge commit. Its first
    // parent is the base branch tip the merge was computed against.
    const commits = git(["rev-list", "--parents", "-n", "1", "HEAD"])
      .trim()
      .split(" ");
    if (commits.length !== 3) {
      return {
        files: null,
        reason: "HEAD is not the pull request's two-parent merge commit",
      };
    }
    return diffChanges(
      git,
      commits[1],
      commits[0],
      `pull request merge commit against base ${commits[1]}`,
    );
  }
  if (eventName === "push") {
    if (ZERO_SHA.test(env.PUSH_BEFORE_SHA ?? "")) {
      return { files: null, reason: "the push created the branch" };
    }
    const base = await findPushBase({ env });
    if (!base.sha) return { files: null, reason: base.reason };
    try {
      git(["fetch", "--no-tags", "--depth=1", "origin", base.sha]);
    } catch (error) {
      return {
        files: null,
        reason: `fetching ${base.sha} failed: ${error.message}`,
      };
    }
    return diffChanges(git, base.sha, "HEAD", `${base.reason} at ${base.sha}`);
  }
  return {
    files: null,
    reason: `${eventName || "an unknown"} event selects every leg`,
  };
};

const describe = (suite, scope) => {
  if (scope.trigger) {
    return `${suite}: macOS and Windows legs selected by ${scope.trigger.file} (${scope.trigger.glob})`;
  }
  return scope.platform
    ? `${suite}: macOS and Windows legs selected because the change list is unknown`
    : `${suite}: Ubuntu leg only; no changed file is a ${suite} platform input`;
};

const describeLane = (label, scope, selected, unselected) => {
  if (scope.trigger) {
    return `${label}: ${selected} selected by ${scope.trigger.file} (${scope.trigger.glob})`;
  }
  return scope.platform
    ? `${label}: ${selected} selected because the change list is unknown`
    : `${label}: ${unselected} only; no changed file is a ${label} input`;
};

export const run = async ({
  args = cliArgs(),
  env = process.env,
  list = listChangedFiles,
} = {}) => {
  if (args.length !== 0) {
    throw new Error(
      "Usage: node scripts/ci-platform-scope.mjs (reads GITHUB_* and writes GITHUB_OUTPUT)",
    );
  }
  const changes = await list({ eventName: env.GITHUB_EVENT_NAME, env });
  const selection = selectMatrices(changes.files, changes.workflow ?? null);
  const lines = [
    `Change list: ${changes.reason}`,
    changes.files === null
      ? "Changed files: unknown"
      : `Changed files: ${changes.files.length}`,
    describe("backend", selection.backend),
    describe("frontend", selection.frontend),
    describeLane(
      "dev scripts",
      selection.devWindows,
      "the Windows ARM64 lane",
      "an ubuntu-slim placeholder",
    ),
    describeLane(
      "release",
      selection.release,
      "the snapshot build and Windows ARM64 smoke",
      "an ubuntu-slim placeholder",
    ),
  ];
  console.log(lines.join("\n"));
  const outputs = [
    `backend-matrix=${JSON.stringify(selection.backend.matrix)}`,
    `frontend-matrix=${JSON.stringify(selection.frontend.matrix)}`,
    `dev-windows-matrix=${JSON.stringify(selection.devWindows.matrix)}`,
    `release-matrix=${JSON.stringify(selection.release.matrix)}`,
  ];
  if (env.GITHUB_OUTPUT)
    appendFileSync(env.GITHUB_OUTPUT, `${outputs.join("\n")}\n`);
  if (env.GITHUB_STEP_SUMMARY) {
    appendFileSync(
      env.GITHUB_STEP_SUMMARY,
      `## Platform test scope\n\n${lines.map((line) => `- ${line}`).join("\n")}\n`,
    );
  }
  return selection;
};

if (isMainModule(import.meta.url)) {
  run().catch((error) => {
    console.error(`::error::${error.message}`);
    process.exitCode = 1;
  });
}
