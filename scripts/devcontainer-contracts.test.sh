#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly DEVCONTAINER_JSON=".devcontainer/devcontainer.json"
readonly DEVCONTAINER_LOCK=".devcontainer/devcontainer-lock.json"
readonly DEVCONTAINER_DOCKERFILE=".devcontainer/Dockerfile"
readonly DEVCONTAINER_ON_CREATE=".devcontainer/on-create.sh"
readonly DEVCONTAINER_POST_CREATE=".devcontainer/post-create.sh"
readonly DEVCONTAINER_VSCODIUM_LAUNCHER="scripts/devcontainer-vscodium.sh"

assert_devcontainer_node_feature() {
	local file="$1"
	local description="devcontainer.json must include the official devcontainers Node feature with a version option"
	local status rc=0

	if _contract_file_missing "$file"; then
		return 0
	fi
	if [[ ! -f "$file" ]]; then
		contract_record_failure "$description" "$file" "status" "missing"
		_contract_record_missing_auto "$file"
		return 0
	fi

	set +e
	status="$(
		node --input-type=module - "$file" <<'NODE'
import fs from "node:fs";
import { parseJsonc } from "./scripts/lib/jsonc.mjs";

const file = process.argv[2];
const source = fs.readFileSync(file, "utf8");

let parsed;
try {
  parsed = parseJsonc(source);
} catch (error) {
  console.log(`invalid-jsonc: ${error.message}`);
  process.exit(0);
}

if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
  console.log("invalid-shape: root is not an object");
  process.exit(0);
}

const features = parsed.features;
if (!features || typeof features !== "object" || Array.isArray(features)) {
  console.log("missing-features-map");
  process.exit(0);
}

const nodeFeaturePattern = /^ghcr\.io\/devcontainers\/features\/node:[0-9]+(?:\.[0-9]+){0,2}$/;
const nodeFeatureKey = Object.keys(features).find((key) => nodeFeaturePattern.test(key));

if (!nodeFeatureKey) {
  console.log("missing-official-devcontainers-node-feature");
  process.exit(0);
}

const nodeOptions = features[nodeFeatureKey];
if (!nodeOptions || typeof nodeOptions !== "object" || Array.isArray(nodeOptions)) {
  console.log(`invalid-node-feature-options: ${nodeFeatureKey}`);
  process.exit(0);
}

if (typeof nodeOptions.version !== "string" || nodeOptions.version.length === 0) {
  console.log(`missing-node-version-option: ${nodeFeatureKey}`);
  process.exit(0);
}

console.log("ok");
NODE
	)"
	rc=$?
	set -e

	if ((rc != 0)); then
		contract_record_failure "$description" "$file" "node-error" "exit=${rc}"
		return 0
	fi

	if [[ "$status" != "ok" ]]; then
		contract_record_failure "$description" "$file" "jsonc-features" "$status"
	fi
}

assert_devcontainer_lock_feature_ids_match() {
	local config_file="$1"
	local lock_file="$2"
	local description="devcontainer lockfile feature IDs must match devcontainer.json"
	local status rc=0

	if _contract_file_missing "$config_file" || _contract_file_missing "$lock_file"; then
		return 0
	fi
	if [[ ! -f "$config_file" ]]; then
		contract_record_failure "$description" "$config_file" "status" "missing"
		_contract_record_missing_auto "$config_file"
		return 0
	fi
	if [[ ! -f "$lock_file" ]]; then
		contract_record_failure "$description" "$lock_file" "status" "missing"
		_contract_record_missing_auto "$lock_file"
		return 0
	fi

	set +e
	status="$(
		node --input-type=module - "$config_file" "$lock_file" <<'NODE'
import fs from "node:fs";
import { parseJsonc } from "./scripts/lib/jsonc.mjs";

const [configFile, lockFile] = process.argv.slice(2);

function parseFeatures(file) {
  let parsed;
  try {
    parsed = parseJsonc(fs.readFileSync(file, "utf8"));
  } catch (error) {
    return { error: `${file}: invalid-json: ${error.message}` };
  }

  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return { error: `${file}: root is not an object` };
  }

  const features = parsed.features;
  if (!features || typeof features !== "object" || Array.isArray(features)) {
    return { error: `${file}: missing-features-map` };
  }

  return { keys: Object.keys(features).sort() };
}

const config = parseFeatures(configFile);
if (config.error) {
  console.log(config.error);
  process.exit(0);
}

const lock = parseFeatures(lockFile);
if (lock.error) {
  console.log(lock.error);
  process.exit(0);
}

const configOnly = config.keys.filter((key) => !lock.keys.includes(key));
const lockOnly = lock.keys.filter((key) => !config.keys.includes(key));

if (configOnly.length === 0 && lockOnly.length === 0) {
  console.log("ok");
} else {
  console.log(`feature-id-drift: config-only=[${configOnly.join(",")}] lock-only=[${lockOnly.join(",")}]`);
}
NODE
	)"
	rc=$?
	set -e

	if ((rc != 0)); then
		contract_record_failure "$description" "$config_file $lock_file" "node-error" "exit=${rc}"
		return 0
	fi

	if [[ "$status" != "ok" ]]; then
		contract_record_failure "$description" "$lock_file" "features" "$status"
	fi
}

