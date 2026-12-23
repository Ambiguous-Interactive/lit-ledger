#!/usr/bin/env node
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import {
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  CI_WORKFLOW_PATH,
  LINUX_LEG,
  PLATFORM_LEGS,
  SUITE_JOB_IDS,
  findVerifiedPushBase,
  listChangedFiles,
  run,
  selectMatrices,
  workflowSlice,
} from "./ci-platform-scope.mjs";

const repoRoot = join(dirname(fileURLToPath(import.meta.url)), "..");

const FULL = { include: [LINUX_LEG, ...PLATFORM_LEGS] };
const LINUX_ONLY = { include: [LINUX_LEG] };

const legs = (selection) => ({
  backend: selection.backend.matrix,
  frontend: selection.frontend.matrix,
});

const DEV_WINDOWS_SELECTED = { include: [{ os: "windows-11-arm" }] };
const DEV_WINDOWS_PLACEHOLDER = { include: [{ os: "ubuntu-slim" }] };
const RELEASE_SELECTED = {
  include: [{ snapshotOs: "ubuntu-latest", smokeOs: "windows-11-arm" }],
};
const RELEASE_PLACEHOLDER = {
  include: [{ snapshotOs: "ubuntu-slim", smokeOs: "ubuntu-slim" }],
};

const allScopes = (selection) => ({
  backend: selection.backend.matrix,
  frontend: selection.frontend.matrix,
  devWindows: selection.devWindows.matrix,
  release: selection.release.matrix,
  releaseSmoke: selection.releaseSmoke.matrix,
});

test("the full inventory is the four legs CI Success has always required", () => {
  assert.deepEqual(
    FULL.include.map(({ os, shard }) => `${os}:${shard}`).sort(),
    [
      "macos-latest:1/1",
      "ubuntu-latest:1/1",
      "windows-latest:1/2",
      "windows-latest:2/2",
    ],
  );
});

test("selects platform legs only for the suites a change can affect", () => {
  const cases = [
    {
      name: "docs-only",
      files: [
        "README.md",
        "PLAN.md",
        "progress/session-347-x.md",
        "docs/adr/0011.md",
      ],
      backend: LINUX_ONLY,
      frontend: LINUX_ONLY,
    },
    {
      name: "Linux-only: mobile app, devcontainer, other workflows, shell scripts",
      files: [
        "apps/mobile/src/screens/Library.tsx",
        ".devcontainer/Dockerfile",
        ".github/workflows/mobile-e2e.yml",
        "scripts/dev.sh",
        "Makefile",
        ".llm/skills/ci-single-gate/SKILL.md",
      ],
      backend: LINUX_ONLY,
      frontend: LINUX_ONLY,
    },
    {
      name: "an empty diff",
      files: [],
      backend: LINUX_ONLY,
      frontend: LINUX_ONLY,
    },
    {
      name: "Go source",
      files: ["internal/api/router.go"],
      backend: FULL,
      frontend: LINUX_ONLY,
    },
    {
      name: "a root Go file",
      files: ["frontend.go"],
      backend: FULL,
      frontend: LINUX_ONLY,
    },
    {
      name: "a migration",
      files: ["internal/db/migrations/040_x.sql"],
      backend: FULL,
      frontend: LINUX_ONLY,
    },
    {
      name: "the Go module",
      files: ["go.sum"],
      backend: FULL,
      frontend: LINUX_ONLY,
    },
    {
      name: "the OpenAPI spec",
      files: ["docs/openapi.yaml"],
      backend: FULL,
      frontend: LINUX_ONLY,
    },
    {
      name: "web source",
      files: ["web/src/App.tsx"],
      backend: LINUX_ONLY,
      frontend: FULL,
    },
    {
      name: "a web test config",
      files: ["web/tsconfig.test.json"],
      backend: LINUX_ONLY,
      frontend: FULL,
    },
    {
      name: "Playwright specs and web docs, which only Linux jobs read",
      files: [
        "web/e2e/compose/oidc-sign-in.spec.ts",
        "web/playwright.config.ts",
        "web/README.md",
      ],
      backend: LINUX_ONLY,
      frontend: LINUX_ONLY,
    },
    {
      name: "a shared package",
      files: ["packages/domain/src/index.ts"],
      backend: LINUX_ONLY,
      frontend: FULL,
    },
    {
      name: "the lockfile",
      files: ["package-lock.json"],
      backend: LINUX_ONLY,
      frontend: FULL,
    },
    {
      name: "a workspace manifest",
      files: ["apps/mobile/package.json"],
      backend: LINUX_ONLY,
      frontend: FULL,
    },
    {
      name: "the TypeScript wrapper",
      files: ["scripts/tsc.mjs"],
      backend: LINUX_ONLY,
      frontend: FULL,
    },
    {
      name: "the event topics both suites read",
      files: ["internal/services/eventbus/topics.go"],
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "a fixture both suites read",
      files: ["testdata/metadata-candidate-identity.json"],
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "the CI workflow without its text",
      files: [".github/workflows/ci.yml"],
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "the npm setup action",
      files: [".github/actions/setup-npm/action.yml"],
      backend: LINUX_ONLY,
      frontend: FULL,
    },
    {
      name: "actions the test legs do not use",
      files: [
        ".github/actions/download-frontend-assets/action.yml",
        ".github/actions/require-single-artifact-id/action.yml",
      ],
      backend: LINUX_ONLY,
      frontend: LINUX_ONLY,
    },
    {
      name: "line-ending policy",
      files: [".gitattributes"],
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "this selector",
      files: ["scripts/ci-platform-scope.mjs"],
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "an unknown change list",
      files: null,
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "one platform input among docs",
      files: ["README.md", "progress/x.md", "web/src/lib/api.ts"],
      backend: LINUX_ONLY,
      frontend: FULL,
    },
  ];
  for (const { name, files, backend, frontend } of cases) {
    assert.deepEqual(legs(selectMatrices(files)), { backend, frontend }, name);
  }
});

