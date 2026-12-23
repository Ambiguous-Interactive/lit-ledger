#!/usr/bin/env node
// Tests for scripts/check-licenses.mjs.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  GO_PACKAGES,
  GO_TARGETS,
  NO_LICENSE,
  PROJECT_LICENSE_TEXTS,
  collectAndroid,
  collectProject,
  evaluateInventory,
  evaluateProject,
  filterPodsByLock,
  goPackagesFromReports,
  gradleDependencyReportPackages,
  isLicenseAllowed,
  mavenLicenseId,
  parentPomPath,
  mergePodCollections,
  npmPackagesFromTree,
  parseGoLicensesCsv,
  podfileLockPackages,
  podspecLicense,
  podspecPathsFromReactNativeConfig,
  reactNativeConfigPodspecs,
  renderReport,
  validatePolicy,
} from "./check-licenses.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const scriptPath = join(repoRoot, "scripts", "check-licenses.mjs");
const policyPath = join(repoRoot, "scripts", "license-policy.json");

const fixturePolicy = () => ({
  allowed: [
    { id: "MIT" },
    { id: "MIT-0" },
    { id: "Apache-2.0" },
    { id: "BSD-3-Clause" },
    { id: "ISC" },
  ],
  aggregation: [],
  exceptions: [],
  project: { license: "MIT-0", holder: "Fixture Holder" },
});

const fixtureLicenseText = ({
  title = PROJECT_LICENSE_TEXTS["MIT-0"].title,
  copyright = "Copyright (c) 2026 Fixture Holder",
  body = PROJECT_LICENSE_TEXTS["MIT-0"].body,
} = {}) => `${title}\n\n${copyright}\n\n${body}\n`;

const fixtureProject = () => ({
  licenseText: fixtureLicenseText(),
  manifests: [
    { path: "package.json", license: "MIT-0" },
    { path: "web/package.json", license: "MIT-0" },
  ],
});

const npmArtifact = (packages) => ({
  id: "npm:web",
  ecosystem: "npm",
  title: "npm workspace web",
  packages,
});

const iosArtifact = (packages) => ({
  id: "ios",
  ecosystem: "ios",
  title: "iOS (CocoaPods) — official app",
  packages,
  unresolved: [],
  firstParty: [],
});

const androidArtifact = (packages) => ({
  id: "android",
  ecosystem: "android",
  title: "Android (Gradle) — official app",
  packages,
  unresolved: [],
  firstParty: [],
});

const gplFixture = () => ({
  artifacts: [
    npmArtifact([
      { name: "left-pad", version: "1.3.0", license: "MIT" },
      { name: "gpl-widget", version: "2.0.0", license: "GPL-3.0" },
    ]),
  ],
  project: fixtureProject(),
});

test("license expressions pass only when allowed terms cover them", () => {
  const allowed = ["MIT", "Apache-2.0", "BSD-3-Clause", "ISC"];
  for (const [expression, expected] of [
    ["MIT", true],
    ["mit", true],
    ["(MIT OR GPL-3.0)", true],
    ["(GPL-3.0-only OR Apache-2.0)", true],
    ["MIT AND ISC AND BSD-3-Clause", true],
    ["(MIT AND ISC) OR GPL-2.0", true],
    ["GPL-3.0", false],
    ["GPL-3.0-or-later", false],
    ["MIT AND GPL-3.0", false],
    ["(GPL-2.0 OR LGPL-2.1)", false],
    ["MIT AND (GPL-2.0 OR LGPL-2.1)", false],
    ["GPL-2.0 WITH Classpath-exception-2.0", false],
    ["MIT WITH Classpath-exception-2.0", false],
    ["Apache-2.0+", false],
    ["Unknown", false],
    ["SEE LICENSE IN LICENSE.md", false],
    ["MIT OR", false],
    ["(MIT", false],
    ["MIT)", false],
    ["", false],
    [undefined, false],
  ]) {
    assert.equal(
      isLicenseAllowed(expression, allowed),
      expected,
      `expression ${JSON.stringify(expression)}`,
    );
  }
});

test("a GPL-3.0 dependency turns the gate red", () => {
  const result = evaluateInventory(gplFixture(), fixturePolicy());

  assert.equal(result.ok, false);
  assert.deepEqual(
    result.violations.map(({ name, license }) => `${name} ${license}`),
    ["gpl-widget GPL-3.0"],
  );
});

test("a GPL-3.0 Android dependency turns the gate red", () => {
  const result = evaluateInventory(
    {
      artifacts: [
        androidArtifact([
          {
            name: "androidx.core:core",
            version: "1.13.1",
            license: "Apache-2.0",
          },
          {
            name: "com.example:gpl-widget",
            version: "2.0.0",
            license: "GPL-3.0",
          },
        ]),
      ],
      project: fixtureProject(),
    },
    fixturePolicy(),
  );

  assert.equal(result.ok, false);
  assert.deepEqual(
    result.violations.map(
      ({ artifact, name, license }) => `${artifact} ${name} ${license}`,
    ),
    ["android com.example:gpl-widget GPL-3.0"],
  );
});

test("a GPL-3.0 iOS pod turns the gate red", () => {
  const result = evaluateInventory(
    {
      artifacts: [
        iosArtifact([
          { name: "ExpoFileSystem", license: "MIT" },
          { name: "GPLWidget", license: "GPL-3.0" },
        ]),
      ],
      project: fixtureProject(),
    },
    fixturePolicy(),
  );

  assert.equal(result.ok, false);
  assert.deepEqual(
    result.violations.map(
      ({ artifact, name, license }) => `${artifact} ${name} ${license}`,
    ),
    ["ios GPLWidget GPL-3.0"],
  );
});

test("native artifact exceptions cover only their artifact and license", () => {
  const policy = fixturePolicy();
  policy.exceptions.push({
    artifact: "ios",
    package: "GPLWidget",
    license: "GPL-3.0",
    reason: "Fixture: a pod the app builds but never ships in a release.",
  });

  const covered = evaluateInventory(
    {
      artifacts: [iosArtifact([{ name: "GPLWidget", license: "GPL-3.0" }])],
      project: fixtureProject(),
    },
    policy,
  );
  assert.equal(covered.ok, true);
  assert.deepEqual(
    covered.excepted.map(({ name }) => name),
    ["GPLWidget"],
  );

  const elsewhere = evaluateInventory(
    {
      artifacts: [androidArtifact([{ name: "GPLWidget", license: "GPL-3.0" }])],
      project: fixtureProject(),
    },
    policy,
  );
  assert.equal(elsewhere.ok, false);
  assert.deepEqual(
    elsewhere.violations.map(({ artifact, name }) => `${artifact} ${name}`),
    ["android GPLWidget"],
  );
  assert.deepEqual(
    elsewhere.staleExceptions.map(({ artifact }) => artifact),
    ["ios"],
  );

  const stale = evaluateInventory(
    { artifacts: [iosArtifact([])], project: fixtureProject() },
    policy,
  );
  assert.equal(stale.ok, false);
  assert.equal(stale.violations.length, 0);
  assert.deepEqual(
    stale.staleExceptions.map(({ artifact, package: name }) => [
      artifact,
      name,
    ]),
    [["ios", "GPLWidget"]],
  );
});