assert_devcontainer_lock_metadata_matches_feature_tags() {
	local lock_file="$1"
	local description="devcontainer lockfile metadata must match feature tags"
	local status rc=0

	if _contract_file_missing "$lock_file"; then
		return 0
	fi
	if [[ ! -f "$lock_file" ]]; then
		contract_record_failure "$description" "$lock_file" "status" "missing"
		_contract_record_missing_auto "$lock_file"
		return 0
	fi

	set +e
	status="$(
		node - "$lock_file" <<'NODE'
const fs = require("fs");

const lockFile = process.argv[2];
let parsed;
try {
  parsed = JSON.parse(fs.readFileSync(lockFile, "utf8"));
} catch (error) {
  console.log(`invalid-json: ${error.message}`);
  process.exit(0);
}

if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
  console.log("root is not an object");
  process.exit(0);
}

const features = parsed.features;
if (!features || typeof features !== "object" || Array.isArray(features)) {
  console.log("missing-features-map");
  process.exit(0);
}

const failures = [];
for (const [featureId, metadata] of Object.entries(features)) {
  if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) {
    failures.push(`${featureId}: metadata is not an object`);
    continue;
  }

  const tagMatch = featureId.match(/:([0-9]+)(?:[.][0-9]+){0,2}$/);
  if (tagMatch) {
    const expectedMajor = tagMatch[1];
    const actualVersion = metadata.version;
    if (typeof actualVersion !== "string" || actualVersion.split(".")[0] !== expectedMajor) {
      failures.push(`${featureId}: tag major ${expectedMajor} != lock version ${actualVersion || "(missing)"}`);
    }
  }

  const resolvedMatch = typeof metadata.resolved === "string"
    ? metadata.resolved.match(/@((?:sha256:)?[0-9a-f]{64})$/)
    : null;
  if (!resolvedMatch) {
    failures.push(`${featureId}: resolved digest missing`);
    continue;
  }

  const resolvedDigest = resolvedMatch[1].startsWith("sha256:")
    ? resolvedMatch[1]
    : `sha256:${resolvedMatch[1]}`;
  if (metadata.integrity !== resolvedDigest) {
    failures.push(`${featureId}: integrity ${metadata.integrity || "(missing)"} != resolved ${resolvedDigest}`);
  }
}

console.log(failures.length === 0 ? "ok" : failures.join("; "));
NODE
	)"
	rc=$?
	set -e

	if ((rc != 0)); then
		contract_record_failure "$description" "$lock_file" "node-error" "exit=${rc}"
		return 0
	fi

	if [[ "$status" != "ok" ]]; then
		contract_record_failure "$description" "$lock_file" "metadata" "$status"
	fi
}

assert_devcontainer_node_modules_volume_mount() {
	local file="$1"
	local package_file="${2:-package.json}"
	local description="devcontainer must mount npm node_modules paths on native Docker volumes"
	local status rc=0

	if _contract_file_missing "$file"; then
		return 0
	fi
	if [[ ! -f "$file" ]]; then
		contract_record_failure "$description" "$file" "status" "missing"
		_contract_record_missing_auto "$file"
		return 0
	fi
	if _contract_file_missing "$package_file"; then
		return 0
	fi
	if [[ ! -f "$package_file" ]]; then
		contract_record_failure "$description" "$package_file" "status" "missing"
		_contract_record_missing_auto "$package_file"
		return 0
	fi

	set +e
	status="$(
		node --input-type=module - "$file" "$package_file" <<'NODE'
import fs from "node:fs";
import path from "node:path";
import { parseJsonc } from "./scripts/lib/jsonc.mjs";

const file = process.argv[2];
const packageFile = process.argv[3];
const source = fs.readFileSync(file, "utf8");

function parseJson(filePath) {
  try {
    return { parsed: JSON.parse(fs.readFileSync(filePath, "utf8")) };
  } catch (error) {
    return { error: `${filePath}: invalid-json: ${error.message}` };
  }
}

function toPosixPath(input) {
  return input.split(path.sep).join("/");
}

function normalizeWorkspacePattern(pattern) {
  return path.posix.normalize(pattern.replaceAll("\\", "/")).replace(/^\.\/+/, "");
}

function hasPackageJson(rootDir, relativeDir) {
  return fs.existsSync(path.join(rootDir, relativeDir, "package.json"));
}

function expandWorkspacePattern(rootDir, pattern) {
  const normalized = normalizeWorkspacePattern(pattern);
  if (normalized === "." || normalized === "" || normalized.startsWith("../") || path.posix.isAbsolute(normalized)) {
    return { error: `unsupported-workspace-pattern: ${pattern}` };
  }

  const segments = normalized.split("/");
  const expanded = [];

  function visit(index, relativeParts) {
    if (index >= segments.length) {
      const relativeDir = relativeParts.join("/");
      if (hasPackageJson(rootDir, relativeDir)) {
        expanded.push(relativeDir);
      }
      return;
    }

    const segment = segments[index];
    if (segment === "*") {
      const parent = path.join(rootDir, ...relativeParts);
      let entries;
      try {
        entries = fs.readdirSync(parent, { withFileTypes: true });
      } catch (error) {
        if (error && error.code === "ENOENT") {
          return;
        }
        throw error;
      }
      for (const entry of entries) {
        if (entry.isDirectory() && !entry.name.startsWith(".")) {
          visit(index + 1, [...relativeParts, entry.name]);
        }
      }
      return;
    }

    if (segment.includes("*")) {
      throw new Error(`unsupported-workspace-pattern: ${pattern}`);
    }

    visit(index + 1, [...relativeParts, segment]);
  }

  try {
    visit(0, []);
  } catch (error) {
    return { error: error.message };
  }

  return { dirs: expanded };
}

function workspacePatterns(rootPackage) {
  if (Array.isArray(rootPackage.workspaces)) {
    return rootPackage.workspaces;
  }
  if (
    rootPackage.workspaces &&
    typeof rootPackage.workspaces === "object" &&
    Array.isArray(rootPackage.workspaces.packages)
  ) {
    return rootPackage.workspaces.packages;
  }
  return [];
}

function expectedNodeModulesTargets(packageJsonFile) {
  const packageResult = parseJson(packageJsonFile);
  if (packageResult.error) {
    return { error: packageResult.error };
  }

  const rootPackage = packageResult.parsed;
  if (!rootPackage || typeof rootPackage !== "object" || Array.isArray(rootPackage)) {
    return { error: `${packageJsonFile}: root is not an object` };
  }

  const rootDir = path.dirname(path.resolve(packageJsonFile));
  const targets = new Set(["${containerWorkspaceFolder}/node_modules"]);

  for (const pattern of workspacePatterns(rootPackage)) {
    if (typeof pattern !== "string" || pattern.length === 0) {
      return { error: `invalid-workspace-pattern: ${String(pattern)}` };
    }

    const expanded = expandWorkspacePattern(rootDir, pattern);
    if (expanded.error) {
      return { error: expanded.error };
    }
    for (const relativeDir of expanded.dirs) {
      const posixRelativeDir = toPosixPath(relativeDir);
      targets.add(`\${containerWorkspaceFolder}/${posixRelativeDir}/node_modules`);
    }
  }

  return { targets: Array.from(targets).sort() };
}

let parsed;
try {
  parsed = parseJsonc(source);
} catch (error) {
  console.log(`invalid-jsonc: ${error.message}`);
  process.exit(0);
}

if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
  console.log("invalid-shape: root is not an object");
  process.exit(0);
}