test("selects the Windows ARM64 lane and release snapshot only for their own inputs", () => {
  const cases = [
    {
      name: "docs-only",
      files: ["README.md", "PLAN.md", "progress/session-348-x.md"],
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "an empty diff",
      files: [],
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "frontend-only and Linux-infra changes",
      files: [
        "web/src/lib/api.ts",
        "Makefile",
        ".devcontainer/on-create.sh",
        ".github/workflows/mobile-e2e.yml",
      ],
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_PLACEHOLDER,
    },
    {
      // The build job cross-compiles five Go targets on every event, so a
      // Go-only change cannot break packaging verification; #314 scopes
      // routine snapshots to packaging inputs.
      name: "a Go-only change runs neither lane",
      files: ["internal/api/router.go", "go.mod"],
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "the dev launcher script",
      files: ["scripts/dev.ps1"],
      devWindows: DEV_WINDOWS_SELECTED,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "the dev.ps1 tests",
      files: ["scripts/dev.ps1.test.ps1"],
      devWindows: DEV_WINDOWS_SELECTED,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "the workspace recovery fixture",
      files: ["scripts/test-windows-workspace-recovery.ps1"],
      devWindows: DEV_WINDOWS_SELECTED,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "the clean-node-modules helper the recovery fixture copies",
      files: ["scripts/clean-node-modules.ps1"],
      devWindows: DEV_WINDOWS_SELECTED,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "the goreleaser packaging definition",
      files: [".goreleaser.yml"],
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_SELECTED,
    },
    {
      name: "the Windows archive verification",
      files: ["scripts/verify-windows-release-archives.sh"],
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_SELECTED,
    },
    {
      name: "the release smoke script and its tests",
      files: [
        "scripts/smoke-release-binary.ps1",
        "scripts/smoke-release-binary.test.ps1",
      ],
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_SELECTED,
    },
    {
      name: "the frontend asset download action the release job runs",
      files: [".github/actions/download-frontend-assets/action.yml"],
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_SELECTED,
    },
    {
      name: "line-ending policy and the selector",
      files: [".gitattributes", "scripts/ci-platform-scope.mjs"],
      devWindows: DEV_WINDOWS_SELECTED,
      release: RELEASE_SELECTED,
    },
    {
      name: "an unknown change list selects every lane",
      files: null,
      devWindows: DEV_WINDOWS_SELECTED,
      release: RELEASE_SELECTED,
    },
  ];
  for (const { name, files, devWindows, release } of cases) {
    const selection = selectMatrices(files);
    assert.deepEqual(selection.devWindows.matrix, devWindows, name);
    assert.deepEqual(selection.release.matrix, release, name);
    // The smoke job must never select without the snapshot that builds its
    // artifact, so both release jobs share one selection.
    assert.deepEqual(selection.releaseSmoke.matrix, release, name);
  }
});