test("the CLI exits 1 on the GPL-3.0 fixture and 0 without it", (t) => {
  const dir = mkdtempSync(join(tmpdir(), "check-licenses-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const policyFile = join(dir, "policy.json");
  writeFileSync(policyFile, JSON.stringify(fixturePolicy()), "utf8");

  const run = (inventory, name) => {
    const inventoryFile = join(dir, `${name}.inventory.json`);
    const reportFile = join(dir, `${name}.report.md`);
    writeFileSync(inventoryFile, JSON.stringify(inventory), "utf8");
    const child = spawnSync(
      process.execPath,
      [
        scriptPath,
        `--policy=${policyFile}`,
        `--inventory=${inventoryFile}`,
        `--report=${reportFile}`,
      ],
      { encoding: "utf8" },
    );
    return { ...child, report: readFileSync(reportFile, "utf8") };
  };

  const red = run(gplFixture(), "gpl");
  assert.equal(red.status, 1, red.stderr);
  assert.match(red.stdout, /gpl-widget@2\.0\.0 \(GPL-3\.0\)/);
  assert.match(red.report, /gpl-widget/);

  const permissive = gplFixture();
  permissive.artifacts[0].packages.pop();
  const green = run(permissive, "permissive");
  assert.equal(green.status, 0, green.stdout + green.stderr);
  assert.match(green.stdout, /0 violations/);
});

test("an exception with a reason covers only its package and license", () => {
  const policy = fixturePolicy();
  policy.exceptions.push({
    artifact: "npm:web",
    package: "gpl-widget",
    license: "GPL-3.0",
    reason: "Fixture: a build-time tool that never ships in the bundle.",
  });

  const covered = evaluateInventory(gplFixture(), policy);
  assert.equal(covered.ok, true);
  assert.deepEqual(
    covered.excepted.map(({ name }) => name),
    ["gpl-widget"],
  );

  const otherArtifact = gplFixture();
  otherArtifact.artifacts[0].id = "npm:@lit-ledger/mobile";
  const elsewhere = evaluateInventory(otherArtifact, policy);
  assert.equal(elsewhere.ok, false);
  assert.deepEqual(
    elsewhere.violations.map(({ artifact, name }) => `${artifact} ${name}`),
    ["npm:@lit-ledger/mobile gpl-widget"],
  );

  const relicensed = gplFixture();
  relicensed.artifacts[0].packages[1].license = "AGPL-3.0";
  const uncovered = evaluateInventory(relicensed, policy);
  assert.equal(uncovered.ok, false);
  assert.deepEqual(
    uncovered.violations.map(({ name }) => name),
    ["gpl-widget"],
  );
  assert.deepEqual(
    uncovered.staleExceptions.map(({ package: name }) => name),
    ["gpl-widget"],
  );
});

test("an exception that matches nothing fails as stale", () => {
  const policy = fixturePolicy();
  policy.exceptions.push({
    artifact: "go",
    package: "example.com/removed",
    license: "GPL-3.0",
    reason: "Fixture: this module left the dependency graph.",
  });
  const inventory = gplFixture();
  inventory.artifacts[0].packages.pop();

  const result = evaluateInventory(inventory, policy);
  assert.equal(result.ok, false);
  assert.equal(result.violations.length, 0);
  assert.deepEqual(
    result.staleExceptions.map(({ package: name }) => name),
    ["example.com/removed"],
  );
});

test("an android exception on a run without the android artifact is dormant, not stale", () => {
  const policy = fixturePolicy();
  policy.exceptions.push({
    artifact: "android",
    package: "com.example:gpl-widget",
    license: "GPL-3.0",
    reason: "Fixture: an Android coordinate the gradle-report lane judges.",
  });

  // The License Check job collects no android artifact, so the exception
  // cannot match: it reports dormant and the gate stays green.
  const inventory = gplFixture();
  inventory.artifacts[0].packages.pop();
  const dormant = evaluateInventory(inventory, policy, {
    skippedArtifactIds: ["android"],
  });
  assert.equal(dormant.ok, true);
  assert.deepEqual(
    dormant.dormantExceptions.map(({ artifact, package: name }) => [
      artifact,
      name,
    ]),
    [["android", "com.example:gpl-widget"]],
  );
  assert.deepEqual(dormant.staleExceptions, []);
  assert.deepEqual(dormant.excepted, []);
  const report = renderReport(dormant);
  assert.match(
    report,
    /## Dormant exceptions \(artifact not collected this run\)/,
  );
  assert.match(report, /\| android \| com\.example:gpl-widget \| GPL-3\.0 \|/);

  // Without the skip option the same exception still fails the gate as
  // stale: only the knowingly-skipped artifact's exceptions go dormant.
  const strict = evaluateInventory(inventory, policy);
  assert.equal(strict.ok, false);
  assert.deepEqual(
    strict.staleExceptions.map(
      ({ artifact, package: name }) => `${artifact} ${name}`,
    ),
    ["android com.example:gpl-widget"],
  );
  assert.deepEqual(strict.dormantExceptions, []);
});
test("an android exception is still stale when the android artifact is collected without a match", () => {
  const policy = fixturePolicy();
  policy.exceptions.push({
    artifact: "android",
    package: "com.example:gpl-widget",
    license: "GPL-3.0",
    reason: "Fixture: an Android coordinate the gradle-report lane judges.",
  });
  const inventory = {
    artifacts: [
      androidArtifact([
        {
          name: "androidx.core:core",
          version: "1.13.1",
          license: "Apache-2.0",
        },
      ]),
    ],
    project: fixtureProject(),
  };

  const result = evaluateInventory(inventory, policy, {
    skippedArtifactIds: ["android"],
  });
  assert.equal(result.ok, false);
  assert.deepEqual(
    result.staleExceptions.map(
      ({ artifact, package: name }) => `${artifact} ${name}`,
    ),
    ["android com.example:gpl-widget"],
  );
  assert.deepEqual(result.dormantExceptions, []);
});

test("policy validation rejects copyleft allowlists and unexplained exceptions", () => {
  for (const [label, mutate, pattern] of [
    [
      "GPL allowlisted",
      (p) => p.allowed.push({ id: "GPL-3.0-only" }),
      /copyleft/,
    ],
    ["LGPL allowlisted", (p) => p.allowed.push({ id: "LGPL-2.1" }), /copyleft/],
    ["AGPL allowlisted", (p) => p.allowed.push({ id: "AGPL-3.0" }), /copyleft/],
    ...[
      "EPL-2.0",
      "CDDL-1.1",
      "GFDL-1.3-only",
      "MS-RL",
      "CECILL-2.1",
      "CPL-1.0",
      "ODbL-1.0",
      "copyleft-next-0.3.1",
      "MPL-1.1",
      "NPOSL-3.0",
      "NPL-1.1",
      "SPL-1.0",
      "SimPL-2.0",
      "CERN-OHL-S-2.0",
      "CERN-OHL-W-2.0",
      "OSET-PL-2.1",
      "eCos-2.0",
      "LiLiQ-Rplus-1.1",
      "UCL-1.0",
      "OCLC-2.0",
    ].map((id) => [
      `${id} allowlisted`,
      (p) => p.allowed.push({ id, condition: "Fixture: a written condition." }),
      /copyleft/,
    ]),
    [
      "NOASSERTION allowlisted",
      (p) => p.allowed.push({ id: "NOASSERTION" }),
      /NOASSERTION/,
    ],
    [
      "MPL-2.0 without its condition",
      (p) => p.allowed.push({ id: "MPL-2.0" }),
      /written condition/,
    ],
    ["duplicate id", (p) => p.allowed.push({ id: "mit" }), /duplicate/],
    [
      "missing reason",
      (p) =>
        p.exceptions.push({
          artifact: "npm:web",
          package: "x",
          license: "GPL-3.0",
        }),
      /reason/,
    ],
    [
      "one-word reason",
      (p) =>
        p.exceptions.push({
          artifact: "npm:web",
          package: "x",
          license: "GPL-3.0",
          reason: "ok",
        }),
      /reason/,
    ],
    [
      "unknown artifact",
      (p) =>
        p.exceptions.push({
          artifact: "pypi:x",
          package: "x",
          license: "GPL-3.0",
          reason: "Fixture: an ecosystem the gate does not collect.",
        }),
      /artifact/,
    ],
    ["no project", (p) => delete p.project, /policy\.project\.license/],
    [
      "project license without canonical text",
      (p) => (p.project.license = "Apache-2.0"),
      /policy\.project\.license/,
    ],
    [
      "project license off the allowlist",
      (p) => (p.allowed = p.allowed.filter(({ id }) => id !== "MIT-0")),
      /must list the project's own license MIT-0/,
    ],
    [
      "project without holder",
      (p) => (p.project.holder = " "),
      /policy\.project\.holder/,
    ],
  ]) {
    const policy = fixturePolicy();
    mutate(policy);
    const errors = validatePolicy(policy);
    assert.ok(
      errors.some((error) => pattern.test(error)),
      `${label}: ${errors.join("; ")}`,
    );
  }
  assert.deepEqual(validatePolicy(fixturePolicy()), []);
  const mpl = fixturePolicy();
  mpl.allowed.push({
    id: "MPL-2.0",
    condition: "Fixture: only for files used unmodified.",
  });
  assert.deepEqual(validatePolicy(mpl), []);
});

test("a package without a license fails unless an exception names NOASSERTION", () => {
  const inventory = {
    artifacts: [
      npmArtifact([{ name: "mystery", version: "1.0.0" }]),
      {
        id: "go",
        ecosystem: "go",
        title: "Go",
        packages: [{ name: "example.com/mystery", license: "" }],
      },
    ],
    project: fixtureProject(),
  };
  const red = evaluateInventory(inventory, fixturePolicy());
  assert.deepEqual(
    red.violations.map(({ name, license, detail }) => [name, license, detail]),
    [
      ["mystery", NO_LICENSE, "no license declared"],
      ["example.com/mystery", NO_LICENSE, "no license declared"],
    ],
  );

  const policy = fixturePolicy();
  policy.exceptions.push(
    {
      artifact: "npm:web",
      package: "mystery",
      license: NO_LICENSE,
      reason: "Fixture: the author confirmed MIT in an issue.",
    },
    {
      artifact: "go",
      package: "example.com/mystery",
      license: NO_LICENSE,
      reason: "Fixture: the module ships a public-domain notice.",
    },
  );
  assert.equal(evaluateInventory(inventory, policy).ok, true);
});

test("policy errors fail the gate even when every package is allowed", () => {
  const policy = fixturePolicy();
  policy.allowed.push({ id: "GPL-3.0" });
  const inventory = gplFixture();

  const result = evaluateInventory(inventory, policy);
  assert.equal(result.ok, false);
  assert.ok(result.policyErrors.length > 0);
});

test("the committed policy is valid and records the Calibre aggregation", () => {
  const policy = JSON.parse(readFileSync(policyPath, "utf8"));
  assert.deepEqual(validatePolicy(policy), []);
  const calibre = policy.aggregation.find(
    ({ component }) => component === "Calibre",
  );
  assert.ok(calibre, "policy.aggregation must explain Calibre");
  assert.equal(calibre.license, "GPL-3.0");
  assert.deepEqual(policy.project, {
    license: "MIT-0",
    holder: "Ambiguous Interactive",
  });
});

test("the repository declares the project license in LICENSE and every package.json", () => {
  const policy = JSON.parse(readFileSync(policyPath, "utf8"));
  const project = collectProject();
  const paths = project.manifests.map(({ path }) => path);
  for (const path of [
    "package.json",
    "web/package.json",
    "apps/mobile/package.json",
    "packages/api-client/package.json",
    "packages/domain/package.json",
  ]) {
    assert.ok(paths.includes(path), `${path} is not checked: ${paths}`);
  }
  assert.deepEqual(evaluateProject(project, policy.project), []);
});

test("LICENSE and every package.json must declare the project license", () => {
  const mitBody = PROJECT_LICENSE_TEXTS["MIT-0"].body.replace(
    "furnished to do so.",
    "furnished to do so, subject to the following conditions:\n\nThe above copyright notice and this permission notice shall be included in all\ncopies or substantial portions of the Software.",
  );
  for (const [label, mutate, expected] of [
    ["consistent", () => {}, []],
    [
      "a year range without (c)",
      (p) => {
        p.licenseText = fixtureLicenseText({
          copyright: "Copyright 2025-2026 Fixture Holder",
        });
      },
      [],
    ],
    [
      "reflowed lines and CRLF endings",
      (p) => {
        p.licenseText = p.licenseText
          .replaceAll(" ", "\r\n")
          .replaceAll("\n\n", "\n");
      },
      [],
    ],
    [
      "the MIT text",
      (p) => {
        p.licenseText = fixtureLicenseText({
          title: "MIT License",
          body: mitBody,
        });
      },
      [/^LICENSE must be the MIT-0 text/],
    ],
    [
      "an added condition",
      (p) => {
        p.licenseText += "\nThis license does not cover the logo.\n";
      },
      [/^LICENSE must be the MIT-0 text/],
    ],
    [
      "another holder",
      (p) => {
        p.licenseText = fixtureLicenseText({
          copyright: "Copyright (c) 2026 Someone Else",
        });
      },
      [/^LICENSE .*"Copyright \(c\) <year> Fixture Holder"$/],
    ],
    [
      "no copyright line",
      (p) => {
        p.licenseText = fixtureLicenseText({ copyright: "" });
      },
      [/^LICENSE must be the MIT-0 text/],
    ],
    [
      "a package.json without a license",
      (p) => delete p.manifests[1].license,
      [/^web\/package\.json declares no license; set "license": "MIT-0"$/],
    ],
    [
      "a package.json with MIT",
      (p) => (p.manifests[0].license = "MIT"),
      [/^package\.json declares "MIT"; set "license": "MIT-0"$/],
    ],
    [
      "a package.json with the legacy license object",
      (p) => (p.manifests[1].license = { type: "MIT-0" }),
      [/^web\/package\.json declares \{"type":"MIT-0"\}/],
    ],
  ]) {
    const project = fixtureProject();
    mutate(project);
    const errors = evaluateProject(project, fixturePolicy().project);
    assert.equal(errors.length, expected.length, `${label}: ${errors}`);
    expected.forEach((pattern, index) =>
      assert.match(errors[index], pattern, label),
    );
  }
});

test("a project license error fails the gate and the CLI", (t) => {
  const inventory = gplFixture();
  inventory.artifacts[0].packages.pop();
  inventory.project.manifests[1].license = "MIT";
  const result = evaluateInventory(inventory, fixturePolicy());
  assert.equal(result.ok, false);
  assert.equal(result.violations.length, 0);
  assert.equal(result.projectErrors.length, 1);

  const dir = mkdtempSync(join(tmpdir(), "check-licenses-project-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const policyFile = join(dir, "policy.json");
  const inventoryFile = join(dir, "inventory.json");
  const reportFile = join(dir, "report.md");
  writeFileSync(policyFile, JSON.stringify(fixturePolicy()), "utf8");
  writeFileSync(inventoryFile, JSON.stringify(inventory), "utf8");
  const child = spawnSync(
    process.execPath,
    [
      scriptPath,
      `--policy=${policyFile}`,
      `--inventory=${inventoryFile}`,
      `--report=${reportFile}`,
    ],
    { encoding: "utf8" },
  );
  assert.equal(child.status, 1, child.stdout + child.stderr);
  assert.match(
    child.stdout,
    /PROJECT LICENSE web\/package\.json declares "MIT"/,
  );
  assert.match(child.stdout, /1 project license errors/);
  assert.match(readFileSync(reportFile, "utf8"), /## Project license errors/);
});

test("an inventory without the project record cannot be evaluated", () => {
  for (const project of [
    undefined,
    { manifests: [{ path: "package.json" }] },
    { licenseText: "x", manifests: [{ path: "web/package.json" }] },
    { licenseText: "x", manifests: [null] },
  ]) {
    const inventory = gplFixture();
    inventory.project = project;
    assert.throws(
      () => evaluateInventory(inventory, fixturePolicy()),
      /inventory needs a project/,
      JSON.stringify(project),
    );
  }
});

test("go-licenses CSV rows become packages", () => {
  const csv = [
    "github.com/a/b,https://github.com/a/b/blob/v1.0.0/LICENSE,MIT",
    "go.opentelemetry.io/otel,https://github.com/open-telemetry/opentelemetry-go/blob/v1.48.0/LICENSE,Apache-2.0",
    "go.opentelemetry.io/otel,https://github.com/open-telemetry/opentelemetry-go/blob/v1.48.0/LICENSE,BSD-3-Clause",
    "example.com/mystery,Unknown,Unknown",
    "",
  ].join("\n");

  assert.deepEqual(parseGoLicensesCsv(csv), [
    {
      name: "github.com/a/b",
      license: "MIT",
      url: "https://github.com/a/b/blob/v1.0.0/LICENSE",
    },
    {
      name: "go.opentelemetry.io/otel",
      license: "Apache-2.0",
      url: "https://github.com/open-telemetry/opentelemetry-go/blob/v1.48.0/LICENSE",
    },
    {
      name: "go.opentelemetry.io/otel",
      license: "BSD-3-Clause",
      url: "https://github.com/open-telemetry/opentelemetry-go/blob/v1.48.0/LICENSE",
    },
    { name: "example.com/mystery", license: "Unknown", url: "Unknown" },
  ]);
  assert.throws(() => parseGoLicensesCsv("only-one-field\n"), /line 1/);
});

test("go-licenses rows merge into one package per library", () => {
  const otel = "go.opentelemetry.io/otel";
  const { packages, firstParty } = goPackagesFromReports(
    [
      {
        target: "linux/amd64",
        rows: [
          { name: otel, license: "BSD-3-Clause", url: "u1" },
          { name: otel, license: "Apache-2.0", url: "u1" },
          { name: "github.com/a/b", license: "MIT", url: "u2" },
        ],
      },
      {
        target: "windows/amd64",
        rows: [
          { name: otel, license: "Apache-2.0", url: "u1" },
          { name: "github.com/Microsoft/go-winio", license: "MIT", url: "u3" },
          { name: "example.com/mystery", license: "Unknown", url: "Unknown" },
          { name: "github.com/a/b", license: "MIT", url: "u2" },
          { name: "example.com/app", license: "MIT", url: "u4" },
        ],
      },
    ],
    "example.com/app",
  );

  assert.deepEqual(
    packages.map(({ name, license, targets }) => [name, license, targets]),
    [
      ["example.com/mystery", NO_LICENSE, ["windows/amd64"]],
      ["github.com/Microsoft/go-winio", "MIT", ["windows/amd64"]],
      ["github.com/a/b", "MIT", ["linux/amd64", "windows/amd64"]],
      [otel, "Apache-2.0 AND BSD-3-Clause", ["linux/amd64", "windows/amd64"]],
    ],
  );
  assert.deepEqual(firstParty, ["example.com/app"]);
  const allowed = ["MIT", "Apache-2.0", "BSD-3-Clause"];
  assert.deepEqual(
    packages
      .filter(({ license }) => !isLicenseAllowed(license, allowed))
      .map(({ name }) => name),
    ["example.com/mystery"],
  );
});

test("the main module is first-party in Go unless its code carries another license", () => {
  const mainModule = "github.com/example/app";
  const { packages, firstParty } = goPackagesFromReports(
    [
      {
        target: "linux/amd64",
        rows: [
          { name: mainModule, license: "MIT", url: "u0" },
          { name: `${mainModule}-extras`, license: "GPL-3.0", url: "u1" },
          {
            name: `${mainModule}/internal/vendored`,
            license: "LGPL-2.1",
            url: "u2",
          },
          // go-licenses cannot identify the MIT-0 LICENSE, so it reports
          // each main-module package on its own without a license.
          { name: `${mainModule}/internal/api`, license: "Unknown", url: "" },
          { name: `${mainModule}/cmd/server`, license: "Unknown", url: "" },
          // A separate module whose path extends the main module's.
          { name: `${mainModule}/tools/gen`, license: "Unknown", url: "" },
          { name: `${mainModule}-tools/x`, license: "Unknown", url: "" },
          { name: `${mainModule}sdk`, license: "Unknown", url: "" },
        ],
      },
    ],
    mainModule,
    new Set([
      mainModule,
      `${mainModule}/internal/api`,
      `${mainModule}/internal/vendored`,
      `${mainModule}/cmd/server`,
    ]),
  );
  assert.deepEqual(firstParty, [mainModule]);
  assert.deepEqual(
    packages.map(({ name, license }) => [name, license]),
    [
      [`${mainModule}-extras`, "GPL-3.0"],
      [`${mainModule}-tools/x`, NO_LICENSE],
      [`${mainModule}/internal/vendored`, "LGPL-2.1"],
      [`${mainModule}/tools/gen`, NO_LICENSE],
      [`${mainModule}sdk`, NO_LICENSE],
    ],
  );

  const withoutModuleMetadata = goPackagesFromReports(
    [
      {
        target: "linux/amd64",
        rows: [
          { name: `${mainModule}/internal/api`, license: "Unknown", url: "" },
        ],
      },
    ],
    mainModule,
  );
  assert.deepEqual(
    withoutModuleMetadata.packages.map(({ name }) => name),
    [`${mainModule}/internal/api`],
  );
});

const workspacePaths = new Map([
  ["web", new Set(["/repo/web", "/repo/node_modules/web"])],
  [
    "@lit-ledger/domain",
    new Set(["/repo/packages/domain", "/repo/node_modules/@lit-ledger/domain"]),
  ],
]);

test("npm ls trees flatten to unique third-party packages", () => {
  const tree = {
    name: "lit-ledger",
    dependencies: {
      web: {
        version: "0.0.0",
        resolved: "file:../web",
        path: "/repo/node_modules/web",
        dependencies: {
          "@lit-ledger/domain": {
            version: "0.1.0",
            resolved: "file:../packages/domain",
            path: "/repo/node_modules/@lit-ledger/domain",
          },
          react: {
            version: "19.3.1",
            license: "MIT",
            resolved: "https://registry.npmjs.org/react/-/react-19.3.1.tgz",
            dependencies: {
              scheduler: { version: "0.28.0", license: "MIT" },
            },
          },
          "react-dom": {
            version: "19.3.1",
            license: "MIT",
            dependencies: {
              react: { version: "19.3.1", license: "MIT" },
              scheduler: { version: "0.28.0", license: "MIT" },
            },
          },
          "optional-peer": {},
          "gpl-widget": { version: "2.0.0", license: "GPL-3.0" },
          "odd-license": { version: "1.0.0", license: { type: "MIT" } },
        },
      },
    },
  };

  const result = npmPackagesFromTree(tree, workspacePaths);
  assert.deepEqual(
    result.packages.map(({ name, version, license }) => [
      name,
      version,
      license,
    ]),
    [
      ["gpl-widget", "2.0.0", "GPL-3.0"],
      ["odd-license", "1.0.0", NO_LICENSE],
      ["react", "19.3.1", "MIT"],
      ["react-dom", "19.3.1", "MIT"],
      ["scheduler", "0.28.0", "MIT"],
    ],
  );
  assert.deepEqual(result.firstParty, [
    "@lit-ledger/domain@0.1.0",
    "web@0.0.0",
  ]);
  assert.deepEqual(result.unresolved, ["optional-peer"]);
  assert.deepEqual(result.incomplete, []);
});

test("an installed dependency without a version is checked with its subtree", () => {
  const tree = {
    dependencies: {
      web: {
        version: "0.0.0",
        path: "/repo/node_modules/web",
        dependencies: {
          noversion: {
            resolved: "file:../vendor/noversion",
            path: "/repo/node_modules/noversion",
            license: "MIT",
            dependencies: {
              gplthing: { version: "1.0.0", license: "GPL-3.0-only" },
            },
          },
        },
      },
    },
  };
  const result = npmPackagesFromTree(tree, workspacePaths);
  assert.deepEqual(
    result.packages.map(({ name, license }) => [name, license]),
    [
      ["gplthing", "GPL-3.0-only"],
      ["noversion", "MIT"],
    ],
  );
  assert.deepEqual(result.unresolved, []);
});

test("an npm alias is checked under the package it installs", () => {
  const tree = {
    dependencies: {
      web: {
        version: "0.0.0",
        path: "/repo/node_modules/web",
        dependencies: {
          "caniuse-lite": {
            name: "is-cc-data",
            version: "1.0.0",
            license: "CC-BY-4.0",
            path: "/repo/node_modules/caniuse-lite",
          },
        },
      },
    },
  };
  const result = npmPackagesFromTree(tree, workspacePaths);
  assert.deepEqual(result.packages, [
    {
      name: "is-cc-data",
      version: "1.0.0",
      alias: "caniuse-lite",
      license: "CC-BY-4.0",
    },
  ]);

  const policy = fixturePolicy();
  policy.exceptions.push({
    artifact: "npm:web",
    package: "caniuse-lite",
    license: "CC-BY-4.0",
    reason:
      "Fixture: covers caniuse-lite and nothing installed under its name.",
  });
  const verdict = evaluateInventory(
    { artifacts: [npmArtifact(result.packages)], project: fixtureProject() },
    policy,
  );
  assert.equal(verdict.ok, false);
  assert.deepEqual(
    verdict.violations.map(({ name, alias }) => [name, alias]),
    [["is-cc-data", "caniuse-lite"]],
  );
});

test("a truncated npm tree is reported as incomplete", () => {
  const tree = {
    dependencies: {
      web: {
        version: "0.0.0",
        path: "/repo/node_modules/web",
        _dependencies: { react: "^19.0.0", "maybe-native": "^1.0.0" },
        optionalDependencies: { "maybe-native": "^1.0.0" },
        dependencies: {
          react: {
            version: "19.3.1",
            license: "MIT",
            _dependencies: { scheduler: "^0.28.0" },
          },
        },
      },
    },
  };
  assert.deepEqual(npmPackagesFromTree(tree, workspacePaths).incomplete, [
    "react@19.3.1 -> scheduler",
  ]);
});

test("a package that shares a workspace name elsewhere is third-party", () => {
  const tree = {
    dependencies: {
      web: {
        version: "9.9.9",
        license: "GPL-3.0",
        resolved: "https://registry.npmjs.org/web/-/web-9.9.9.tgz",
        path: "/repo/node_modules/web",
      },
      bundler: {
        version: "1.0.0",
        license: "MIT",
        path: "/repo/node_modules/bundler",
        dependencies: {
          "@lit-ledger/domain": {
            version: "3.1.4",
            license: "AGPL-3.0",
            path: "/repo/node_modules/bundler/node_modules/@lit-ledger/domain",
          },
        },
      },
    },
  };
  const result = npmPackagesFromTree(tree, workspacePaths);
  assert.deepEqual(result.firstParty, []);
  assert.deepEqual(
    result.packages.map(({ name }) => name),
    ["@lit-ledger/domain", "bundler", "web"],
  );
});

test("Podfile.lock PODS entries become the pods the lock pins", () => {
  const lock = [
    "PODS:",
    "  - Expo (58.1.5)",
    "  - ExpoFileSystem (58.0.18)",
    "  - RCT-Folly (2024.11.11.00):",
    "    - boost",
    "    - DoubleConversion (= 1.19.0)",
    "  - Expo (58.1.5)",
    "",
    "DEPENDENCIES:",
    '  - "Expo (from `node_modules/expo`)"',
    "",
    "CHECKOUT OPTIONS:",
    "  - Expo:",
    "      :commit: abc123",
    "",
    "SPEC REPOS:",
    "  - trunk:",
    "    - Expo",
    "",
    "SPEC CHECKSUMS:",
    "  - Expo: abc123",
  ].join("\n");

  assert.deepEqual(podfileLockPackages(lock), [
    { name: "DoubleConversion", version: "1.19.0" },
    { name: "Expo", version: "58.1.5" },
    { name: "ExpoFileSystem", version: "58.0.18" },
    { name: "RCT-Folly", version: "2024.11.11.00" },
  ]);
  assert.throws(
    () => podfileLockPackages("DEPENDENCIES:\n  - Expo (from `x`)"),
    /no pods in its PODS section/,
  );
  assert.throws(() => podfileLockPackages(""), /no pods in its PODS section/);
  assert.throws(
    () => podfileLockPackages("PODS:\n  - Expo (1.2"),
    /PODS line 2/,
  );
});

test("a Podfile.lock subspec keeps its root pod's collected license", () => {
  const locked = filterPodsByLock(
    [{ name: "GPLWidget", version: "2.0.0", license: "GPL-3.0" }],
    [],
    podfileLockPackages("PODS:\n  - GPLWidget/Core (1.0)\n"),
  );
  assert.deepEqual(locked.packages, [
    { name: "GPLWidget", version: "2.0.0", license: "GPL-3.0" },
  ]);
  assert.deepEqual(locked.unresolved, []);

  // The kept pod is judged, not reported unresolved: a disallowed license
  // cannot escape judgment behind a subspec lock entry.
  const result = evaluateInventory(
    {
      artifacts: [iosArtifact(locked.packages)],
      project: fixtureProject(),
    },
    fixturePolicy(),
  );
  assert.equal(result.ok, false);
  assert.deepEqual(
    result.violations.map(({ name, license }) => `${name} ${license}`),
    ["GPLWidget GPL-3.0"],
  );
  assert.deepEqual(result.artifacts[0].unresolved, []);
});

test("a locked pod without a collected podspec reports its root as unresolved", () => {
  const locked = filterPodsByLock(
    [{ name: "Expo", version: "58.1.5", license: "MIT" }],
    [],
    podfileLockPackages("PODS:\n  - Vanishing (2.0)\n"),
  );
  assert.deepEqual(locked.packages, []);
  assert.deepEqual(locked.unresolved, ["Vanishing"]);
});

test("plain root-name lock entries keep narrowing as before", () => {
  const locked = filterPodsByLock(
    [
      { name: "Expo", version: "58.1.5", license: "MIT" },
      { name: "NotPinned", license: "MIT" },
    ],
    ["NoLicensePod"],
    podfileLockPackages(
      "PODS:\n  - Expo (58.1.5)\n  - Vanishing (2.0)\n  - NoLicensePod/UI (1.0)\n",
    ),
  );
  assert.deepEqual(locked.packages, [
    { name: "Expo", version: "58.1.5", license: "MIT" },
  ]);
  // The unresolved pod survives through its subspec lock entry, and the
  // lock pin nobody collected reports its root name.
  assert.deepEqual(locked.unresolved, ["NoLicensePod", "Vanishing"]);
});

test("podspec licenses resolve from the podspec or the package.json fallback", () => {
  assert.equal(podspecLicense(`s.license = "MIT"`, "Apache-2.0"), "MIT");
  assert.equal(podspecLicense(`  s.license      = 'MIT'`), "MIT");
  assert.equal(
    podspecLicense(`  s.license = { :type => 'MIT', :file => 'LICENSE' }`),
    "MIT",
  );
  assert.equal(
    podspecLicense(
      `  s.license = { :type => "Apache-2.0", :file => "LICENSE" }`,
    ),
    "Apache-2.0",
  );
  assert.equal(
    podspecLicense(`  s.license = { "type" => "BSD-3-Clause" }`),
    "BSD-3-Clause",
  );
  assert.equal(
    podspecLicense(
      "  s.license = {\n    :type => 'MIT',\n    :file => 'LICENSE'\n  }",
    ),
    "MIT",
  );
  assert.equal(
    podspecLicense("s.license = package['license']", "MIT-0"),
    "MIT-0",
  );
  assert.equal(
    podspecLicense('s.license = package["license"]', "Apache-2.0"),
    "Apache-2.0",
  );
  assert.equal(
    podspecLicense("s.license = package['license']", { type: "MIT" }),
    "MIT",
  );
  assert.equal(
    podspecLicense("s.license = package['license']", [
      "MIT",
      { type: "Apache-2.0" },
    ]),
    "MIT OR Apache-2.0",
  );
  assert.equal(
    podspecLicense(
      "s.license = package['license']",
      "SEE LICENSE IN LICENSE.md",
    ),
    "SEE LICENSE IN LICENSE.md",
  );
  assert.equal(podspecLicense("s.license = package['license']"), null);
  assert.equal(podspecLicense("s.license = { :file => 'LICENSE' }"), null);
  assert.equal(podspecLicense("# s.license = 'MIT'\ns.name = 'Expo'"), null);
  assert.equal(podspecLicense("s.name = 'Expo'"), null);
});

test("the React Native config maps its iOS dependencies to podspec files", () => {
  const config = {
    root: "/apps/mobile",
    dependencies: {
      "react-native-screens": {
        root: "/node_modules/react-native-screens",
        platforms: {
          ios: {
            podspecPath: "/node_modules/react-native-screens/RNScreens.podspec",
          },
        },
      },
      "android-only": { platforms: { android: { packageImportPath: "x" } } },
      "empty-podspec": { platforms: { ios: { podspecPath: "" } } },
      expo: {
        platforms: { ios: { podspecPath: "/node_modules/expo/Expo.podspec" } },
      },
    },
  };

  assert.deepEqual(podspecPathsFromReactNativeConfig(config), [
    "/node_modules/react-native-screens/RNScreens.podspec",
    "/node_modules/expo/Expo.podspec",
  ]);
  // The dependency key rides along as the pod name fallback for a podspec
  // that declares no s.name.
  assert.deepEqual(reactNativeConfigPodspecs(config), [
    {
      name: "react-native-screens",
      podspecPath: "/node_modules/react-native-screens/RNScreens.podspec",
    },
    { name: "expo", podspecPath: "/node_modules/expo/Expo.podspec" },
  ]);
  for (const broken of [
    undefined,
    {},
    { dependencies: {} },
    { dependencies: [] },
  ]) {
    assert.throws(
      () => podspecPathsFromReactNativeConfig(broken),
      /names no dependencies/,
      JSON.stringify(broken),
    );
  }
});

test("pod collections merge with the earlier entry winning per pod name", () => {
  const merged = mergePodCollections(
    {
      packages: [{ name: "Expo", license: "MIT" }],
      unresolved: ["ExpoFileSystem"],
    },
    {
      packages: [
        { name: "Expo", license: "GPL-3.0" },
        { name: "RNScreens", license: "MIT" },
      ],
      unresolved: ["ExpoFileSystem", "Yoga"],
    },
    { packages: [{ name: "React", license: "MIT" }], unresolved: ["Expo"] },
  );
  assert.deepEqual(
    merged.packages.map(({ name, license }) => [name, license]),
    [
      ["Expo", "MIT"],
      ["RNScreens", "MIT"],
      ["React", "MIT"],
    ],
  );
  assert.deepEqual(merged.unresolved, ["ExpoFileSystem", "Yoga"]);

  // A name an earlier collection reported unresolved stays unresolved even
  // when a later collection resolves it, so merging never loosens a
  // judgment.
  const keptUnresolved = mergePodCollections(
    { packages: [], unresolved: ["Mystery"] },
    { packages: [{ name: "Mystery", license: "MIT" }], unresolved: [] },
  );
  assert.deepEqual(keptUnresolved.packages, []);
  assert.deepEqual(keptUnresolved.unresolved, ["Mystery"]);
});

test("Gradle dependency reports flatten to resolved coordinates", () => {
  const report = [
    ":app",
    "",
    "releaseRuntimeClasspath - Runtime classpath of compilation 'release'.",
    "+--- androidx.core:core:1.13.1",
    "|    +--- androidx.annotation:annotation:1.8.1",
    "|    \\--- com.example:duplicate:1.0.0",
    "+--- androidx.appcompat:appcompat:1.6.1 -> 1.7.0",
    "+--- com.example:dup:1.0.0 (*)",
    "|    +--- com.example:full-arrow:1.0.0 -> com.example:full-arrow:2.0.0",
    "+--- project :react-native-gradle-plugin",
    "+--- com.android.tools.build:aapt2:8.7.3-13554230:linux",
    "\\--- com.example:last:0.1.0",
  ].join("\n");

  assert.deepEqual(gradleDependencyReportPackages(report), [
    { name: "androidx.annotation:annotation", version: "1.8.1" },
    { name: "androidx.appcompat:appcompat", version: "1.7.0" },
    { name: "androidx.core:core", version: "1.13.1" },
    { name: "com.android.tools.build:aapt2", version: "8.7.3-13554230" },
    { name: "com.example:dup", version: "1.0.0" },
    { name: "com.example:duplicate", version: "1.0.0" },
    { name: "com.example:full-arrow", version: "2.0.0" },
    { name: "com.example:last", version: "0.1.0" },
  ]);
  assert.throws(
    () => gradleDependencyReportPackages("+--- project :app"),
    /names no Maven coordinates/,
  );
  assert.throws(
    () => gradleDependencyReportPackages(""),
    /names no Maven coordinates/,
  );
});

test("collectAndroid judges unresolvable coordinates as NOASSERTION", async () => {
  const report = [
    "+--- androidx.core:core:1.13.1",
    "+--- com.example:gpl:2.0.0",
    "+--- com.example:mystery:3.0.0",
  ].join("\n");
  const artifact = await collectAndroid(report, async (name, version) => {
    if (name === "androidx.core:core") {
      return "Apache-2.0";
    }
    return name === "com.example:gpl" ? "GPL-3.0" : null;
  });

  assert.equal(artifact.id, "android");
  assert.equal(artifact.ecosystem, "android");
  assert.deepEqual(
    artifact.packages.map(({ name, version, license }) => [
      name,
      version,
      license,
    ]),
    [
      ["androidx.core:core", "1.13.1", "Apache-2.0"],
      ["com.example:gpl", "2.0.0", "GPL-3.0"],
      // A coordinate whose license cannot be resolved judges as NOASSERTION:
      // an unjudged dependency would read as compliant without evidence.
      ["com.example:mystery", "3.0.0", NO_LICENSE],
    ],
  );
  assert.deepEqual(artifact.unresolved, []);

  const result = evaluateInventory(
    { artifacts: [artifact], project: fixtureProject() },
    fixturePolicy(),
  );
  // The GPL coordinate violates; the unresolvable coordinate violates as
  // NOASSERTION, which only a reasoned policy exception can excuse.
  assert.equal(result.ok, false);
  assert.deepEqual(
    result.violations.map(({ name, license }) => `${name} ${license}`),
    ["com.example:gpl GPL-3.0", "com.example:mystery NOASSERTION"],
  );

  // A reasoned NOASSERTION exception excuses exactly that coordinate.
  const exceptedPolicy = {
    ...fixturePolicy(),
    exceptions: [
      {
        artifact: "android",
        package: "com.example:mystery",
        license: "NOASSERTION",
        reason: "The POM names no license; upstream source is MIT-licensed.",
      },
    ],
  };
  const exceptedResult = evaluateInventory(
    { artifacts: [artifact], project: fixtureProject() },
    exceptedPolicy,
  );
  assert.deepEqual(
    exceptedResult.violations.map(({ name, license }) => `${name} ${license}`),
    ["com.example:gpl GPL-3.0"],
  );
  assert.deepEqual(
    exceptedResult.excepted.map(({ name }) => name),
    ["com.example:mystery"],
  );
});

test("mavenLicenseId maps the POM prose spellings the Android classpath ships", () => {
  // The exact names the first live Android run surfaced as violations.
  const cases = [
    ["APACHE-2", "Apache-2.0"],
    ["Apache-2", "Apache-2.0"],
    ["Apache 2.0", "Apache-2.0"],
    ["The Apache Software License, Version 2.0", "Apache-2.0"],
    ["BSD License", "BSD-3-Clause"],
    ["BSD 3-Clause License", "BSD-3-Clause"],
    ["New BSD license", "BSD-3-Clause"],
    ["Simplified BSD License", "BSD-2-Clause"],
    ["The MIT License", "MIT"],
    ["MIT License", "MIT"],
    ["MIT", "MIT"],
    ["ISC License", "ISC"],
  ];
  for (const [pomName, expected] of cases) {
    assert.equal(mavenLicenseId(pomName), expected, pomName);
  }
  // An unmatched name stays raw, so an unknown license never reads allowed.
  assert.equal(
    mavenLicenseId("GNU Affero General Public License V3"),
    "GNU Affero General Public License V3",
  );
  assert.equal(mavenLicenseId("Boost Software License"), "BSL-1.0");
});

test("parentPomPath climbs the <parent> chain a POM inherits licenses from", () => {
  const gson = [
    "<project>",
    "  <modelVersion>4.0.0</modelVersion>",
    "  <parent>",
    "    <groupId>com.google.code.gson</groupId>",
    "    <artifactId>gson-parent</artifactId>",
    "    <version>2.8.6</version>",
    "  </parent>",
    "  <artifactId>gson</artifactId>",
    "</project>",
  ].join("\n");
  assert.equal(
    parentPomPath(gson),
    "com/google/code/gson/gson-parent/2.8.6/gson-parent-2.8.6.pom",
  );
  assert.equal(
    parentPomPath("<project><artifactId>plain</artifactId></project>"),
    null,
  );
});

test("podspecLicense understands the spec. attribute stem and prose hash types", () => {
  // The spellings react-native's third-party and support podspecs use.
  assert.equal(
    podspecLicense(
      "  spec.name = 'Yoga'\n  spec.license =  { :type => 'MIT' }",
      null,
    ),
    "MIT",
  );
  assert.equal(
    podspecLicense(
      'spec.license = { :type => "Apache License, Version 2.0" }',
      null,
    ),
    "Apache-2.0",
  );
  assert.equal(
    podspecLicense(
      "spec.license = { :type => 'Boost Software License', :file => 'LICENSE_1_0.txt' }",
      null,
    ),
    "BSL-1.0",
  );
  assert.equal(
    podspecLicense("spec.license = package['license']", "MIT"),
    "MIT",
  );
  assert.equal(
    podspecLicense('s.license                = package["license"]', "MIT"),
    "MIT",
  );
  // A copyleft declaration the prose table does not map still judges raw.
  assert.equal(
    podspecLicense("spec.license = { :type => 'GPL-3.0' }", null),
    "GPL-3.0",
  );
  // Pure prose that names no license family reports unresolved, never judged.
  assert.equal(
    podspecLicense(
      "spec.license = { :type => 'Google', :file => 'COPYING' }",
      null,
    ),
    null,
  );
  // The s. stem keeps working, and a spec.-stem line does not read as s.
  assert.equal(podspecLicense('s.license = "MIT"', null), "MIT");
  assert.equal(podspecLicense("x.s.license = 'MIT'", null), null);
});

const yamlListUnderKey = (text, key) => {
  const values = [];
  const lines = text.split(/\r?\n/);
  lines.forEach((line, index) => {
    const header = line.match(new RegExp(`^(\\s*)${key}:\\s*$`));
    if (!header) {
      return;
    }
    for (const next of lines.slice(index + 1)) {
      const item = next.match(/^(\s*)-\s*([\w.-]+)\s*$/);
      if (!item || item[1].length <= header[1].length) {
        break;
      }
      values.push(item[2]);
    }
  });
  return values;
};

test("the Go report covers every goreleaser target", () => {
  const goreleaser = readFileSync(join(repoRoot, ".goreleaser.yml"), "utf8");
  const goos = yamlListUnderKey(goreleaser, "goos");
  const goarch = yamlListUnderKey(goreleaser, "goarch");
  assert.ok(goos.length > 0, "no goos list found in .goreleaser.yml");
  assert.ok(goarch.length > 0, "no goarch list found in .goreleaser.yml");
  for (const os of goos) {
    for (const arch of goarch) {
      assert.ok(
        GO_TARGETS.some(({ goos: o, goarch: a }) => o === os && a === arch),
        `GO_TARGETS is missing ${os}/${arch}`,
      );
    }
  }
});

test("the Go report covers every main package a release build compiles", () => {
  const buildFiles = [
    ".goreleaser.yml",
    "docker/Dockerfile",
    "docker/Dockerfile.supervisor",
    "scripts/build-ci-artifact.sh",
  ];
  const built = new Set();
  for (const file of buildFiles) {
    const text = readFileSync(join(repoRoot, file), "utf8");
    for (const match of text.matchAll(/\.\/cmd\/[\w-]+/g)) {
      built.add(match[0]);
    }
  }
  assert.ok(built.size > 0, "no ./cmd/<name> builds found");
  for (const pkg of built) {
    assert.ok(GO_PACKAGES.includes(pkg), `GO_PACKAGES is missing ${pkg}`);
  }
});

test("the mobile build workflow feeds its Gradle report into the license gate", () => {
  const workflow = readFileSync(
    join(repoRoot, ".github", "workflows", "mobile-preview.yml"),
    "utf8",
  );
  assert.match(
    workflow,
    /\.\/gradlew :app:dependencies --configuration releaseRuntimeClasspath > gradle-dependencies\.txt/,
  );
  assert.match(
    workflow,
    /node scripts\/check-licenses\.mjs --android-dependencies-report=apps\/mobile\/android\/gradle-dependencies\.txt --report=license-report-native\.md/,
  );
  // The gate re-collects the Go artifacts in that job, so the toolchain
  // go.mod pins must be set up before the gate step.
  assert.match(workflow, /go-version-file: go\.mod/);
});