const mounts = parsed.mounts;
if (!Array.isArray(mounts)) {
  console.log("missing-mounts-array");
  process.exit(0);
}

const expected = expectedNodeModulesTargets(packageFile);
if (expected.error) {
  console.log(expected.error);
  process.exit(0);
}

function parseMount(mount) {
  if (typeof mount !== "string") {
    return null;
  }
  const fields = new Map();
  for (const segment of mount.split(",")) {
    const [key, ...valueParts] = segment.split("=");
    if (!key || valueParts.length === 0) {
      continue;
    }
    fields.set(key.trim(), valueParts.join("=").trim());
  }
  return fields;
}

const parsedMounts = mounts.map(parseMount).filter(Boolean);
const missingTargets = [];
const invalidTargets = [];

for (const requiredTarget of expected.targets) {
  const matchingMounts = parsedMounts.filter((mount) => mount.get("target") === requiredTarget);

  if (matchingMounts.length === 0) {
    missingTargets.push(requiredTarget);
    continue;
  }

  const valid = matchingMounts.some((mount) => {
    const source = mount.get("source");
    return mount.get("type") === "volume" && typeof source === "string" && source.length > 0;
  });

  if (!valid) {
    invalidTargets.push(requiredTarget);
  }
}

if (missingTargets.length > 0) {
  console.log(`missing-node-modules-mounts: ${missingTargets.join(",")}`);
  process.exit(0);
}
if (invalidTargets.length > 0) {
  console.log(`node-modules-mounts-not-volume: ${invalidTargets.join(",")}`);
  process.exit(0);
}

console.log("ok");
NODE
	)"
	rc=$?
	set -e

	if ((rc != 0)); then
		contract_record_failure "$description" "$file" "node-error" "exit=${rc}"
		return 0
	fi

	if [[ "$status" != "ok" ]]; then
		contract_record_failure "$description" "$file" "mounts" "$status"
	fi
}

assert_on_create_uses_shared_jsonc_parser() {
	local file="$1"
	local description="on-create devcontainer JSONC parsing must use the shared parser helper"
	local source=""

	if _contract_file_missing "$file"; then
		return 0
	fi
	if [[ ! -f "$file" ]]; then
		contract_record_failure "$description" "$file" "status" "missing"
		_contract_record_missing_auto "$file"
		return 0
	fi

	if ! source="$(<"$file")"; then
		contract_record_failure "$description" "$file" "read" "failed"
		return 0
	fi

	if [[ "$source" != *"scripts/lib/jsonc.mjs"* || "$source" != *"parseJsonc(source)"* ]]; then
		contract_record_failure "$description" "$file" "parser" "missing-shared-jsonc-parser"
	fi
	if [[ "$source" == *"function stripJsonc"* || "$source" == *"replace(/,\\s*"* ]]; then
		contract_record_failure "$description" "$file" "parser" "inline-jsonc-parser"
	fi
}