test("reports the input that selected the Windows ARM64 lane and the release snapshot", () => {
  const selection = selectMatrices(["README.md", ".goreleaser.yml"]);
  assert.deepEqual(selection.release.trigger, {
    file: ".goreleaser.yml",
    glob: ".goreleaser.yml",
  });
  assert.equal(selection.release.platform, true);
  assert.equal(selection.devWindows.platform, false);
  const devSelection = selectMatrices(["scripts/dev.ps1"]);
  assert.deepEqual(devSelection.devWindows.trigger, {
    file: "scripts/dev.ps1",
    glob: "scripts/dev.ps1",
  });
  assert.equal(devSelection.release.platform, false);
});

// Every non-Go repository file that `go test` opened in the session 347
// strace capture of the Linux suite.
const BACKEND_OBSERVED_READS = [
  ".github/workflows/ci.yml",
  ".llm/context.md",
  ".llm/skills/go-sqlite-operations/SKILL.md",
  ".llm/skills/library-data-model/SKILL.md",
  "cmd/generate-settings-registry/testdata/golden.ts",
  "docker/Dockerfile.supervisor",
  "docker/docker-compose.dependencies.yml",
  "docker/docker-compose.dev-deps.yml",
  "docker/docker-compose.yml",
  "docs/openapi.yaml",
  "docs/permissions/permission-matrix.yaml",
  "docs/permissions/route-classification.yaml",
  "go.mod",
  "go.sum",
  "internal/api/testdata/openapi-undocumented-routes.txt",
  "internal/db/migrations/001_initial.sql",
  "internal/metadata/querynorm/testdata/cases.json",
  "internal/services/testdata/sample.epub",
  "scripts/lib/otel-bundled-env.sh",
  "scripts/tools/registry.json",
  "testdata/metadata-candidate-identity.json",
  "testdata/metadata-matching-evaluation.json",
  "web/dist/index.html",
];

// Every repository file outside web/src/ and packages/ that the frontend
// matrix steps opened in the same capture, and one source file.
const FRONTEND_OBSERVED_READS = [
  ".npmrc",
  "apps/mobile/package.json",
  "internal/services/eventbus/topics.go",
  "package.json",
  "scripts/tsc.mjs",
  "testdata/metadata-candidate-identity.json",
  "testdata/metadata-matching-evaluation.json",
  "web/.oxlintrc.json",
  "web/eslint-rules/dashboard-density-caps.js",
  "web/eslint.config.js",
  "web/package.json",
  "web/public/icons.svg",
  "web/src/lib/candidates.ts",
  "web/tsconfig.app.json",
  "web/tsconfig.json",
  "web/tsconfig.node.json",
  "web/tsconfig.test.json",
  "web/vite.config.ts",
  "web/vitest.config.ts",
];

test("every file the traced suites read selects that suite's platform legs", () => {
  for (const file of BACKEND_OBSERVED_READS) {
    assert.equal(selectMatrices([file]).backend.platform, true, file);
  }
  for (const file of FRONTEND_OBSERVED_READS) {
    assert.equal(selectMatrices([file]).frontend.platform, true, file);
  }
});

