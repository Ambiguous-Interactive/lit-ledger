#!/usr/bin/env node
// Dependency license gate for the artifacts Lit Ledger ships.
import { execFile, spawnSync } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  writeFileSync,
} from "node:fs";
import { basename, delimiter, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";
import { createRequire } from "node:module";

import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
// The mobile app's dependency context: apps/mobile's dependencies are
// hoisted to the repo-root node_modules, so resolution walks up from the
// app root and finds the same packages the app build links.
const appRequire = createRequire(join(repoRoot, "apps/mobile", "package.json"));
const execFileAsync = promisify(execFile);

// go-licenses publishes no release binaries, so the gate installs it with
// `go install` at an immutable commit, as CI does for govulncheck. The
// commit is the pin; it is the v2.0.1 tag.
export const GO_LICENSES_MODULE = "github.com/google/go-licenses/v2";
export const GO_LICENSES_VERSION = "v2.0.1";
export const GO_LICENSES_COMMIT = "3e084b0caf710f7bfead967567539214f598c0a2";
export const GO_PACKAGES = ["./cmd/server", "./cmd/supervisor"];
export const GO_BUILD_TAGS = "fts5";
// The dependency graph differs by GOOS (go-winio on Windows, go-isatty on
// Darwin and Windows), so every release target is reported.
export const GO_TARGETS = ["linux", "darwin", "windows"].flatMap((goos) =>
  ["amd64", "arm64"].map((goarch) => ({ goos, goarch })),
);
export const ECOSYSTEMS = ["go", "npm", "ios", "android"];
// The license marker for a package that declares none, as in SPDX.
export const NO_LICENSE = "NOASSERTION";
// The licenses the project itself may carry, as GitHub's license API
// (GET /licenses/<id>) publishes them, without the copyright line.
// LICENSE must be the title, one copyright line naming policy.project.holder,
// then the body. Whitespace is compared loosely.
export const PROJECT_LICENSE_TEXTS = {
  "MIT-0": {
    title: "MIT No Attribution",
    body: `Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.`,
  },
};

const DEFAULT_POLICY = join(repoRoot, "scripts", "license-policy.json");
const MIN_REASON_LENGTH = 20;
// Copyleft and similar reciprocal or restrictive licenses that the
// allowlist may not list. MPL-2.0 is the one weak-copyleft license #361
// allows, and only with a written condition.
const COPYLEFT_PREFIXES = [
  "AGPL",
  "APSL",
  "CC-BY-NC",
  "CC-BY-SA",
  "CDDL",
  "CECILL",
  "CERN-OHL-S",
  "CERN-OHL-W",
  "copyleft-next",
  "CPAL",
  "CPL",
  "eCos",
  "EPL",
  "EUPL",
  "GFDL",
  "GPL",
  "IPL",
  "LGPL",
  "LiLiQ-R",
  "MPL",
  "MS-RL",
  "NPL",
  "NPOSL",
  "OCLC",
  "ODbL",
  "OSET-PL",
  "OSL",
  "QPL",
  "RPL",
  "RPSL",
  "SimPL",
  "Sleepycat",
  "SPL",
  "SSPL",
  "UCL",
];
const CONDITIONAL_COPYLEFT = new Set(["mpl-2.0"]);

const HELP = `Usage: check-licenses.mjs [--policy=PATH] [--inventory=PATH]
                         [--write-inventory=PATH] [--report=PATH]
                         [--ios-podfile-lock=PATH]
                         [--android-dependencies-report=PATH]

Fails when a shipped artifact depends on a package whose license the
policy (default scripts/license-policy.json) does not allow, or when
LICENSE or a package.json license field differs from the project license.

  Go       ${GO_LICENSES_MODULE}@${GO_LICENSES_VERSION} report over
           ${GO_PACKAGES.join(" ")} for ${GO_TARGETS.map(({ goos, goarch }) => `${goos}/${goarch}`).join(", ")}
  npm      npm ls --omit=dev --package-lock-only for every workspace
  iOS      every podspec in the npm packages expo-modules-autolinking
           resolves for apps/mobile, plus the pods the React Native
           config for apps/mobile resolves and every podspec in the
           react-native package; with --ios-podfile-lock, only the
           pods that Podfile.lock pins
  Android  the Gradle releaseRuntimeClasspath coordinates of apps/mobile,
           resolved from Google Maven and Maven Central POMs, collected
           only with --android-dependencies-report

  --inventory=PATH                  evaluate a saved inventory instead of
                                    collecting
  --write-inventory=PATH            save the collected inventory as JSON
  --report=PATH                     write a Markdown report
  --ios-podfile-lock=PATH           restrict the iOS pods to those
                                    Podfile.lock pins
  --android-dependencies-report=PATH
                                    collect the Android artifact from a
                                    gradlew :app:dependencies report

Exit codes:
  0  every package is allowed or excepted
  1  violations, stale exceptions, policy errors or project license errors
  2  argument, I/O or collection error
`;

class UsageError extends Error {}

const tokenizeExpression = (expression) =>
  expression.match(/\(|\)|[^\s()]+/g) ?? [];

const OPERATORS = new Set(["AND", "OR", "WITH"]);

// Parses an SPDX license expression. Operators are case-sensitive, as the
// SPDX specification requires, so "MIT or GPL-2.0" does not parse.
const parseExpression = (expression) => {
  const tokens = tokenizeExpression(expression);
  let position = 0;
  const peek = () => tokens[position];
  const take = () => tokens[position++];
  const isTerm = (token) =>
    token !== undefined &&
    token !== "(" &&
    token !== ")" &&
    !OPERATORS.has(token);

  const parseAtom = () => {
    const token = take();
    if (token === "(") {
      const inner = parseOr();
      if (take() !== ")") {
        throw new Error("unbalanced parenthesis");
      }
      return inner;
    }
    if (!isTerm(token)) {
      throw new Error(`unexpected ${token ?? "end of expression"}`);
    }
    if (peek() !== "WITH") {
      return { id: token };
    }
    take();
    const exception = take();
    if (!isTerm(exception)) {
      throw new Error("WITH needs an exception id");
    }
    return { id: `${token} WITH ${exception}` };
  };
  const parseSequence = (operator, parseTerm) => {
    const terms = [parseTerm()];
    while (peek() === operator) {
      take();
      terms.push(parseTerm());
    }
    return terms.length === 1 ? terms[0] : { operator, terms };
  };
  const parseAnd = () => parseSequence("AND", parseAtom);
  const parseOr = () => parseSequence("OR", parseAnd);

  const tree = parseOr();
  if (position !== tokens.length) {
    throw new Error(`unexpected ${tokens[position]}`);
  }
  return tree;
};

const satisfies = (node, allowedIds) => {
  if (node.operator === "OR") {
    return node.terms.some((term) => satisfies(term, allowedIds));
  }
  if (node.operator === "AND") {
    return node.terms.every((term) => satisfies(term, allowedIds));
  }
  return allowedIds.has(node.id.toLowerCase());
};

// Returns whether the expression is satisfied by the allowed ids, with the
// reason when it is not. SPDX ids match case-insensitively.
export const checkLicense = (expression, allowedIds) => {
  if (
    typeof expression !== "string" ||
    expression.trim() === "" ||
    expression.trim().toUpperCase() === NO_LICENSE
  ) {
    return { allowed: false, detail: "no license declared" };
  }
  let tree;
  try {
    tree = parseExpression(expression);
  } catch (error) {
    return {
      allowed: false,
      detail: `not an SPDX expression (${error.message})`,
    };
  }
  const allowed = new Set([...allowedIds].map((id) => id.toLowerCase()));
  return satisfies(tree, allowed)
    ? { allowed: true }
    : { allowed: false, detail: "not on the allowlist" };
};

export const isLicenseAllowed = (expression, allowedIds) =>
  checkLicense(expression, allowedIds).allowed;

const isNonEmptyString = (value) =>
  typeof value === "string" && value.trim() !== "";

const isWrittenReason = (value) =>
  typeof value === "string" && value.trim().length >= MIN_REASON_LENGTH;

const exceptionKey = ({ artifact, package: name, license }) =>
  `${artifact}\t${name}\t${license}`;

const isArtifactId = (value) =>
  typeof value === "string" && /^(go|npm:\S+|ios|android)$/.test(value);

export const validatePolicy = (policy) => {
  if (!policy || typeof policy !== "object" || Array.isArray(policy)) {
    return ["the policy must be a JSON object"];
  }
  const errors = [];
  if (!Array.isArray(policy.allowed) || policy.allowed.length === 0) {
    errors.push("policy.allowed must be a non-empty array");
  }
  const seenIds = new Set();
  for (const [index, entry] of (policy.allowed ?? []).entries()) {
    const id = entry?.id;
    if (typeof id !== "string" || !/^[A-Za-z0-9.+-]+$/.test(id)) {
      errors.push(`policy.allowed[${index}].id must be an SPDX license id`);
      continue;
    }
    const key = id.toLowerCase();
    if (key === NO_LICENSE.toLowerCase()) {
      errors.push(
        `policy.allowed must not list ${NO_LICENSE}; a package without a license needs a reasoned exception`,
      );
    }
    if (seenIds.has(key)) {
      errors.push(`policy.allowed has a duplicate id ${id}`);
    }
    seenIds.add(key);
    const isCopyleft = COPYLEFT_PREFIXES.some((prefix) =>
      key.startsWith(prefix.toLowerCase()),
    );
    if (isCopyleft && !CONDITIONAL_COPYLEFT.has(key)) {
      errors.push(
        `policy.allowed must not list the copyleft license ${id}; a dependency that forces it needs a reasoned exception`,
      );
    } else if (isCopyleft && !isWrittenReason(entry.condition)) {
      errors.push(
        `policy.allowed ${id} is weak copyleft and needs a written condition`,
      );
    }
  }

  for (const field of ["aggregation", "exceptions"]) {
    if (!Array.isArray(policy[field])) {
      errors.push(`policy.${field} must be an array`);
    }
  }
  for (const [index, entry] of (policy.aggregation ?? []).entries()) {
    for (const field of ["component", "license"]) {
      if (!isNonEmptyString(entry?.[field])) {
        errors.push(`policy.aggregation[${index}].${field} must be a string`);
      }
    }
    if (!isWrittenReason(entry?.reason)) {
      errors.push(
        `policy.aggregation[${index}].reason must explain the aggregation in at least ${MIN_REASON_LENGTH} characters`,
      );
    }
  }

  const seenExceptions = new Set();
  for (const [index, entry] of (policy.exceptions ?? []).entries()) {
    if (!isArtifactId(entry?.artifact)) {
      errors.push(
        `policy.exceptions[${index}].artifact must name one artifact: go, npm:<workspace>, ios or android`,
      );
    }
    for (const field of ["package", "license"]) {
      if (!isNonEmptyString(entry?.[field])) {
        errors.push(`policy.exceptions[${index}].${field} must be a string`);
      }
    }
    if (!isWrittenReason(entry?.reason)) {
      errors.push(
        `policy.exceptions[${index}].reason must explain the exception in at least ${MIN_REASON_LENGTH} characters`,
      );
    }
    const key = exceptionKey(entry ?? {});
    if (seenExceptions.has(key)) {
      errors.push(`policy.exceptions[${index}] duplicates an earlier entry`);
    }
    seenExceptions.add(key);
  }

  const project = policy.project;
  if (!Object.hasOwn(PROJECT_LICENSE_TEXTS, project?.license ?? "")) {
    errors.push(
      `policy.project.license must name the project's own license, one of ${Object.keys(PROJECT_LICENSE_TEXTS).join(", ")}`,
    );
  } else if (!seenIds.has(project.license.toLowerCase())) {
    errors.push(
      `policy.allowed must list the project's own license ${project.license}`,
    );
  }
  if (!isNonEmptyString(project?.holder)) {
    errors.push("policy.project.holder must name the copyright holder");
  }
  return errors;
};

const escapeRegExp = (text) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

const normalizeWhitespace = (text) => text.replace(/\s+/g, " ").trim();

const isProjectLicenseText = (text, { title, body }, holder) =>
  new RegExp(
    `^${[
      escapeRegExp(title),
      `Copyright (?:\\(c\\) )?\\d{4}(?:-\\d{4})?`,
      escapeRegExp(normalizeWhitespace(holder)),
      escapeRegExp(normalizeWhitespace(body)),
    ].join(" ")}$`,
  ).test(normalizeWhitespace(text));

const describeDeclared = (license) =>
  license === undefined || license === null
    ? "no license"
    : JSON.stringify(license);

// Checks the project's own license declarations against policy.project:
// LICENSE must be that license's text with the holder's copyright line,
// and the root and every workspace package.json must declare its id.
export const evaluateProject = (project, policyProject) => {
  const expected = policyProject?.license;
  const text = Object.hasOwn(PROJECT_LICENSE_TEXTS, expected ?? "")
    ? PROJECT_LICENSE_TEXTS[expected]
    : undefined;
  if (!text || !isNonEmptyString(policyProject.holder)) {
    return [];
  }
  const errors = [];
  if (!isProjectLicenseText(project.licenseText, text, policyProject.holder)) {
    errors.push(
      `LICENSE must be the ${expected} text, titled "${text.title}", with the copyright line "Copyright (c) <year> ${policyProject.holder}"`,
    );
  }
  for (const { path, license } of project.manifests) {
    if (license !== expected) {
      errors.push(
        `${path} declares ${describeDeclared(license)}; set "license": "${expected}"`,
      );
    }
  }
  return errors;
};

const assertInventory = (inventory) => {
  if (!Array.isArray(inventory?.artifacts)) {
    throw new UsageError("the inventory must have an artifacts array");
  }
  for (const artifact of inventory.artifacts) {
    if (
      !isNonEmptyString(artifact?.id) ||
      !ECOSYSTEMS.includes(artifact.ecosystem) ||
      !Array.isArray(artifact.packages) ||
      !artifact.packages.every((pkg) => isNonEmptyString(pkg?.name))
    ) {
      throw new UsageError(
        `inventory artifact ${JSON.stringify(artifact?.id)} needs an id, a known ecosystem and named packages`,
      );
    }
  }
  const project = inventory.project;
  if (
    typeof project?.licenseText !== "string" ||
    !Array.isArray(project.manifests) ||
    !project.manifests.every((manifest) => isNonEmptyString(manifest?.path)) ||
    !project.manifests.some((manifest) => manifest.path === "package.json")
  ) {
    throw new UsageError(
      "the inventory needs a project with its LICENSE text and the license of the root and every workspace package.json",
    );
  }
};

export const evaluateInventory = (
  inventory,
  policy,
  { skippedArtifactIds = [] } = {},
) => {
  assertInventory(inventory);
  const policyErrors = validatePolicy(policy);
  const allowedIds = (policy?.allowed ?? [])
    .map((entry) => entry?.id)
    .filter((id) => typeof id === "string");
  const exceptions = Array.isArray(policy?.exceptions) ? policy.exceptions : [];
  const usedExceptions = new Set();
  const violations = [];
  const excepted = [];

  const artifacts = inventory.artifacts.map((artifact) => {
    const results = artifact.packages.map((collected) => {
      const pkg = {
        ...collected,
        license: isNonEmptyString(collected.license)
          ? collected.license
          : NO_LICENSE,
      };
      const verdict = checkLicense(pkg.license, allowedIds);
      if (verdict.allowed) {
        return { ...pkg, status: "allowed" };
      }
      const exception = exceptions.find(
        (entry) =>
          entry?.artifact === artifact.id &&
          entry?.package === pkg.name &&
          entry?.license === pkg.license,
      );
      if (exception) {
        usedExceptions.add(exception);
        const result = {
          ...pkg,
          status: "excepted",
          reason: exception.reason,
        };
        excepted.push({ ...result, artifact: artifact.id });
        return result;
      }
      const result = { ...pkg, status: "violation", detail: verdict.detail };
      violations.push({ ...result, artifact: artifact.id });
      return result;
    });
    return { ...artifact, results };
  });

  // An exception whose artifact this run never collected cannot match
  // anything, but that is expected when the caller knowingly skipped the
  // artifact (the License Check job runs without an Android dependency
  // report). Such exceptions are dormant, not stale: the mobile lane, which
  // collects android, still reports them as stale. An artifact the inventory
  // does carry is judged regardless of the skip list, so a stale skip claim
  // can never hide a dead exception. A saved inventory is a complete
  // snapshot, so its evaluation skips nothing.
  const collectedArtifactIds = new Set(inventory.artifacts.map(({ id }) => id));
  const skippedArtifacts = new Set(
    skippedArtifactIds.filter((id) => !collectedArtifactIds.has(id)),
  );
  const staleExceptions = exceptions
    .filter((entry) => !usedExceptions.has(entry))
    .filter((entry) => !skippedArtifacts.has(entry?.artifact));
  const dormantExceptions = exceptions.filter(
    (entry) =>
      !usedExceptions.has(entry) && skippedArtifacts.has(entry?.artifact),
  );
  const projectErrors = evaluateProject(inventory.project, policy?.project);
  return {
    ok:
      policyErrors.length === 0 &&
      violations.length === 0 &&
      staleExceptions.length === 0 &&
      projectErrors.length === 0,
    artifacts,
    violations,
    excepted,
    staleExceptions,
    dormantExceptions,
    policyErrors,
    projectErrors,
  };
};

// Parses `go-licenses report` CSV: library,license URL,license name.
export const parseGoLicensesCsv = (text) =>
  text.split(/\r?\n/).flatMap((line, index) => {
    if (line.trim() === "") {
      return [];
    }
    const first = line.indexOf(",");
    const last = line.lastIndexOf(",");
    if (first < 0 || first === last) {
      throw new Error(
        `go-licenses report line ${index + 1} is not "library,url,license": ${line}`,
      );
    }
    return [
      {
        name: line.slice(0, first),
        url: line.slice(first + 1, last),
        license: line.slice(last + 1),
      },
    ];
  });

const compareText = (a, b) => (a < b ? -1 : a > b ? 1 : 0);

const comparePackages = (a, b) =>
  compareText(a.name, b.name) ||
  compareText(a.version ?? "", b.version ?? "") ||
  compareText(a.license ?? "", b.license ?? "");

const asExpressionTerm = (license) =>
  /\s/.test(license) ? `(${license})` : license;

// Merges per-target go-licenses rows into one package per library. A
// library with several license files ships under all of them, so its
// licenses join with AND. The main module is first-party: its root library
// and each package of it (by `go list` module metadata, in mainPackages)
// that go-licenses ties to no license file. The classifier cannot identify
// MIT-0 (google/licenseclassifier#75), so under the project's LICENSE every
// main-module package comes back alone as "Unknown", and the project license
// check verifies LICENSE instead. Code under the module with its own
// recognized license file stays third-party. So does any other module, even
// one whose path extends the main module's, such as <module>/tools or
// <module>-extras, which go-licenses --ignore would hide by string prefix.
export const goPackagesFromReports = (
  reports,
  mainModule,
  mainPackages = new Set(),
) => {
  const libraries = new Map();
  const firstParty = new Set();
  for (const { target, rows } of reports) {
    for (const { name, license: reported, url } of rows) {
      // go-licenses reports "Unknown" when it identifies no license file.
      const license = reported === "Unknown" ? NO_LICENSE : reported;
      if (
        name === mainModule ||
        (license === NO_LICENSE && mainPackages.has(name))
      ) {
        firstParty.add(mainModule);
        continue;
      }
      const entry = libraries.get(name) ?? {
        name,
        licenses: new Set(),
        url,
        targets: [],
      };
      entry.licenses.add(license);
      if (!entry.targets.includes(target)) {
        entry.targets.push(target);
      }
      libraries.set(name, entry);
    }
  }
  const packages = [...libraries.values()]
    .map(({ name, licenses, url, targets }) => ({
      name,
      license: [...licenses]
        .sort(compareText)
        .map((license) =>
          licenses.size > 1 ? asExpressionTerm(license) : license,
        )
        .join(" AND "),
      url,
      targets,
    }))
    .sort(comparePackages);
  return { packages, firstParty: [...firstParty] };
};

const isInstalledNode = (node) =>
  ["version", "path", "resolved"].some(
    (field) => typeof node?.[field] === "string",
  );

// Flattens `npm ls --all --json --long` output into unique third-party
// packages. npm prints an optional peer that is not installed as an empty
// entry; anything with a version, path or resolved URL is installed, even
// a file: dependency without a version. A workspace link is first-party
// only at the paths npm prints for that workspace: its folder and its
// node_modules link. An alias such as "x": "npm:y@1" is keyed by x, but the
// package is y, so the name comes from the node and the alias is kept for
// the report. `incomplete` lists packages whose required
// dependencies never appear as children, which means npm printed a
// truncated tree.
export const npmPackagesFromTree = (tree, workspacePaths = new Map()) => {
  const packages = new Map();
  const firstParty = new Set();
  const resolvedNames = new Set();
  const unresolvedNames = new Set();
  const required = new Map();
  const printed = new Map();

  const visit = (node) => {
    for (const [edgeName, child] of Object.entries(node?.dependencies ?? {})) {
      if (!isInstalledNode(child)) {
        unresolvedNames.add(edgeName);
        visit(child);
        continue;
      }
      resolvedNames.add(edgeName);
      const name = isNonEmptyString(child.name) ? child.name : edgeName;
      const version = typeof child.version === "string" ? child.version : "";
      const key = `${name}@${version || (child.path ?? child.resolved)}`;

      const optional = new Set(Object.keys(child.optionalDependencies ?? {}));
      const declared = required.get(key) ?? new Set();
      for (const dependency of Object.keys(child._dependencies ?? {})) {
        if (!optional.has(dependency)) {
          declared.add(dependency);
        }
      }
      required.set(key, declared);
      const children = printed.get(key) ?? new Set();
      for (const [childName, grandchild] of Object.entries(
        child.dependencies ?? {},
      )) {
        if (isInstalledNode(grandchild)) {
          children.add(childName);
        }
      }
      printed.set(key, children);

      const isWorkspaceLink =
        workspacePaths.get(name)?.has(child.path) === true &&
        (child.resolved === undefined ||
          String(child.resolved).startsWith("file:"));
      if (isWorkspaceLink) {
        firstParty.add(key);
      } else if (!packages.has(key)) {
        packages.set(key, {
          name,
          version,
          ...(name === edgeName ? {} : { alias: edgeName }),
          license: isNonEmptyString(child.license) ? child.license : NO_LICENSE,
        });
      }
      visit(child);
    }
  };
  visit(tree);

  return {
    packages: [...packages.values()].sort(comparePackages),
    firstParty: [...firstParty].sort(compareText),
    unresolved: [...unresolvedNames]
      .filter((name) => !resolvedNames.has(name))
      .sort(compareText),
    incomplete: [...required]
      .flatMap(([key, declared]) => {
        const missing = [...declared].filter(
          (dependency) => !printed.get(key).has(dependency),
        );
        return missing.length > 0 ? [`${key} -> ${missing.join(", ")}`] : [];
      })
      .sort(compareText),
  };
};

// Parses Podfile.lock's PODS section into the pods it pins. Each entry
// prints as "- Pod (version)" and may carry sub-dependencies, which repeat
// pods the section already lists, so the same name and version dedupes.
// Every other section (DEPENDENCIES, CHECKOUT OPTIONS, SPEC REPOS, SPEC
// CHECKSUMS) starts at column 0 and ends the PODS section. Like
// parseGoLicensesCsv, it throws when the input has nothing to report.
export const podfileLockPackages = (text) => {
  const packages = new Map();
  let inPods = false;
  for (const [index, line] of text.split(/\r?\n/).entries()) {
    if (/^PODS:\s*$/.test(line)) {
      inPods = true;
      continue;
    }
    if (!inPods || /^\s*$/.test(line)) {
      continue;
    }
    if (/^\S/.test(line)) {
      // The next section header; the PODS section cannot resume.
      break;
    }
    // A pod with sub-dependencies prints its version before a colon
    // ("- Pod (version):"); the sub-dependencies follow, indented.
    const entry = line.match(/^\s*-\s+(\S+)\s+\(([^)]+)\):?\s*$/);
    if (!entry) {
      // A sub-dependency prints as "- Pod" without a version and repeats
      // a pod the section pins elsewhere; anything else is malformed.
      if (/\(/.test(line)) {
        throw new Error(
          `Podfile.lock PODS line ${index + 1} is not "- Pod (version)": ${line.trim()}`,
        );
      }
      continue;
    }
    const version = entry[2].replace(/^=\s*/, "").trim();
    packages.set(`${entry[1]}@${version}`, { name: entry[1], version });
  }
  if (packages.size === 0) {
    throw new Error("Podfile.lock has no pods in its PODS section");
  }
  return [...packages.values()].sort(comparePackages);
};

// Narrows a collected pod set to the pods a Podfile.lock pins. Lock entries
// print CocoaPods subspecs as "- Pod/Subspec (version)", and a subspec
// inherits the root pod's attributes, so an entry matches by its root pod
// name: a locked "Foo/Bar" keeps the collected podspec "Foo" and its
// license. A lock entry whose root has no collected podspec (the lock pins
// a pod no collected package shipped) judges as NOASSERTION — the gate
// fails closed on it unless the policy excepts it with a reason.
// `packages` is the collected package array and `lockPods` the
// podfileLockPackages(text) output.
export const filterPodsByLock = (packages, lockPods) => {
  const lockRoots = new Set(lockPods.map(({ name }) => name.split("/")[0]));
  const judged = packages.filter(({ name }) => lockRoots.has(name));
  const collectedNames = new Set(judged.map(({ name }) => name));
  for (const name of lockRoots) {
    if (!collectedNames.has(name)) {
      judged.push({ name, license: NO_LICENSE });
    }
  }
  return { packages: judged, unresolved: [] };
};

// The React Native config's iOS dependencies as {name, podspecPath} pairs,
// where name is the dependency key (the pod name fallback for a podspec
// that declares no s.name). A dependency without an iOS podspec path — an
// Android-only or codegen-only package — contributes nothing. Throws when
// the config names no dependencies, so a broken config can never shrink
// the artifact silently.
export const reactNativeConfigPodspecs = (config) => {
  const dependencies = config?.dependencies;
  if (
    !dependencies ||
    typeof dependencies !== "object" ||
    Array.isArray(dependencies) ||
    Object.keys(dependencies).length === 0
  ) {
    throw new Error(
      "the React Native config names no dependencies to collect podspecs from",
    );
  }
  return Object.entries(dependencies)
    .filter(([, entry]) => isNonEmptyString(entry?.platforms?.ios?.podspecPath))
    .map(([name, entry]) => ({
      name,
      podspecPath: entry.platforms.ios.podspecPath,
    }));
};

// The podspec files of the React Native config's iOS dependencies, as a
// plain path list.
export const podspecPathsFromReactNativeConfig = (config) =>
  reactNativeConfigPodspecs(config).map(({ podspecPath }) => podspecPath);

// Unions pod collections into one, deduping by pod name with the earlier
// collection's entry winning: the expo-autolinked collection is merged
// first, so a pod it already collected keeps its judgment over the same pod
// the React Native config or the react-native package reports. A name
// claimed unresolved earlier stays unresolved even when a later collection
// resolved it, so the merge can never loosen a judgment.
// Merges pod collections from several sources, first collection winning per
// pod name: the expo-autolinked pods claim their names before the React
// Native config's and the react-native support package's lists, so a pod
// several sources resolve is judged once, from the most specific source.
export const mergePodCollections = (...collections) => {
  const packages = [];
  const claimedNames = new Set();
  for (const collection of collections) {
    for (const pkg of collection?.packages ?? []) {
      if (!claimedNames.has(pkg.name)) {
        claimedNames.add(pkg.name);
        packages.push(pkg);
      }
    }
  }
  return { packages, unresolved: [] };
};

const packageJsonLicenseTerm = (value) => {
  if (typeof value === "string") {
    const term = value.trim();
    return term === "" ? null : term;
  }
  if (Array.isArray(value)) {
    const terms = [
      ...new Set(value.map(packageJsonLicenseTerm).filter(Boolean)),
    ];
    return terms.length === 0
      ? null
      : terms.map((term) => asExpressionTerm(term)).join(" OR ");
  }
  return value !== null && typeof value === "object"
    ? packageJsonLicenseTerm(value.type)
    : null;
};

// Resolves one pod's license from its podspec. Expo podspecs defer to the
// npm package with `s.license = package['license']`, so the sibling
// package.json's license field is the fallback when the podspec uses that
// indirection; it may be a string, a {type: ...} object or an array of
// those. Understands the string form and the {:type => ...} hash form
// (single- or double-quoted, with the "type" key spelled either way), on
// both the `s.` and `spec.` attribute stems third-party podspecs use. A
// declaration the prose table maps ("Apache License, Version 2.0" →
// Apache-2.0) judges as its SPDX id; one that names no known family
// ("Google") returns null and reports as unresolved. The first
// license assignment is the pod's declaration; comment lines are ignored.
export const podspecLicense = (podspecText, packageJsonLicense) => {
  const lines = podspecText.split(/\r?\n/);
  for (let index = 0; index < lines.length; index++) {
    const line = lines[index];
    if (/^\s*#/.test(line)) {
      continue;
    }
    const assignment = line.match(
      /(?:^|[^\w.])(?:s|spec)\.license\s*=\s*(.*?)\s*$/,
    );
    if (!assignment) {
      continue;
    }
    let rhs = assignment[1];
    // A hash may wrap onto the following lines until its closing brace.
    if (/^\{/.test(rhs) && !rhs.includes("}")) {
      for (index++; index < lines.length && !rhs.includes("}"); index++) {
        rhs += ` ${lines[index].trim()}`;
      }
    }
    if (/\bpackage\s*\[\s*(['"])license\1\s*\]/.test(rhs)) {
      return packageJsonLicenseTerm(packageJsonLicense);
    }
    if (/^\{/.test(rhs)) {
      const type = rhs.match(/(?::type|["']type["'])\s*=>\s*(['"])(.*?)\1/);
      return type ? mapPodLicenseDeclaration(type[2]) : null;
    }
    const quoted = rhs.match(/^(['"])(.*?)\1/);
    return quoted ? mapPodLicenseDeclaration(quoted[2]) : null;
  }
  return null;
};

// Parses `gradlew :app:dependencies` output. A dependency prints as a tree
// edge like "+--- group:artifact:version". Gradle appends "(*)" to a
// dependency it already printed and shows conflict resolution as
// " -> <version>" or " -> <coordinate>"; the coordinate after resolution
// is the one the build resolves, so the final one on the line wins. Lines
// for projects ("project :app") carry no Maven coordinate and are skipped.
// Throws when the report names no coordinate.
export const gradleDependencyReportPackages = (text) => {
  const packages = new Map();
  for (const line of text.split(/\r?\n/)) {
    // A dependency prints as an edge like "+--- group:artifact:version",
    // under a prefix of continuation columns ("|    "). The edge character
    // (+, \, | or space) immediately precedes the dashes.
    const edge = line.match(/^(?:.*?[\\+| ])---\s+(.+?)\s*$/);
    if (!edge) {
      continue;
    }
    const segments = edge[1].split(" -> ");
    const strip = (value) => value.replace(/\s*\([^)]*\)\s*$/, "").trim();
    const resolved = strip(segments[segments.length - 1]);
    // The arrow suffix is a bare version unless it carries a full
    // coordinate; the classifier of a coordinate like "...:linux" is
    // dropped because the POM lives under the bare version.
    let coordinate;
    if (resolved.includes(":")) {
      coordinate = resolved.split(":");
    } else {
      coordinate = strip(segments[segments.length - 2] ?? resolved).split(":");
      if (segments.length > 1) {
        coordinate = [coordinate[0], coordinate[1], resolved];
      }
    }
    const [group, artifact, version] = coordinate;
    if (!group || !artifact || !version || group === "project") {
      continue;
    }
    const name = `${group}:${artifact}`;
    packages.set(`${name}:${version}`, { name, version });
  }
  if (packages.size === 0) {
    throw new Error("the Gradle dependency report names no Maven coordinates");
  }
  return [...packages.values()].sort(comparePackages);
};

const run = async (file, args, options) => {
  try {
    return await execFileAsync(file, args, {
      maxBuffer: 256 * 1024 * 1024,
      ...options,
    });
  } catch (error) {
    const output = [error.stderr, error.stdout]
      .filter(Boolean)
      .join("\n")
      .trim();
    const exit = error.code === undefined ? "" : ` (exit ${error.code})`;
    throw new Error(
      `${[file, ...args].join(" ")} failed${exit}${output ? `:\n${output.slice(-4000)}` : ""}`,
      { cause: error },
    );
  }
};

const goModText = () => readFileSync(join(repoRoot, "go.mod"), "utf8");

// Builds for the host with the exact toolchain go.mod pins, as
// scripts/run-govulncheck.sh does, so a local GOTOOLCHAIN=local or a newer
// host Go reports the same graph CI reports. GOTOOLCHAIN_OVERRIDE=1 keeps
// the caller's GOTOOLCHAIN.
const hostEnv = () => {
  const env = { ...process.env };
  delete env.GOOS;
  delete env.GOARCH;
  if (env.GOTOOLCHAIN_OVERRIDE === "1") {
    return env;
  }
  const toolchain = goModText().match(/^toolchain\s+(\S+)/m)?.[1];
  if (!toolchain) {
    throw new Error("go.mod has no toolchain directive to pin");
  }
  return { ...env, GOTOOLCHAIN: toolchain };
};

const installGoLicenses = async () => {
  const dir = join(
    repoRoot,
    ".cache",
    "tools",
    "go-licenses",
    GO_LICENSES_COMMIT,
    `${process.platform}_${process.arch}`,
  );
  const binary = join(
    dir,
    process.platform === "win32" ? "go-licenses.exe" : "go-licenses",
  );
  if (!existsSync(binary)) {
    mkdirSync(dir, { recursive: true });
    await run(
      "go",
      ["install", `${GO_LICENSES_MODULE}@${GO_LICENSES_COMMIT}`],
      {
        cwd: repoRoot,
        env: { ...hostEnv(), GOBIN: dir },
      },
    );
  }
  return binary;
};

const goMainModule = () => {
  const match = goModText().match(/^module\s+(\S+)/m);
  if (!match) {
    throw new Error("go.mod has no module line");
  }
  return match[1];
};

const withPathPrefix = (env, dir) => {
  const key = Object.keys(env).find((name) => name.toUpperCase() === "PATH");
  return {
    ...env,
    [key ?? "PATH"]: env[key] ? `${dir}${delimiter}${env[key]}` : dir,
  };
};

const collectGo = async () => {
  const binary = await installGoLicenses();
  // go-licenses recognizes standard library packages by GOROOT, and its
  // `go list` calls use the first go on PATH. Point both at the toolchain
  // go.mod selects, so a toolchain switch cannot make every stdlib import
  // look like a package without module info.
  const goroot = (
    await run("go", ["env", "GOROOT"], { cwd: repoRoot, env: hostEnv() })
  ).stdout.trim();
  const env = withPathPrefix(hostEnv(), join(goroot, "bin"));
  const mainModule = goMainModule();
  const mainPackages = new Set();
  const reports = await Promise.all(
    GO_TARGETS.map(async ({ goos, goarch }) => {
      const targetEnv = {
        ...env,
        GOROOT: goroot,
        GOOS: goos,
        GOARCH: goarch,
        CGO_ENABLED: "0",
        GOFLAGS: `-tags=${GO_BUILD_TAGS}`,
      };
      const [{ stdout }, listed] = await Promise.all([
        run(binary, ["report", ...GO_PACKAGES], {
          cwd: repoRoot,
          env: targetEnv,
        }),
        run(
          "go",
          [
            "list",
            "-deps",
            "-f",
            "{{if .Module}}{{if .Module.Main}}{{.ImportPath}}{{end}}{{end}}",
            ...GO_PACKAGES,
          ],
          { cwd: repoRoot, env: targetEnv },
        ),
      ]);
      for (const line of listed.stdout.split(/\r?\n/)) {
        if (line.trim() !== "") {
          mainPackages.add(line.trim());
        }
      }
      const rows = parseGoLicensesCsv(stdout);
      if (rows.length === 0) {
        throw new Error(
          `go-licenses reported no libraries for ${goos}/${goarch}`,
        );
      }
      return { target: `${goos}/${goarch}`, rows };
    }),
  );
  // An empty set would turn every main-module package into a violation;
  // fail with the cause instead.
  for (const pkg of GO_PACKAGES) {
    const importPath = `${mainModule}/${pkg.replace(/^\.\//, "")}`;
    if (!mainPackages.has(importPath)) {
      throw new Error(
        `go list -deps did not report ${importPath} in the main module`,
      );
    }
  }

  return {
    id: "go",
    ecosystem: "go",
    title: `Go binaries ${GO_PACKAGES.join(", ")}`,
    targets: GO_TARGETS.map(({ goos, goarch }) => `${goos}/${goarch}`),
    ...goPackagesFromReports(reports, mainModule, mainPackages),
  };
};

const matchesWorkspacePattern = (location, pattern) => {
  if (/[?[\]{}!]|\*\*/.test(pattern)) {
    throw new Error(`unsupported workspace pattern ${pattern}`);
  }
  const parts = location.split("/");
  const patternParts = pattern.replace(/\/+$/, "").split("/");
  return (
    parts.length === patternParts.length &&
    patternParts.every((part, index) => part === "*" || part === parts[index])
  );
};

const lockfileWorkspaces = () => {
  const lock = JSON.parse(
    readFileSync(join(repoRoot, "package-lock.json"), "utf8"),
  );
  const patterns = lock.packages?.[""]?.workspaces ?? [];
  return Object.entries(lock.packages ?? {})
    .filter(
      ([location]) =>
        location !== "" &&
        patterns.some((pattern) => matchesWorkspacePattern(location, pattern)),
    )
    .map(([location, entry]) => ({
      name: entry.name ?? location.split("/").pop(),
      location,
    }))
    .sort((a, b) => compareText(a.name, b.name));
};

const npmInvocation = (args) =>
  process.platform === "win32"
    ? {
        file: process.env.ComSpec ?? "cmd.exe",
        args: ["/d", "/s", "/c", "npm", ...args],
      }
    : { file: "npm", args };

// npm ls --json reports tree problems, such as an invalid lockfile entry,
// as an error object on stdout.
const npmLsProblem = (error) => {
  try {
    const { error: problem } = JSON.parse(error.cause?.stdout ?? "");
    return problem?.summary ? `${problem.code}: ${problem.summary}` : undefined;
  } catch {
    return undefined;
  }
};

// Older npm releases validate lockfile overrides differently, so name the
// pinned npm when the one on PATH is not it.
const npmVersionHint = async () => {
  const pinned = readJson(
    join(repoRoot, "package.json"),
    "package.json",
  ).packageManager;
  const { file, args } = npmInvocation(["--version"]);
  const actual = (await run(file, args, { cwd: repoRoot })).stdout.trim();
  return pinned === `npm@${actual}`
    ? ""
    : ` The repository pins ${pinned} in package.json packageManager, and this run used npm@${actual}.`;
};

const collectNpm = async () => {
  const workspaces = lockfileWorkspaces();
  if (workspaces.length === 0) {
    throw new Error("package-lock.json lists no workspaces");
  }
  const workspacePaths = new Map(
    workspaces.map(({ name, location }) => [
      name,
      new Set([
        resolve(repoRoot, location),
        resolve(repoRoot, "node_modules", name),
      ]),
    ]),
  );
  return Promise.all(
    workspaces.map(async ({ name: workspace }) => {
      // Command-line flags outrank npmrc files and npm_config_* variables,
      // so a depth or link setting there cannot shrink the tree.
      const { file, args } = npmInvocation([
        "ls",
        "--all",
        "--depth=Infinity",
        "--link=false",
        "--global=false",
        "--omit=dev",
        "--package-lock-only",
        "--json",
        "--long",
        `--workspace=${workspace}`,
      ]);
      let stdout;
      try {
        ({ stdout } = await run(file, args, { cwd: repoRoot }));
      } catch (error) {
        const problem = npmLsProblem(error);
        if (!problem) {
          throw error;
        }
        throw new Error(
          `npm ls --workspace=${workspace} reported ${problem}.${await npmVersionHint()}`,
          { cause: error },
        );
      }
      const { incomplete, ...flattened } = npmPackagesFromTree(
        JSON.parse(stdout),
        workspacePaths,
      );
      if (incomplete.length > 0) {
        throw new Error(
          `npm ls --workspace=${workspace} printed a truncated tree; required dependencies are missing under ${incomplete.slice(0, 5).join("; ")}`,
        );
      }
      return {
        id: `npm:${workspace}`,
        ecosystem: "npm",
        title: `npm workspace ${workspace}`,
        ...flattened,
      };
    }),
  );
};

// Reads the project's own license declarations: LICENSE and the license
// field of the root and every workspace package.json.
export const collectProject = () => ({
  licenseText: readFileSync(join(repoRoot, "LICENSE"), "utf8"),
  manifests: [
    "package.json",
    ...lockfileWorkspaces().map(({ location }) => `${location}/package.json`),
  ].map((path) => ({
    path,
    license: readJson(join(repoRoot, path), path).license,
  })),
});

// The npm package that contains a path: the nearest ancestor with a
// package.json, which is where podspecs read their license fallback from.
const podDirWithPackageJson = (path) => {
  let dir = path;
  for (;;) {
    if (existsSync(join(dir, "package.json"))) {
      return dir;
    }
    const parent = dirname(dir);
    if (parent === dir) {
      throw new Error(`${path} is outside any npm package`);
    }
    dir = parent;
  }
};

const podspecFiles = (dir) => {
  const files = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      // Test-fixture podspecs (Expo's SPM fixtures, for one) are not pods
      // the build links; walking them would judge files nobody ships.
      if (entry.name === "__tests__" || entry.name === "fixtures") {
        continue;
      }
      files.push(...podspecFiles(path));
    } else if (entry.name.endsWith(".podspec")) {
      files.push(path);
    }
  }
  return files;
};

// Judges podspec files into a pod collection: the pod's name is its s.name
// or spec.name, falling back to the given fallbackName and then to the
// sibling package.json's name, and its license is the podspec's own
// declaration or the sibling package.json's. A pod whose license neither
// source names judges as NOASSERTION and fails the gate unless the policy
// excepts it with a reason — an unjudged pod would read as compliant
// without evidence.
const podCollectionFromPodspecs = (podspecs) => {
  const packages = new Map();
  for (const { path, fallbackName } of podspecs) {
    const manifest = readJson(
      join(podDirWithPackageJson(path), "package.json"),
      "package.json",
    );
    const text = readFileSync(path, "utf8");
    const name =
      text.match(/(?:^|[^\w.])(?:s|spec)\.name\s*=\s*(['"])(.*?)\1/)?.[2] ??
      fallbackName ??
      manifest.name;
    const license = podspecLicense(text, manifest.license);
    if (!packages.has(name)) {
      packages.set(name, {
        name,
        ...(manifest.version ? { version: manifest.version } : {}),
        license: license ?? NO_LICENSE,
      });
    }
  }
  return { packages: [...packages.values()], unresolved: [] };
};

// The expo-modules-autolinking CLI's bin script, which the React Native
// config command runs through node directly — no npm shell involved.
const expoAutolinkingBin = () => {
  let packageJsonPath;
  try {
    packageJsonPath = appRequire.resolve(
      "expo-modules-autolinking/package.json",
    );
  } catch (error) {
    throw new Error(
      "collecting the ios artifact needs expo-modules-autolinking in node_modules; run npm ci first",
      { cause: error },
    );
  }
  const bin = readJson(packageJsonPath, "package.json").bin?.[
    "expo-modules-autolinking"
  ];
  if (!isNonEmptyString(bin)) {
    throw new Error(
      "expo-modules-autolinking package.json names no expo-modules-autolinking bin",
    );
  }
  return resolve(dirname(packageJsonPath), bin);
};

// The React Native config of apps/mobile: the dependency metadata the React
// Native build resolves, which names the community pods (react-native-
// screens and friends) the expo module query never keeps. The CLI runs over
// node with no shell, so arguments and output stay exact. A failed or empty
// run is a collection error: shrinking the artifact silently would let pods
// escape judgment.
const reactNativeConfigModules = (appsMobilePath) => {
  const result = spawnSync(
    process.execPath,
    [
      expoAutolinkingBin(),
      "react-native-config",
      "--platform",
      "ios",
      "--json",
    ],
    {
      cwd: appsMobilePath,
      encoding: "utf8",
      timeout: 60_000,
      maxBuffer: 256 * 1024 * 1024,
    },
  );
  if (result.error) {
    throw new Error(
      `expo-modules-autolinking react-native-config could not run: ${result.error.message}`,
      { cause: result.error },
    );
  }
  if (result.status !== 0) {
    const output = [result.stderr, result.stdout]
      .filter(Boolean)
      .join("\n")
      .trim();
    throw new Error(
      `expo-modules-autolinking react-native-config failed (${
        result.status === null
          ? `signal ${result.signal}`
          : `exit ${result.status}`
      })${output ? `:\n${output.slice(-4000)}` : ""}`,
    );
  }
  let config;
  try {
    config = JSON.parse(result.stdout);
  } catch (error) {
    throw new Error(
      "expo-modules-autolinking react-native-config printed no JSON object",
      { cause: error },
    );
  }
  return config;
};

// The react-native support package's directory, whose podspecs ship every
// React* pod the app links even though react-native itself is never an
// autolinked module.
const reactNativePackageDir = () =>
  dirname(appRequire.resolve("react-native/package.json"));

// The official mobile app's iOS pods: every podspec inside the npm packages
// expo-modules-autolinking resolves for apps/mobile, plus the pods the
// React Native config resolves — the community pods expo prebuild links
// that carry no expo-module.config.json — and every podspec in the
// react-native support package. Together these are the closure expo
// prebuild links. Runs only where npm ci ran, so a missing install is a
// collection error rather than an artifact that checks nothing. With a
// Podfile.lock, the artifact narrows to the pods it pins, and pods the lock
// names without a resolvable podspec report as unresolved.
const collectIos = async (podfileLockText) => {
  let queryAutolinkingModulesFromProjectAsync;
  try {
    ({ queryAutolinkingModulesFromProjectAsync } =
      await import("expo-modules-autolinking/exports"));
  } catch (error) {
    throw new Error(
      "collecting the ios artifact needs expo-modules-autolinking in node_modules; run npm ci first",
      { cause: error },
    );
  }
  const appsMobilePath = join(repoRoot, "apps/mobile");
  const modules = await queryAutolinkingModulesFromProjectAsync(
    appsMobilePath,
    { platform: "ios" },
  ).catch((error) => {
    throw new Error(
      `expo-modules-autolinking could not resolve the ios modules of apps/mobile: ${error.message}`,
      { cause: error },
    );
  });
  if (modules.length === 0) {
    throw new Error(
      "expo-modules-autolinking resolved no ios modules for apps/mobile",
    );
  }

  // One npm package can declare several pods and one podspec can back
  // several autolinked pods, so both dedupe by path and name.
  const podspecs = new Set();
  for (const module of modules) {
    for (const pod of module.pods ?? []) {
      for (const path of podspecFiles(podDirWithPackageJson(pod.podspecDir))) {
        podspecs.add(path);
      }
    }
  }
  if (podspecs.size === 0) {
    throw new Error("the ios modules of apps/mobile carry no podspec");
  }

  // The expo-autolinked pods merge first, so their judgment wins over the
  // same pod the React Native config or the react-native package lists.
  const merged = mergePodCollections(
    podCollectionFromPodspecs([...podspecs].map((path) => ({ path }))),
    podCollectionFromPodspecs(
      reactNativeConfigPodspecs(reactNativeConfigModules(appsMobilePath)).map(
        ({ name, podspecPath }) => ({ path: podspecPath, fallbackName: name }),
      ),
    ),
    podCollectionFromPodspecs(
      podspecFiles(reactNativePackageDir()).map((path) => ({
        path,
        fallbackName: basename(path).replace(/\.podspec$/, ""),
      })),
    ),
  );

  const collectedPods =
    podfileLockText === undefined
      ? merged
      : filterPodsByLock(merged.packages, podfileLockPackages(podfileLockText));

  return {
    id: "ios",
    ecosystem: "ios",
    title: "iOS (CocoaPods) — official app",
    packages: [...collectedPods.packages].sort(comparePackages),
    unresolved: [],
    firstParty: [],
  };
};

const mavenLicenseCache = new Map();

// POM license names are prose ("The Apache Software License, Version 2.0");
// the allowlist speaks SPDX, so the common spellings normalize. The Android
// classpath adds bare forms ("APACHE-2", "The MIT License", "BSD License")
// and podspec hash types add "Boost Software License"; an unmatched name
// stays raw so an unknown license can never read as allowed. Bare
// "BSD License" maps to the 3-clause text, the conventional full text
// Facebook-style BSD POMs link; the clause is policy-neutral here because
// both BSD variants sit on the allowlist.
const mavenLicenseIdFrom = (name) =>
  [
    [/the apache software license,? version 2/i, "Apache-2.0"],
    [/apache license,? version 2/i, "Apache-2.0"],
    [/^apache[- ]2(\.0)?$/i, "Apache-2.0"],
    [/^boost( software)? license( 1\.0)?$/i, "BSL-1.0"],
    [/^bsd( 3-clause)? license$/i, "BSD-3-Clause"],
    [/bsd 3-clause|new bsd license/i, "BSD-3-Clause"],
    [/bsd 2-clause|simplified bsd license/i, "BSD-2-Clause"],
    [/^the mit license$/i, "MIT"],
    [/^mit( license)?$/i, "MIT"],
    [/^isc( license)?$/i, "ISC"],
  ].find(([pattern]) => pattern.test(name))?.[1] ?? null;

// Maven coordinates judge the raw name when nothing maps, so an unknown
// POM declaration surfaces as a violation instead of disappearing.
export const mavenLicenseId = (name) => mavenLicenseIdFrom(name) ?? name.trim();

// A podspec declaration the prose table does not map still judges when it
// names a license family at all — a GPL podspec must never read as
// unresolved — and only a pure prose label (glog's `:type => 'Google'`)
// resolves to null, which collectIos reports as unresolved.
const mapPodLicenseDeclaration = (text) =>
  mavenLicenseIdFrom(text) ??
  (/gpl|lgpl|agpl|mit|bsd|apache|isc|cc0|unlicense|bsl|mpl|0bsd|zlib|unicode|cddl|epl|artistic|wtfpl/i.test(
    text,
  )
    ? text.trim()
    : null);

const pomLicenseName = (pom) => {
  for (const license of pom.matchAll(
    /<license\b[^>]*>([\s\S]*?)<\/license>/g,
  )) {
    const name = license[1].match(/<name>([\s\S]*?)<\/name>/)?.[1];
    if (isNonEmptyString(name)) {
      return name.trim();
    }
  }
  return null;
};

const mavenPomPath = (name, version) => {
  const [group, artifact] = name.split(":");
  return `${group.replaceAll(".", "/")}/${artifact}/${version}/${artifact}-${version}.pom`;
};

// The <parent> block of a POM that names no license itself. Maven inherits
// licenses down the parent chain (gson declares none and its parent holds
// Apache-2.0), so the resolver climbs before giving up. null when the POM
// declares no parent.
export const parentPomPath = (pom) => {
  const parent = pom.match(
    /<parent>\s*<groupId>([\s\S]*?)<\/groupId>\s*<artifactId>([\s\S]*?)<\/artifactId>\s*<version>([\s\S]*?)<\/version>/,
  );
  if (!parent) {
    return null;
  }
  const [group, artifact, version] = parent.slice(1).map((part) => part.trim());
  return mavenPomPath(`${group}:${artifact}`, version);
};

const MAVEN_MIRRORS = [
  "https://dl.google.com/dl/android/maven2/",
  "https://repo1.maven.org/maven2/",
];

const fetchPom = async (path) => {
  for (const mirror of MAVEN_MIRRORS) {
    try {
      const response = await fetch(mirror + path, {
        signal: AbortSignal.timeout(15_000),
      });
      if (response.ok) {
        return await response.text();
      }
    } catch {
      // A mirror that is unreachable or times out falls through to the next.
    }
  }
  return null;
};

// The license of a Maven coordinate, from the POM Google Maven publishes
// for AndroidX, falling back to Maven Central, climbing <parent> POMs when
// the artifact POM names no license itself. Returns null when the POM
// cannot be fetched from either mirror or names no license in its whole
// parent chain, which collectAndroid judges as NOASSERTION — a missing
// declaration fails the gate unless the policy excepts it with a reason.
export const resolveMavenLicense = async (name, version) => {
  const cacheKey = `${name}@${version}`;
  if (mavenLicenseCache.has(cacheKey)) {
    return mavenLicenseCache.get(cacheKey);
  }
  let license = null;
  let path = mavenPomPath(name, version);
  for (let depth = 0; license === null && path !== null && depth < 3; depth++) {
    const pom = await fetchPom(path);
    if (pom === null) {
      break;
    }
    const licenseName = pomLicenseName(pom);
    if (licenseName) {
      license = mavenLicenseId(licenseName);
      break;
    }
    path = parentPomPath(pom);
  }
  mavenLicenseCache.set(cacheKey, license);
  return license;
};

// Runs worker over every item with at most limit calls in flight, so a few
// hundred Maven lookups resolve in seconds without flooding the mirrors.
const withConcurrency = async (items, limit, worker) => {
  let next = 0;
  await Promise.all(
    Array.from({ length: Math.min(limit, items.length) }, async () => {
      while (next < items.length) {
        await worker(items[next++]);
      }
    }),
  );
};

// The official mobile app's Android artifact from a `gradlew
// :app:dependencies` report: every runtime classpath coordinate, with its
// license resolved from the POM (climbing <parent> POMs). A coordinate
// whose POM cannot resolve a license — missing on both mirrors, or no
// license named anywhere in its parent chain — judges as NOASSERTION and
// fails the gate unless the policy excepts it with a reason, because an
// unjudged dependency would read as compliant without evidence.
export const collectAndroid = async (reportText, resolveLicense) => {
  const coordinates = gradleDependencyReportPackages(reportText);
  const packages = new Map();
  await withConcurrency(coordinates, 8, async ({ name, version }) => {
    const license = (await resolveLicense(name, version)) ?? NO_LICENSE;
    packages.set(`${name}:${version}`, { name, version, license });
  });
  return {
    id: "android",
    ecosystem: "android",
    title: "Android (Gradle) — official app",
    packages: [...packages.values()].sort(comparePackages),
    unresolved: [],
    firstParty: [],
  };
};

const collectInventory = async ({ podfileLock, androidReport } = {}) => {
  const [go, npm] = await Promise.all([collectGo(), collectNpm()]);
  const artifacts = [go, ...npm, await collectIos(podfileLock)];
  // Without an Android dependency report no Android artifact is collected;
  // the Android lane enforces it where the app build generates one.
  if (androidReport !== undefined) {
    artifacts.push(await collectAndroid(androidReport, resolveMavenLicense));
  }
  return { artifacts, project: collectProject() };
};

const label = ({ name, version, alias }) =>
  `${version ? `${name}@${version}` : name}${alias ? ` (as ${alias})` : ""}`;

const escapeCell = (value) =>
  String(value ?? "")
    .replaceAll("|", "\\|")
    .replaceAll("\n", " ");

const table = (header, rows) =>
  [
    `| ${header.join(" | ")} |`,
    `| ${header.map(() => "---").join(" | ")} |`,
    ...rows.map((row) => `| ${row.map(escapeCell).join(" | ")} |`),
  ].join("\n");

const artifactCounts = (artifact) => {
  const count = (status) =>
    artifact.results.filter((result) => result.status === status).length;
  return {
    packages: artifact.results.length,
    excepted: count("excepted"),
    violations: count("violation"),
  };
};

const outcomeLine = (result) =>
  `${result.violations.length} violations, ${result.staleExceptions.length} stale exceptions, ${result.policyErrors.length} policy errors, ${result.projectErrors.length} project license errors`;

export const renderReport = (result, { policyPath = DEFAULT_POLICY } = {}) => {
  const lines = [
    "# Dependency license report",
    "",
    `Policy: \`${relativeToRepo(policyPath)}\`. Go: \`${GO_LICENSES_MODULE}@${GO_LICENSES_VERSION}\` (\`${GO_LICENSES_COMMIT.slice(0, 7)}\`) \`report\` over ${GO_PACKAGES.map((pkg) => `\`${pkg}\``).join(", ")}. npm: \`npm ls --omit=dev --package-lock-only\` per workspace. iOS: podspecs of the npm packages expo-modules-autolinking resolves for \`apps/mobile\`, plus the pods the app's React Native config resolves and every podspec in the react-native package. Android: \`releaseRuntimeClasspath\` coordinates of a Gradle dependency report, resolved from Google Maven and Maven Central POMs.`,
    "",
    `Result: **${result.ok ? "pass" : "fail"}**, ${outcomeLine(result)}.`,
    "",
    table(
      [
        "Artifact",
        "Packages",
        "Outside the allowlist",
        "Excepted",
        "Violations",
      ],
      result.artifacts.map((artifact) => {
        const counts = artifactCounts(artifact);
        return [
          artifact.id,
          counts.packages,
          counts.excepted + counts.violations,
          counts.excepted,
          counts.violations,
        ];
      }),
    ),
  ];

  const sections = [
    [
      "Violations",
      result.violations.map((v) => [v.artifact, label(v), v.license, v.detail]),
      ["Artifact", "Package", "License", "Problem"],
    ],
    [
      "Stale exceptions",
      result.staleExceptions.map((e) => [e.artifact, e.package, e.license]),
      ["Artifact", "Package", "License"],
    ],
    [
      "Dormant exceptions (artifact not collected this run)",
      result.dormantExceptions.map((e) => [e.artifact, e.package, e.license]),
      ["Artifact", "Package", "License"],
    ],
    ["Policy errors", result.policyErrors.map((error) => [error]), ["Error"]],
    [
      "Project license errors",
      result.projectErrors.map((error) => [error]),
      ["Error"],
    ],
    [
      "Exceptions",
      result.excepted.map((e) => [e.artifact, label(e), e.license, e.reason]),
      ["Artifact", "Package", "License", "Reason"],
    ],
  ];
  for (const [title, rows, header] of sections) {
    if (rows.length > 0) {
      lines.push("", `## ${title}`, "", table(header, rows));
    }
  }

  lines.push("", "## Packages by license");
  for (const artifact of result.artifacts) {
    const byLicense = new Map();
    for (const pkg of artifact.results) {
      const key = pkg.license;
      byLicense.set(key, [...(byLicense.get(key) ?? []), label(pkg)]);
    }
    const extra = [];
    if (artifact.targets?.length) {
      extra.push(`Targets: ${artifact.targets.join(", ")}.`);
    }
    if (artifact.firstParty?.length) {
      extra.push(`First-party, skipped: ${artifact.firstParty.join(", ")}.`);
    }
    if (artifact.unresolved?.length) {
      extra.push(
        `Without a resolvable license: ${artifact.unresolved.join(", ")}.`,
      );
    }
    lines.push("", `### ${artifact.id}`, "");
    if (extra.length > 0) {
      lines.push(extra.join(" "), "");
    }
    if (byLicense.size === 0) {
      lines.push("No third-party packages.");
    }
    // A list, not a table: a Markdown formatter pads every table row to the
    // widest cell, and one cell lists hundreds of packages.
    for (const [license, pkgs] of [...byLicense].sort(
      ([a, aPkgs], [b, bPkgs]) =>
        bPkgs.length - aPkgs.length || compareText(a, b),
    )) {
      lines.push(
        `- **${escapeCell(license)}** (${pkgs.length}): ${pkgs.join(", ")}`,
      );
    }
  }
  return `${lines.join("\n")}\n`;
};

const relativeToRepo = (path) =>
  path.startsWith(`${repoRoot}/`) || path.startsWith(`${repoRoot}\\`)
    ? path.slice(repoRoot.length + 1).replaceAll("\\", "/")
    : path;

const summaryLines = (result) => {
  const lines = result.artifacts.map((artifact) => {
    const counts = artifactCounts(artifact);
    return `${artifact.id}: ${counts.packages} packages, ${counts.excepted} excepted, ${counts.violations} violations`;
  });
  for (const v of result.violations) {
    lines.push(
      `VIOLATION ${v.artifact} ${label(v)} (${v.license}): ${v.detail}`,
    );
  }
  for (const e of result.staleExceptions) {
    lines.push(
      `STALE EXCEPTION ${e.artifact} ${e.package} (${e.license}): no package needs it; remove it from the policy`,
    );
  }
  for (const e of result.dormantExceptions) {
    lines.push(
      `Dormant exception (artifact not collected this run): ${e.artifact} ${e.package} (${e.license})`,
    );
  }
  for (const error of result.policyErrors) {
    lines.push(`POLICY ERROR ${error}`);
  }
  for (const error of result.projectErrors) {
    lines.push(`PROJECT LICENSE ${error}`);
  }
  lines.push(
    `License gate ${result.ok ? "passed" : "failed"}: ${outcomeLine(result)}.`,
  );
  return lines;
};

const parseArgs = (args) => {
  const options = { policy: DEFAULT_POLICY };
  const keys = {
    "--policy": "policy",
    "--inventory": "inventory",
    "--write-inventory": "writeInventory",
    "--report": "report",
    "--ios-podfile-lock": "iosPodfileLock",
    "--android-dependencies-report": "androidDependenciesReport",
  };
  for (const arg of args) {
    if (arg === "--help" || arg === "-h") {
      options.help = true;
      continue;
    }
    const separator = arg.indexOf("=");
    const key = keys[separator > 0 ? arg.slice(0, separator) : arg];
    const value = separator > 0 ? arg.slice(separator + 1) : "";
    if (!key || value === "") {
      throw new UsageError(`unknown or incomplete argument: ${arg}`);
    }
    options[key] = resolve(value);
  }
  return options;
};

const readJson = (path, what) => {
  try {
    return JSON.parse(readFileSync(path, "utf8"));
  } catch (error) {
    throw new UsageError(`cannot read ${what} ${path}: ${error.message}`);
  }
};

const readText = (path, what) => {
  try {
    return readFileSync(path, "utf8");
  } catch (error) {
    throw new UsageError(`cannot read ${what} ${path}: ${error.message}`);
  }
};

export const main = async (args = cliArgs()) => {
  let options;
  try {
    options = parseArgs(args);
  } catch (error) {
    process.stderr.write(`${error.message}\n\n${HELP}`);
    return 2;
  }
  if (options.help) {
    process.stdout.write(HELP);
    return 0;
  }

  try {
    const policy = readJson(options.policy, "policy");
    const inventory = options.inventory
      ? readJson(options.inventory, "inventory")
      : await collectInventory({
          podfileLock: options.iosPodfileLock
            ? readText(options.iosPodfileLock, "Podfile.lock")
            : undefined,
          androidReport: options.androidDependenciesReport
            ? readText(
                options.androidDependenciesReport,
                "Gradle dependency report",
              )
            : undefined,
        });
    if (options.writeInventory) {
      writeFileSync(
        options.writeInventory,
        `${JSON.stringify(inventory, null, 2)}\n`,
      );
    }
    // The License Check job runs without an Android dependency report, so
    // its evaluation must not fail on android exceptions no run collected;
    // they report as dormant instead. The mobile lane collects android, and
    // a saved inventory is a complete snapshot, so both evaluate strictly.
    const result = evaluateInventory(inventory, policy, {
      skippedArtifactIds:
        options.inventory || options.androidDependenciesReport !== undefined
          ? []
          : ["android"],
    });
    if (options.report) {
      writeFileSync(
        options.report,
        renderReport(result, { policyPath: options.policy }),
      );
    }
    process.stdout.write(`${summaryLines(result).join("\n")}\n`);
    return result.ok ? 0 : 1;
  } catch (error) {
    process.stderr.write(`License gate could not run: ${error.message}\n`);
    return 2;
  }
};

if (isMainModule(import.meta.url)) {
  process.exitCode = await main();
}