assert_on_create_node_workspace_install_fatal() {
	local file="$1"
	local description="on-create Node workspace dependency install must fail the devcontainer when npm install is unavailable or fails"
	local status rc=0

	if _contract_file_missing "$file"; then
		return 0
	fi
	if [[ ! -f "$file" ]]; then
		contract_record_failure "$description" "$file" "status" "missing"
		_contract_record_missing_auto "$file"
		return 0
	fi

	set +e
	status="$(
		node - "$file" <<'NODE'
const fs = require("fs");

const file = process.argv[2];
const source = fs.readFileSync(file, "utf8");
const startMarker = "# Node workspace dependencies";
const endMarker = "# Workflow lint tools";
const command = "npm ci --workspaces --include-workspace-root --include=dev --include=optional";

const start = source.indexOf(startMarker);
if (start === -1) {
  console.log("missing-node-workspace-section");
  process.exit(0);
}

const end = source.indexOf(endMarker, start);
if (end === -1) {
  console.log("missing-node-workspace-section-end");
  process.exit(0);
}

const section = source.slice(start, end);
const failures = [];

if (!section.includes(command)) {
  failures.push("missing-npm-ci-workspaces-command");
}

if (/FAILED\+=/.test(section)) {
  failures.push("node-workspace-install-added-to-nonfatal-failures");
}

if (/non-fatal/i.test(section)) {
  failures.push("node-workspace-install-described-as-nonfatal");
}

const commandPattern =
  /if\s+npm\s+ci\s+--workspaces\s+--include-workspace-root\s+--include=dev\s+--include=optional;\s*then[\s\S]*?\belse\b([\s\S]*?)\n\s*fi\b/;
const commandMatch = section.match(commandPattern);
if (!commandMatch) {
  failures.push("npm-ci-workspaces-branch-not-found");
} else if (!/^\s*(?:exit|return)\s+[1-9][0-9]*\s*(?:#.*)?$/m.test(commandMatch[1])) {
  failures.push("npm-ci-workspaces-failure-not-fatal");
}

const missingNpmMessage = "Node workspace dependency install FAILED (npm not found).";
const missingNpmIndex = section.indexOf(missingNpmMessage);
if (missingNpmIndex === -1) {
  failures.push("missing-npm-not-found-branch");
} else {
  const missingNpmBranch = section.slice(missingNpmIndex, missingNpmIndex + 240);
  if (!/^\s*(?:exit|return)\s+[1-9][0-9]*\s*(?:#.*)?$/m.test(missingNpmBranch)) {
    failures.push("npm-not-found-branch-not-fatal");
  }
}

console.log(failures.length === 0 ? "ok" : failures.join("; "));
NODE
	)"
	rc=$?
	set -e

	if ((rc != 0)); then
		contract_record_failure "$description" "$file" "node-error" "exit=${rc}"
		return 0
	fi

	if [[ "$status" != "ok" ]]; then
		contract_record_failure "$description" "$file" "fatal-install" "$status"
	fi
}

assert_on_create_writable_volume_preflight() {
  local file="$1"
  local description="on-create must repair writable cache/node_modules volumes before npm workspace install"
  local status rc=0

  if _contract_file_missing "$file"; then
    return 0
  fi
  if [[ ! -f "$file" ]]; then
    contract_record_failure "$description" "$file" "status" "missing"
    _contract_record_missing_auto "$file"
    return 0
  fi

  set +e
  status="$(
    node - "$file" <<'NODE'
const fs = require("fs");

const file = process.argv[2];
const source = fs.readFileSync(file, "utf8");

const requiredSnippets = [
  ">> Ensuring writable workspace caches and node_modules volumes...",
  "ensure_writable_path()",
  "discover_node_modules_mount_targets()",
  "/home/vscode/.cache/Microsoft",
  "/home/vscode/.npm",
  "find \"$workspace_root\"",
  "-type d -name node_modules -print0",
  "package_label=\"repo root\"",
  "node_modules volume (${package_label})",
  "node_modules mount (${mount_target_label})",
  "devcontainer mount discovery failed",
  "Writable volume preflight FAILED",
  "npm ci --workspaces --include-workspace-root --include=dev --include=optional",
];

const missing = requiredSnippets.filter((snippet) => !source.includes(snippet));
if (missing.length > 0) {
  console.log(`missing-snippets: ${missing.join(",")}`);
  process.exit(0);
}

const preflightIndex = source.indexOf(">> Ensuring writable workspace caches and node_modules volumes...");
const npmIndex = source.indexOf("npm ci --workspaces --include-workspace-root --include=dev --include=optional");

if (preflightIndex === -1 || npmIndex === -1 || preflightIndex > npmIndex) {
  console.log("preflight-order-invalid");
  process.exit(0);
}

console.log("ok");
NODE
  )"
  rc=$?
  set -e

  if ((rc != 0)); then
    contract_record_failure "$description" "$file" "node-error" "exit=${rc}"
    return 0
  fi

  if [[ "$status" != "ok" ]]; then
    contract_record_failure "$description" "$file" "writable-preflight" "$status"
  fi
}