const WORKFLOW = `name: CI
env:
  FORCE_JAVASCRIPT_ACTIONS_TO_NODE24: "true"

jobs:
  lint-llm:
    runs-on: ubuntu-latest
    steps:
      - run: make lint-llm-instructions

  platform-scope:
    runs-on: ubuntu-slim
    steps:
      - run: node scripts/ci-platform-scope.mjs

  test-backend:
    needs: platform-scope
    runs-on: \${{ matrix.os }}
    steps:
      - run: go test ./...

  test-frontend:
    needs: platform-scope
    runs-on: \${{ matrix.os }}
    steps:
      - run: npm test

  frontend-assets:
    runs-on: ubuntu-latest
    steps:
      - run: bash scripts/build-frontend-assets.sh

  dev-script-reliability-windows:
    needs: platform-scope
    runs-on: \${{ matrix.os }}
    strategy:
      fail-fast: false
      matrix: \${{ fromJSON(needs.platform-scope.outputs.dev-windows-matrix) }}
    steps:
      - run: echo "scope=\${{ matrix.os }}"

  release-snapshot:
    needs: [frontend-assets, platform-scope]
    runs-on: \${{ matrix.snapshotOs }}
    strategy:
      fail-fast: false
      matrix: \${{ fromJSON(needs.platform-scope.outputs.release-matrix) }}
    steps:
      - run: echo "scope=\${{ matrix.snapshotOs }}"

  smoke-windows-arm64:
    needs: [platform-scope, release-snapshot]
    runs-on: \${{ matrix.smokeOs }}
    strategy:
      fail-fast: false
      matrix: \${{ fromJSON(needs.platform-scope.outputs.release-matrix) }}
    steps:
      - run: echo "scope=\${{ matrix.smokeOs }}"
`;

const ciChange = (head, base = WORKFLOW) =>
  legs(selectMatrices([CI_WORKFLOW_PATH], { base, head }));

test("a ci.yml change selects only the suites whose header or job changed", () => {
  const cases = [
    {
      name: "another job",
      head: WORKFLOW.replace(
        "make lint-llm-instructions",
        "make lint-skill-sizes",
      ),
      backend: LINUX_ONLY,
      frontend: LINUX_ONLY,
    },
    {
      name: "the backend job",
      head: WORKFLOW.replace("go test ./...", "go test -short ./..."),
      backend: FULL,
      frontend: LINUX_ONLY,
    },
    {
      name: "the frontend job",
      head: WORKFLOW.replace("npm test", "npm run test:ci"),
      backend: LINUX_ONLY,
      frontend: FULL,
    },
    {
      name: "the selector job",
      head: WORKFLOW.replace(
        "ci-platform-scope.mjs",
        "ci-platform-scope.mjs --all",
      ),
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "the workflow env",
      head: WORKFLOW.replace('"true"', '"false"'),
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "a removed suite job",
      head: WORKFLOW.replace("  test-backend:", "  test-backend-renamed:"),
      backend: FULL,
      frontend: LINUX_ONLY,
    },
    {
      name: "a top-level key after the jobs",
      head: `${WORKFLOW}defaults:\n  run:\n    shell: bash\n`,
      backend: FULL,
      frontend: FULL,
    },
    {
      name: "a column-0 comment inside another job",
      head: WORKFLOW.replace(
        "  platform-scope:",
        "# lint-llm stays fast\n  platform-scope:",
      ),
      backend: LINUX_ONLY,
      frontend: LINUX_ONLY,
    },
    {
      name: "a suite job that also needs another job",
      head: WORKFLOW.replace(
        "    needs: platform-scope\n    runs-on: \${{ matrix.os }}\n    steps:\n      - run: go test",
        "    needs: [platform-scope, lint-llm]\n    runs-on: \${{ matrix.os }}\n    steps:\n      - run: go test",
      ),
      backend: FULL,
      frontend: LINUX_ONLY,
    },
    { name: "a deleted workflow", head: null, backend: FULL, frontend: FULL },
    {
      name: "CRLF line endings",
      head: WORKFLOW.replace(/\n/g, "\r\n"),
      backend: LINUX_ONLY,
      frontend: LINUX_ONLY,
    },
  ];
  for (const { name, head, backend, frontend } of cases) {
    assert.deepEqual(ciChange(head), { backend, frontend }, name);
  }
});

test("a workflow whose jobs cannot be told apart counts as changed", () => {
  assert.equal(
    workflowSlice(WORKFLOW.replace("jobs:", "jobs: {}"), "test-backend"),
    null,
  );
  assert.equal(
    workflowSlice(
      `${WORKFLOW}  test-backend:\n    runs-on: ubuntu-latest\n`,
      "test-backend",
    ),
    null,
  );
  assert.equal(workflowSlice(undefined, "test-backend"), null);
});

test("a lane change selects only its own suite", () => {
  const cases = [
    {
      name: "the Windows ARM64 lane placeholder step",
      head: WORKFLOW.replace(
        'echo "scope=${{ matrix.os }}"',
        'echo "lane=${{ matrix.os }}"',
      ),
      devWindows: DEV_WINDOWS_SELECTED,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "the goreleaser build step",
      head: WORKFLOW.replace(
        'echo "scope=${{ matrix.snapshotOs }}"',
        'echo "build=${{ matrix.snapshotOs }}"',
      ),
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_SELECTED,
    },
    {
      name: "the smoke steps",
      head: WORKFLOW.replace(
        'echo "scope=${{ matrix.smokeOs }}"',
        'echo "smoke=${{ matrix.smokeOs }}"',
      ),
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_SELECTED,
    },
    {
      name: "the frontend assets the release job downloads",
      head: WORKFLOW.replace(
        "bash scripts/build-frontend-assets.sh",
        "bash scripts/build-frontend-assets.sh --debug",
      ),
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_SELECTED,
    },
    {
      name: "an unrelated job stays out of every new slice",
      head: WORKFLOW.replace(
        "make lint-llm-instructions",
        "make lint-skill-sizes",
      ),
      devWindows: DEV_WINDOWS_PLACEHOLDER,
      release: RELEASE_PLACEHOLDER,
    },
    {
      name: "a deleted workflow",
      head: null,
      devWindows: DEV_WINDOWS_SELECTED,
      release: RELEASE_SELECTED,
    },
  ];
  for (const { name, head, devWindows, release } of cases) {
    const selection = selectMatrices([CI_WORKFLOW_PATH], {
      base: WORKFLOW,
      head,
    });
    assert.deepEqual(selection.devWindows.matrix, devWindows, name);
    assert.deepEqual(selection.release.matrix, release, name);
    assert.deepEqual(selection.releaseSmoke.matrix, release, name);
  }
});

test("every new suite job needs the selector through one exact form", () => {
  // The exact needs forms keep every slice parseable, so selection stays
  // input-driven on any ci.yml edit.
  for (const jobId of [
    "dev-script-reliability-windows",
    "release-snapshot",
    "smoke-windows-arm64",
  ]) {
    assert.notEqual(workflowSlice(WORKFLOW, jobId), null, jobId);
  }

  // A needs form the selector does not recognize makes the slice unsound, so
  // it must count as changed (fail open) for that suite only.
  const cases = [
    {
      name: "the Windows lane needs more than the selector",
      head: WORKFLOW.replace(
        "  dev-script-reliability-windows:\n    needs: platform-scope",
        "  dev-script-reliability-windows:\n    needs: [platform-scope, frontend-assets]",
      ),
      devWindows: true,
      release: false,
    },
    {
      name: "the release job drops the selector",
      head: WORKFLOW.replace(
        "    needs: [frontend-assets, platform-scope]",
        "    needs: [frontend-assets]",
      ),
      devWindows: false,
      release: true,
    },
    {
      name: "the smoke job drops the selector",
      head: WORKFLOW.replace(
        "  smoke-windows-arm64:\n    needs: [platform-scope, release-snapshot]",
        "  smoke-windows-arm64:\n    needs: release-snapshot",
      ),
      devWindows: false,
      release: true,
    },
    {
      name: "the smoke job drops the snapshot it downloads from",
      head: WORKFLOW.replace(
        "  smoke-windows-arm64:\n    needs: [platform-scope, release-snapshot]",
        "  smoke-windows-arm64:\n    needs: platform-scope",
      ),
      devWindows: false,
      release: true,
    },
  ];
  for (const { name, head, devWindows, release } of cases) {
    const selection = selectMatrices([CI_WORKFLOW_PATH], {
      base: WORKFLOW,
      head,
    });
    assert.equal(selection.devWindows.platform, devWindows, name);
    assert.equal(selection.release.platform, release, name);
    assert.equal(selection.releaseSmoke.platform, release, name);
  }
});