run_devcontainer_contract_self_tests() {
	local tmp_dir file lock_file package_file failures
	contract_init "devcontainer contract self-test setup"
	if ! contract_assign_temp_dir \
		tmp_dir \
		"devcontainer contract self-test temp dir must be creatable" \
		"$DEVCONTAINER_JSON" \
		"tempdir"; then
		contract_finish
	fi
	trap 'rm -rf "$tmp_dir"' RETURN

	write_devcontainer_fixture() {
		local path="$1"
		local feature_key="$2"
		cat >"$path" <<EOF
{
  // JSONC comments and trailing commas are intentional self-test coverage.
  "features": {
    /* Block comments before a property must be fully stripped. */
    "$feature_key": {
      "version": "22",
    },
  },
}
EOF
	}

	for feature_key in \
		"ghcr.io/devcontainers/features/node:1" \
		"ghcr.io/devcontainers/features/node:2" \
		"ghcr.io/devcontainers/features/node:12.3" \
		"ghcr.io/devcontainers/features/node:12.3.4"; do
		file="$tmp_dir/valid-${feature_key##*:}.jsonc"
		write_devcontainer_fixture "$file" "$feature_key"
		contract_init "devcontainer node feature self-test valid $feature_key"
		assert_devcontainer_node_feature "$file"
		failures="${#CONTRACT_FAILURES[@]}"
		if [[ "$failures" -ne 0 ]]; then
			printf 'FAIL: expected %s to pass, got %s failures\n' "$feature_key" "$failures" >&2
			return 1
		fi
	done

	for feature_key in \
		"ghcr.io/devcontainers/features/node:latest" \
		"ghcr.io/other/features/node:2" \
		"ghcr.io/devcontainers/features/python:1"; do
		file="$tmp_dir/invalid-${feature_key##*/}.jsonc"
		write_devcontainer_fixture "$file" "$feature_key"
		contract_init "devcontainer node feature self-test invalid $feature_key"
		assert_devcontainer_node_feature "$file"
		failures="${#CONTRACT_FAILURES[@]}"
		if [[ "$failures" -eq 0 ]]; then
			printf 'FAIL: expected %s to fail\n' "$feature_key" >&2
			return 1
		fi
	done

	file="$tmp_dir/comment-only-node.jsonc"
	cat >"$file" <<'EOF'
{
  // "ghcr.io/devcontainers/features/node:1": { "version": "22" }
  "features": {
    "ghcr.io/devcontainers/features/python:1": {}
  }
}
EOF
	contract_init "devcontainer node feature self-test comment-only node"
	assert_devcontainer_node_feature "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected comment-only node feature fixture to fail\n' >&2
		return 1
	fi

	file="$tmp_dir/null-node-options.jsonc"
	cat >"$file" <<'EOF'
{
  "features": {
    "ghcr.io/devcontainers/features/node:2": null
  }
}
EOF
	contract_init "devcontainer node feature self-test null options"
	assert_devcontainer_node_feature "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected null node feature options fixture to fail\n' >&2
		return 1
	fi

	file="$tmp_dir/missing-node-version.jsonc"
	cat >"$file" <<'EOF'
{
  "features": {
    "ghcr.io/devcontainers/features/node:2": {}
  }
}
EOF
	contract_init "devcontainer node feature self-test missing version"
	assert_devcontainer_node_feature "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected missing node version fixture to fail\n' >&2
		return 1
	fi

	file="$tmp_dir/devcontainer.jsonc"
	cat >"$file" <<'EOF'
{
  "features": {
    "ghcr.io/devcontainers/features/node:2": {},
    "ghcr.io/devcontainers/features/python:1": {},
  },
}
EOF
	lock_file="$tmp_dir/devcontainer-lock.json"
	cat >"$lock_file" <<'EOF'
{
  "features": {
    "ghcr.io/devcontainers/features/node:2": {},
    "ghcr.io/devcontainers/features/python:1": {}
  }
}
EOF
	contract_init "devcontainer lock feature self-test valid"
	assert_devcontainer_lock_feature_ids_match "$file" "$lock_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -ne 0 ]]; then
		printf 'FAIL: expected matching lock feature IDs to pass, got %s failures\n' "$failures" >&2
		return 1
	fi

	cat >"$lock_file" <<'EOF'
{
  "features": {
    "ghcr.io/devcontainers/features/node:1": {},
    "ghcr.io/devcontainers/features/python:1": {}
  }
}
EOF
	contract_init "devcontainer lock feature self-test drift"
	assert_devcontainer_lock_feature_ids_match "$file" "$lock_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected mismatched lock feature IDs to fail\n' >&2
		return 1
	fi

	cat >"$lock_file" <<'EOF'
{
  "features": {
    "ghcr.io/devcontainers/features/node:2": {
      "version": "2.0.0",
      "resolved": "ghcr.io/devcontainers/features/node@sha256:fedd4c11f7adfb64283b578dddc7da906728daa25fa293351c9d913231acf12f",
      "integrity": "sha256:fedd4c11f7adfb64283b578dddc7da906728daa25fa293351c9d913231acf12f"
    }
  }
}
EOF
	contract_init "devcontainer lock metadata self-test valid"
	assert_devcontainer_lock_metadata_matches_feature_tags "$lock_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -ne 0 ]]; then
		printf 'FAIL: expected valid lock metadata to pass, got %s failures\n' "$failures" >&2
		return 1
	fi

	cat >"$lock_file" <<'EOF'
{
  "features": {
    "ghcr.io/devcontainers/features/node:2": {
      "version": "1.7.1",
      "resolved": "ghcr.io/devcontainers/features/node@sha256:8c0de46939b61958041700ee89e3493f3b2e4131a06dc46b4d9423427d06e5f6",
      "integrity": "sha256:8c0de46939b61958041700ee89e3493f3b2e4131a06dc46b4d9423427d06e5f6"
    }
  }
}
EOF
	contract_init "devcontainer lock metadata self-test stale major"
	assert_devcontainer_lock_metadata_matches_feature_tags "$lock_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected stale lock metadata major to fail\n' >&2
		return 1
	fi

	cat >"$lock_file" <<'EOF'
{
  "features": {
    "ghcr.io/devcontainers/features/node:2": {
      "version": "2.0.0",
      "resolved": "ghcr.io/devcontainers/features/node@sha256:fedd4c11f7adfb64283b578dddc7da906728daa25fa293351c9d913231acf12f",
      "integrity": "sha256:8c0de46939b61958041700ee89e3493f3b2e4131a06dc46b4d9423427d06e5f6"
    }
  }
}
EOF
	contract_init "devcontainer lock metadata self-test stale integrity"
	assert_devcontainer_lock_metadata_matches_feature_tags "$lock_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected stale lock metadata integrity to fail\n' >&2
		return 1
	fi

	package_file="$tmp_dir/package.json"
	mkdir -p "$tmp_dir/web" "$tmp_dir/packages/domain" "$tmp_dir/packages/ignored" "$tmp_dir/apps/mobile"
	cat >"$package_file" <<'EOF'
{
  "private": true,
  "workspaces": [
    "web",
    "packages/*",
    "apps/*"
  ]
}
EOF
	cat >"$tmp_dir/web/package.json" <<'EOF'
{
  "name": "web"
}
EOF
	cat >"$tmp_dir/packages/domain/package.json" <<'EOF'
{
  "name": "@lit-ledger/domain"
}
EOF
	cat >"$tmp_dir/apps/mobile/package.json" <<'EOF'
{
  "name": "@lit-ledger/mobile"
}
EOF

	file="$tmp_dir/valid-node-modules-volume.jsonc"
	cat >"$file" <<'EOF'
{
  "mounts": [
    "source=lit-ledger-node-modules,target=${containerWorkspaceFolder}/node_modules,type=volume",
    "source=lit-ledger-web-node-modules,target=${containerWorkspaceFolder}/web/node_modules,type=volume",
    "source=lit-ledger-domain-node-modules,target=${containerWorkspaceFolder}/packages/domain/node_modules,type=volume",
    "source=lit-ledger-mobile-node-modules,target=${containerWorkspaceFolder}/apps/mobile/node_modules,type=volume"
  ]
}
EOF
	contract_init "devcontainer node_modules volume self-test valid"
	assert_devcontainer_node_modules_volume_mount "$file" "$package_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -ne 0 ]]; then
		printf 'FAIL: expected valid node_modules volumes to pass, got %s failures\n' "$failures" >&2
		return 1
	fi

	file="$tmp_dir/missing-node-modules-volume.jsonc"
	cat >"$file" <<'EOF'
{
  "mounts": [
    "source=lit-ledger-node-modules,target=${containerWorkspaceFolder}/node_modules,type=volume",
    "source=lit-ledger-web-node-modules,target=${containerWorkspaceFolder}/web/node_modules,type=volume",
    "source=lit-ledger-domain-node-modules,target=${containerWorkspaceFolder}/packages/domain/node_modules,type=volume"
  ]
}
EOF
	contract_init "devcontainer node_modules volume self-test missing workspace"
	assert_devcontainer_node_modules_volume_mount "$file" "$package_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected missing workspace node_modules volume fixture to fail\n' >&2
		return 1
	fi

	file="$tmp_dir/hard-coded-node-modules.jsonc"
	cat >"$file" <<'EOF'
{
  "mounts": [
    "source=lit-ledger-node-modules,target=/workspaces/lit-ledger/node_modules,type=volume",
    "source=lit-ledger-web-node-modules,target=/workspaces/lit-ledger/web/node_modules,type=volume",
    "source=lit-ledger-domain-node-modules,target=/workspaces/lit-ledger/packages/domain/node_modules,type=volume",
    "source=lit-ledger-mobile-node-modules,target=/workspaces/lit-ledger/apps/mobile/node_modules,type=volume"
  ]
}
EOF
	contract_init "devcontainer node_modules volume self-test hard-coded targets"
	assert_devcontainer_node_modules_volume_mount "$file" "$package_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected hard-coded node_modules target fixture to fail\n' >&2
		return 1
	fi

	file="$tmp_dir/bind-node-modules.jsonc"
	cat >"$file" <<'EOF'
{
  "mounts": [
    "source=/host/node_modules,target=${containerWorkspaceFolder}/node_modules,type=bind",
    "source=lit-ledger-web-node-modules,target=${containerWorkspaceFolder}/web/node_modules,type=volume",
    "source=lit-ledger-domain-node-modules,target=${containerWorkspaceFolder}/packages/domain/node_modules,type=volume",
    "source=lit-ledger-mobile-node-modules,target=${containerWorkspaceFolder}/apps/mobile/node_modules,type=volume"
  ]
}
EOF
	contract_init "devcontainer root node_modules volume self-test bind"
	assert_devcontainer_node_modules_volume_mount "$file" "$package_file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected bind-mounted root node_modules fixture to fail\n' >&2
		return 1
	fi

	file="$tmp_dir/on-create-node-install-fatal.sh"
	cat >"$file" <<'EOF'
#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Node workspace dependencies
# ---------------------------------------------------------------------------
echo ">> Installing Node workspace dependencies..."
if command -v npm &>/dev/null; then
	if npm ci --workspaces --include-workspace-root --include=dev --include=optional; then
		echo "   Node workspace dependencies done."
	else
		echo "   Node workspace dependency install FAILED."
		exit 1
	fi
else
	echo "   Node workspace dependency install FAILED (npm not found)."
	exit 1
fi

# ---------------------------------------------------------------------------
# Workflow lint tools (align local devcontainer with CI checks)
# ---------------------------------------------------------------------------
EOF
	contract_init "devcontainer on-create Node install fatal self-test valid"
	assert_on_create_node_workspace_install_fatal "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -ne 0 ]]; then
		printf 'FAIL: expected fatal Node workspace install fixture to pass, got %s failures\n' "$failures" >&2
		return 1
	fi

	file="$tmp_dir/on-create-node-install-nonfatal.sh"
	cat >"$file" <<'EOF'
#!/usr/bin/env bash
FAILED=()
# ---------------------------------------------------------------------------
# Node workspace dependencies
# ---------------------------------------------------------------------------
echo ">> Installing Node workspace dependencies..."
if command -v npm &>/dev/null; then
	if npm ci --workspaces --include-workspace-root --include=dev --include=optional; then
		echo "   Node workspace dependencies done."
	else
		echo "   Node workspace dependency install FAILED (non-fatal)."
		FAILED+=("Node workspace dependencies")
	fi
else
	echo "   Node workspace dependency install FAILED (npm not found)."
	FAILED+=("Node workspace dependencies (npm not found)")
fi

# ---------------------------------------------------------------------------
# Workflow lint tools (align local devcontainer with CI checks)
# ---------------------------------------------------------------------------
EOF
	contract_init "devcontainer on-create Node install fatal self-test nonfatal"
	assert_on_create_node_workspace_install_fatal "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected nonfatal Node workspace install fixture to fail\n' >&2
		return 1
	fi

	file="$tmp_dir/on-create-node-install-missing-npm-soft.sh"
	cat >"$file" <<'EOF'
#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Node workspace dependencies
# ---------------------------------------------------------------------------
echo ">> Installing Node workspace dependencies..."
if command -v npm &>/dev/null; then
	if npm ci --workspaces --include-workspace-root --include=dev --include=optional; then
		echo "   Node workspace dependencies done."
	else
		echo "   Node workspace dependency install FAILED."
		exit 1
	fi
else
	echo "   Node workspace dependency install FAILED (npm not found)."
fi

# ---------------------------------------------------------------------------
# Workflow lint tools (align local devcontainer with CI checks)
# ---------------------------------------------------------------------------
EOF
	contract_init "devcontainer on-create Node install fatal self-test npm missing soft"
	assert_on_create_node_workspace_install_fatal "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected npm-missing soft fixture to fail\n' >&2
		return 1
	fi

  file="$tmp_dir/on-create-writable-volume-preflight-valid.sh"
  cat >"$file" <<'EOF'
#!/usr/bin/env bash
ensure_writable_path() {
  return 0
}

  discover_node_modules_mount_targets() {
    return 0
  }

workspace_root="/workspaces/lit-ledger"
echo ">> Ensuring writable workspace caches and node_modules volumes..."
ensure_writable_path "/home/vscode/.cache/Microsoft" "vscode cache"
ensure_writable_path "/home/vscode/.npm" "npm cache"
package_label="repo root"
ensure_writable_path "${workspace_root}/node_modules" "node_modules volume (${package_label})"
  mount_target_label="repo-root/node_modules"
  ensure_writable_path "${workspace_root}/node_modules" "node_modules mount (${mount_target_label})"
find "$workspace_root" -path '*/node_modules' -prune -o -name package.json -print0 >/dev/null
  find "$workspace_root" -type d -name node_modules -print0 >/dev/null
  echo "   Writable volume preflight FAILED (devcontainer mount discovery failed)."
echo "   Writable volume preflight FAILED."

if npm ci --workspaces --include-workspace-root --include=dev --include=optional; then
  echo "ok"
fi
EOF
  contract_init "devcontainer writable-volume preflight self-test valid"
  assert_on_create_writable_volume_preflight "$file"
  failures="${#CONTRACT_FAILURES[@]}"
  if [[ "$failures" -ne 0 ]]; then
    printf 'FAIL: expected writable-volume preflight fixture to pass, got %s failures\n' "$failures" >&2
    return 1
  fi

  file="$tmp_dir/on-create-writable-volume-preflight-missing.sh"
  cat >"$file" <<'EOF'
#!/usr/bin/env bash
echo ">> Installing Node workspace dependencies..."
if npm ci --workspaces --include-workspace-root --include=dev --include=optional; then
  echo "ok"
fi
EOF
	  contract_init "devcontainer writable-volume preflight self-test missing"
	  assert_on_create_writable_volume_preflight "$file"
	  failures="${#CONTRACT_FAILURES[@]}"
	  if [[ "$failures" -eq 0 ]]; then
	    printf 'FAIL: expected missing writable-volume preflight fixture to fail\n' >&2
	    return 1
	  fi

	file="$tmp_dir/on-create-shared-jsonc-parser-valid.sh"
	cat >"$file" <<'EOF'
#!/usr/bin/env bash
node --input-type=module - <<'NODE'
import { parseJsonc } from "./scripts/lib/jsonc.mjs";
const source = "{}";
parseJsonc(source);
NODE
EOF
	contract_init "devcontainer shared JSONC parser self-test valid"
	assert_on_create_uses_shared_jsonc_parser "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -ne 0 ]]; then
		printf 'FAIL: expected shared JSONC parser fixture to pass, got %s failures\n' "$failures" >&2
		return 1
	fi

	file="$tmp_dir/on-create-inline-jsonc-parser.sh"
	cat >"$file" <<'EOF'
#!/usr/bin/env bash
node - <<'NODE'
function stripJsonc(input) {
  return input.replace(/,\s*([}\]])/g, "$1");
}
NODE
EOF
	contract_init "devcontainer shared JSONC parser self-test inline parser"
	assert_on_create_uses_shared_jsonc_parser "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -eq 0 ]]; then
		printf 'FAIL: expected inline JSONC parser fixture to fail\n' >&2
		return 1
	fi

		echo "PASS: devcontainer contract self-tests"
}

if [[ "${DEVCONTAINER_CONTRACT_SELF_TEST:-}" == "1" ]]; then
	run_devcontainer_contract_self_tests
	exit 0
fi

run_devcontainer_contract_self_tests

contract_init "devcontainer contracts"

contract_assert_file_exists "$DEVCONTAINER_JSON" "devcontainer.json must exist"
contract_assert_file_exists "$DEVCONTAINER_LOCK" "devcontainer-lock.json must exist"
contract_assert_file_exists "$DEVCONTAINER_DOCKERFILE" "devcontainer Dockerfile must exist"
contract_assert_file_exists "$DEVCONTAINER_ON_CREATE" "devcontainer on-create.sh must exist"
contract_assert_file_exists "$DEVCONTAINER_POST_CREATE" "devcontainer post-create.sh must exist"
contract_assert_file_exists "$DEVCONTAINER_VSCODIUM_LAUNCHER" "VSCodium devcontainer launcher must exist"

assert_pattern_in_file '^FROM mcr\.microsoft\.com/devcontainers/go:[0-9]+(\.[0-9]+){0,2}-1\.[0-9]+-bookworm$' \
	"devcontainer Dockerfile must use a published go tag shape (image-major[-minor[-patch]]-go-major.minor-bookworm)" "$DEVCONTAINER_DOCKERFILE"