test("ci.yml defines the selector job and both suite jobs where the selector looks", () => {
  const text = readFileSync(join(repoRoot, CI_WORKFLOW_PATH), "utf8");
  for (const jobId of Object.values(SUITE_JOB_IDS)) {
    const slice = workflowSlice(text, jobId);
    assert.notEqual(slice, null, jobId);
    assert.match(slice, new RegExp(`^  ${jobId}:$`, "m"));
    assert.match(slice, /^ {2}platform-scope:$/m);
    assert.match(slice, /^permissions:$/m);
  }
});

const jobBlock = (text, jobId) => {
  const lines = text.split("\n");
  const start = lines.indexOf(`  ${jobId}:`);
  assert.notEqual(start, -1, jobId);
  const end = lines.findIndex(
    (line, index) => index > start && /^ {0,2}[A-Za-z0-9_-]+:/.test(line),
  );
  return lines
    .slice(start, end === -1 ? undefined : end)
    .filter((line) => !line.trimStart().startsWith("#"))
    .join("\n");
};

test("every script and local action a suite job runs is one of its inputs", () => {
  const text = readFileSync(join(repoRoot, CI_WORKFLOW_PATH), "utf8");
  for (const [suite, jobId] of Object.entries(SUITE_JOB_IDS)) {
    // Both release jobs verify against the shared release input set.
    const scopeKey =
      suite === "releaseSnapshot" || suite === "releaseSmoke"
        ? "release"
        : suite;
    const block = jobBlock(text, jobId);
    const references = [
      ...[...block.matchAll(/\bscripts\/[\w./-]+/g)].map(([path]) => path),
      ...[...block.matchAll(/uses:\s*\.\/(\.github\/actions\/[\w-]+)/g)].map(
        ([, path]) => `${path}/action.yml`,
      ),
    ];
    assert.ok(references.length > 0, `${jobId} runs no repository file`);
    for (const reference of references) {
      assert.equal(
        selectMatrices([reference])[scopeKey].platform,
        true,
        `${jobId} runs ${reference}, which must be a ${scopeKey} platform input`,
      );
    }
  }
});

test("reports the file and input that selected the platform legs", () => {
  const selection = selectMatrices(["README.md", "internal/db/db.go"]);
  assert.deepEqual(selection.backend.trigger, {
    file: "internal/db/db.go",
    glob: "**/*.go",
  });
  assert.equal(selection.frontend.trigger, null);
});

test("glob segments do not cross directories", () => {
  assert.equal(
    selectMatrices(["apps/mobile/src/package.json"]).frontend.platform,
    false,
  );
  assert.equal(
    selectMatrices(["docs/openapi.yaml.bak"]).backend.platform,
    false,
  );
  assert.equal(selectMatrices(["webapp/src/x.ts"]).frontend.platform, false);
});

test("rejects a change list that is neither an array nor null", () => {
  assert.throws(() => selectMatrices(undefined), TypeError);
  assert.throws(() => selectMatrices("README.md"), TypeError);
});

const runGitIn = (cwd) => (args) =>
  execFileSync("git", args, {
    cwd,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  });