assert_absent_pattern_in_file '^FROM mcr\.microsoft\.com/devcontainers/go:[0-9]+(\.[0-9]+){0,2}-1\.[0-9]+\.[0-9]+-bookworm$' \
	"devcontainer Dockerfile must not use a patch-level Go tag segment (for example 1.26.2)" "$DEVCONTAINER_DOCKERFILE"

assert_fixed_string_in_file 'install_npm_cli_latest "@anthropic-ai/claude-code" "claude" "Claude Code CLI"' \
	"on-create must install Claude Code CLI via shared npm helper" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file 'install_npm_cli_latest "@openai/codex" "codex" "Codex CLI"' \
	"on-create must install Codex CLI from npm" "$DEVCONTAINER_ON_CREATE"

assert_pattern_in_file "exec devpod up \"\\\$repo_root\"" \
	"VSCodium launcher must delegate workspace creation to DevPod" "$DEVCONTAINER_VSCODIUM_LAUNCHER"

assert_fixed_string_in_file '--provider docker' \
	"VSCodium launcher must use DevPod's local Docker provider" "$DEVCONTAINER_VSCODIUM_LAUNCHER"

assert_fixed_string_in_file '--ide codium' \
	"VSCodium launcher must open the workspace in VSCodium" "$DEVCONTAINER_VSCODIUM_LAUNCHER"

assert_fixed_string_in_file 'codium --list-extensions' \
	"VSCodium launcher must verify the Remote SSH extension before building" "$DEVCONTAINER_VSCODIUM_LAUNCHER"

assert_fixed_string_in_file 'jeanp413.open-remote-ssh' \
	"VSCodium launcher must require the Open VSX Remote SSH extension" "$DEVCONTAINER_VSCODIUM_LAUNCHER"

assert_fixed_string_in_file 'codium --install-extension' \
	"VSCodium launcher must provide Remote SSH installation guidance" "$DEVCONTAINER_VSCODIUM_LAUNCHER"

assert_fixed_string_in_file 'devpod provider add docker' \
	"VSCodium launcher must provide Docker provider recovery guidance" "$DEVCONTAINER_VSCODIUM_LAUNCHER"

assert_absent_pattern_in_file 'ms-python\.vscode-pylance|github\.copilot-chat|github\.remotehub' \
	"devcontainer extension recommendations must be available from Open VSX" "$DEVCONTAINER_JSON"

assert_on_create_node_workspace_install_fatal "$DEVCONTAINER_ON_CREATE"
assert_on_create_writable_volume_preflight "$DEVCONTAINER_ON_CREATE"
assert_on_create_uses_shared_jsonc_parser "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file 'Sign in with ChatGPT' \
	"post-create must include Codex first-run login guidance" "$DEVCONTAINER_POST_CREATE"

assert_pattern_in_file '"onCreateCommand"[[:space:]]*:[[:space:]]*"bash \.devcontainer/on-create\.sh"' \
	"devcontainer.json must invoke .devcontainer/on-create.sh" "$DEVCONTAINER_JSON"

assert_pattern_in_file '"postCreateCommand"[[:space:]]*:[[:space:]]*"bash \.devcontainer/post-create\.sh"' \
	"devcontainer.json must invoke .devcontainer/post-create.sh" "$DEVCONTAINER_JSON"

assert_devcontainer_node_feature "$DEVCONTAINER_JSON"
assert_devcontainer_node_modules_volume_mount "$DEVCONTAINER_JSON" "package.json"
assert_devcontainer_lock_feature_ids_match "$DEVCONTAINER_JSON" "$DEVCONTAINER_LOCK"
assert_devcontainer_lock_metadata_matches_feature_tags "$DEVCONTAINER_LOCK"

contract_finish