const withRepo = (fn) => async () => {
  const dir = mkdtempSync(join(tmpdir(), "ci-platform-scope-"));
  const git = runGitIn(dir);
  const write = (file, text) => {
    mkdirSync(dirname(join(dir, file)), { recursive: true });
    writeFileSync(join(dir, file), text);
  };
  const commit = (message) => {
    git(["add", "-A"]);
    git([
      "-c",
      "user.name=t",
      "-c",
      "user.email=t@example.invalid",
      "commit",
      "-q",
      "--allow-empty",
      "-m",
      message,
    ]);
    return git(["rev-parse", "HEAD"]).trim();
  };
  try {
    git(["init", "-q", "-b", "main"]);
    await fn({ git, write, commit });
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
};

test(
  "pull requests diff the test merge commit against its base parent",
  withRepo(async ({ git, write, commit }) => {
    write("README.md", "base\n");
    write("internal/db/db.go", "package db\n");
    write(CI_WORKFLOW_PATH, WORKFLOW);
    commit("base");
    git(["switch", "-q", "-c", "feature"]);
    write("web/src/App.tsx", "export {};\n");
    write(
      CI_WORKFLOW_PATH,
      WORKFLOW.replace("make lint-llm-instructions", "make lint-skill-sizes"),
    );
    git(["rm", "-q", "internal/db/db.go"]);
    commit("feature");
    git(["switch", "-q", "main"]);
    write("PLAN.md", "moved on\n");
    const baseTip = commit("main moved");
    git([
      "-c",
      "user.name=t",
      "-c",
      "user.email=t@example.invalid",
      "merge",
      "-q",
      "--no-ff",
      "-m",
      "merge",
      "feature",
    ]);

    const changes = await listChangedFiles({
      eventName: "pull_request",
      env: {},
      git,
    });
    assert.deepEqual(changes.files.sort(), [
      CI_WORKFLOW_PATH,
      "internal/db/db.go",
      "web/src/App.tsx",
    ]);
    assert.match(changes.reason, new RegExp(baseTip));
    assert.equal(changes.workflow.base, WORKFLOW);
    assert.match(changes.workflow.head, /make lint-skill-sizes/);
    assert.deepEqual(legs(selectMatrices(changes.files, changes.workflow)), {
      backend: FULL,
      frontend: FULL,
    });
  }),
);

test(
  "a pull request checkout that is not a merge commit selects every leg",
  withRepo(async ({ git, write, commit }) => {
    write("README.md", "x\n");
    commit("only");
    const changes = await listChangedFiles({
      eventName: "pull_request",
      env: {},
      git,
    });
    assert.equal(changes.files, null);
  }),
);

test(
  "pushes diff against the last commit whose CI push run succeeded",
  withRepo(async ({ git, write, commit }) => {
    write("internal/db/db.go", "package db\n");
    const verified = commit("verified");
    write("internal/db/db.go", "package db // changed\n");
    commit("cancelled run");
    write("README.md", "docs\n");
    commit("head");
    const fetched = [];
    const gitWithoutNetwork = (args) => {
      if (args[0] === "fetch") {
        fetched.push(args.at(-1));
        return "";
      }
      return git(args);
    };
    const changes = await listChangedFiles({
      eventName: "push",
      env: { PUSH_BEFORE_SHA: "a".repeat(40) },
      git: gitWithoutNetwork,
      findPushBase: async () => ({
        sha: verified,
        reason: "last successful CI push run 7",
      }),
    });
    assert.deepEqual(fetched, [verified]);
    assert.deepEqual(changes.files.sort(), ["README.md", "internal/db/db.go"]);
    assert.deepEqual(legs(selectMatrices(changes.files)), {
      backend: FULL,
      frontend: LINUX_ONLY,
    });
  }),
);

test("pushes select every leg when no verified base can be used", async () => {
  const neverGit = () => assert.fail("git must not run");
  const created = await listChangedFiles({
    eventName: "push",
    env: { PUSH_BEFORE_SHA: "0".repeat(40) },
    git: neverGit,
    findPushBase: async () => assert.fail("the API must not be queried"),
  });
  assert.equal(created.files, null);

  const unverified = await listChangedFiles({
    eventName: "push",
    env: { PUSH_BEFORE_SHA: "a".repeat(40) },
    git: neverGit,
    findPushBase: async () => ({
      sha: null,
      reason: "no successful CI push run on main",
    }),
  });
  assert.deepEqual(unverified, {
    files: null,
    reason: "no successful CI push run on main",
  });

  const unfetchable = await listChangedFiles({
    eventName: "push",
    env: { PUSH_BEFORE_SHA: "a".repeat(40) },
    git: (args) => {
      if (args[0] === "fetch") throw new Error("not our ref");
      return assert.fail(`unexpected git ${args[0]}`);
    },
    findPushBase: async () => ({ sha: "b".repeat(40), reason: "run 1" }),
  });
  assert.equal(unfetchable.files, null);
  assert.match(unfetchable.reason, /not our ref/);
});

test("merge groups and unknown events select every leg", async () => {
  for (const eventName of ["merge_group", "workflow_dispatch", undefined]) {
    const changes = await listChangedFiles({
      eventName,
      env: {},
      git: () => assert.fail("git must not run"),
    });
    assert.equal(changes.files, null, String(eventName));
  }
});

const apiEnv = {
  GITHUB_API_URL: "https://api.github.test",
  GITHUB_REPOSITORY: "owner/repo",
  GITHUB_REF_NAME: "main",
  GITHUB_RUN_ID: "100",
  GH_TOKEN: "token",
};

const jsonResponse = (status, body) => ({
  ok: status < 300,
  status,
  json: async () => body,
});

test("the verified push base is the newest other successful run with a commit SHA", async () => {
  const requests = [];
  const base = await findVerifiedPushBase({
    env: apiEnv,
    fetchImpl: async (url, init) => {
      requests.push({ url, init });
      return jsonResponse(200, {
        workflow_runs: [
          { id: 100, conclusion: "success", head_sha: "c".repeat(40) },
          { id: 99, conclusion: "failure", head_sha: "d".repeat(40) },
          { id: 98, conclusion: "success", head_sha: "not-a-sha" },
          { id: 97, conclusion: "success", head_sha: "e".repeat(40) },
        ],
      });
    },
  });
  assert.deepEqual(base, {
    sha: "e".repeat(40),
    reason: "last successful CI push run 97",
  });
  const url = new URL(requests[0].url);
  assert.equal(url.pathname, "/repos/owner/repo/actions/workflows/ci.yml/runs");
  assert.equal(url.searchParams.get("branch"), "main");
  assert.equal(url.searchParams.get("event"), "push");
  assert.equal(url.searchParams.get("status"), "success");
  assert.equal(requests[0].init.headers.Authorization, "Bearer token");
});

test("the verified push base is unknown when the run query cannot answer", async () => {
  const cases = [
    {
      name: "no token",
      env: { ...apiEnv, GH_TOKEN: "" },
      fetchImpl: async () => assert.fail("no request"),
    },
    {
      name: "HTTP error",
      env: apiEnv,
      fetchImpl: async () => jsonResponse(403, {}),
    },
    {
      name: "network error",
      env: apiEnv,
      fetchImpl: async () => {
        throw new Error("offline");
      },
    },
    {
      name: "no runs",
      env: apiEnv,
      fetchImpl: async () => jsonResponse(200, { workflow_runs: [] }),
    },
  ];
  for (const { name, env, fetchImpl } of cases) {
    const base = await findVerifiedPushBase({ env, fetchImpl });
    assert.equal(base.sha, null, name);
    assert.equal(typeof base.reason, "string", name);
  }
});

test("run writes both matrices as step outputs and a summary", async () => {
  const dir = mkdtempSync(join(tmpdir(), "ci-platform-scope-out-"));
  const output = join(dir, "output");
  const summary = join(dir, "summary");
  writeFileSync(output, "");
  try {
    const originalLog = console.log;
    console.log = () => {};
    try {
      await run({
        args: [],
        env: {
          GITHUB_EVENT_NAME: "pull_request",
          GITHUB_OUTPUT: output,
          GITHUB_STEP_SUMMARY: summary,
        },
        list: async ({ eventName }) => {
          assert.equal(eventName, "pull_request");
          return { files: ["web/src/App.tsx"], reason: "fixture" };
        },
      });
    } finally {
      console.log = originalLog;
    }
    const outputs = Object.fromEntries(
      readFileSync(output, "utf8")
        .trim()
        .split("\n")
        .map((line) => [
          line.slice(0, line.indexOf("=")),
          JSON.parse(line.slice(line.indexOf("=") + 1)),
        ]),
    );
    assert.deepEqual(outputs, {
      "backend-matrix": LINUX_ONLY,
      "frontend-matrix": FULL,
      "dev-windows-matrix": DEV_WINDOWS_PLACEHOLDER,
      "release-matrix": RELEASE_PLACEHOLDER,
    });
    assert.match(
      readFileSync(summary, "utf8"),
      /frontend: macOS and Windows legs selected by web\/src\/App\.tsx/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("run rejects arguments", async () => {
  await assert.rejects(
    run({
      args: ["--all"],
      env: {},
      list: async () => assert.fail("no listing"),
    }),
    /Usage/,
  );
});
