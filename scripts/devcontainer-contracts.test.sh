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
		node - "$file" <<'NODE'
const fs = require("fs");

const file = process.argv[2];
const source = fs.readFileSync(file, "utf8");

function stripJsonc(input) {
  let output = "";
  let inString = false;
  let quote = "";
  let escaped = false;

  for (let index = 0; index < input.length; index += 1) {
    const char = input[index];
    const next = input[index + 1];

    if (inString) {
      output += char;
      if (escaped) {
        escaped = false;
      } else if (char === "\\") {
        escaped = true;
      } else if (char === quote) {
        inString = false;
      }
      continue;
    }

    if (char === '"' || char === "'") {
      inString = true;
      quote = char;
      output += char;
      continue;
    }

    if (char === "/" && next === "/") {
      while (index < input.length && input[index] !== "\n") {
        index += 1;
      }
      output += "\n";
      continue;
    }

    if (char === "/" && next === "*") {
      index += 2;
      while (index < input.length && !(input[index] === "*" && input[index + 1] === "/")) {
        output += input[index] === "\n" ? "\n" : " ";
        index += 1;
      }
      index += 1;
      continue;
    }

    output += char;
  }

  return output.replace(/,\s*([}\]])/g, "$1");
}

let parsed;
try {
  parsed = JSON.parse(stripJsonc(source));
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
		node - "$config_file" "$lock_file" <<'NODE'
const fs = require("fs");

const [configFile, lockFile] = process.argv.slice(2);

function stripJsonc(input) {
  let output = "";
  let inString = false;
  let quote = "";
  let escaped = false;

  for (let index = 0; index < input.length; index += 1) {
    const char = input[index];
    const next = input[index + 1];

    if (inString) {
      output += char;
      if (escaped) {
        escaped = false;
      } else if (char === "\\") {
        escaped = true;
      } else if (char === quote) {
        inString = false;
      }
      continue;
    }

    if (char === '"' || char === "'") {
      inString = true;
      quote = char;
      output += char;
      continue;
    }

    if (char === "/" && next === "/") {
      while (index < input.length && input[index] !== "\n") {
        index += 1;
      }
      output += "\n";
      continue;
    }

    if (char === "/" && next === "*") {
      index += 2;
      while (index < input.length && !(input[index] === "*" && input[index + 1] === "/")) {
        output += input[index] === "\n" ? "\n" : " ";
        index += 1;
      }
      index += 1;
      continue;
    }

    output += char;
  }

  return output.replace(/,\s*([}\]])/g, "$1");
}

function parseFeatures(file) {
  let parsed;
  try {
    parsed = JSON.parse(stripJsonc(fs.readFileSync(file, "utf8")));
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

run_devcontainer_contract_self_tests() {
	local tmp_dir file lock_file failures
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

assert_pattern_in_file '^FROM mcr\.microsoft\.com/devcontainers/go:[0-9]+(\.[0-9]+){0,2}-1\.[0-9]+-bookworm$' \
	"devcontainer Dockerfile must use a published go tag shape (image-major[-minor[-patch]]-go-major.minor-bookworm)" "$DEVCONTAINER_DOCKERFILE"

assert_absent_pattern_in_file '^FROM mcr\.microsoft\.com/devcontainers/go:[0-9]+(\.[0-9]+){0,2}-1\.[0-9]+\.[0-9]+-bookworm$' \
	"devcontainer Dockerfile must not use a patch-level Go tag segment (for example 1.26.2)" "$DEVCONTAINER_DOCKERFILE"

assert_fixed_string_in_file 'install_npm_cli_latest "@anthropic-ai/claude-code" "claude" "Claude Code CLI"' \
	"on-create must install Claude Code CLI via shared npm helper" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file 'install_npm_cli_latest "@openai/codex" "codex" "Codex CLI"' \
	"on-create must install Codex CLI from npm" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file 'Sign in with ChatGPT' \
	"post-create must include Codex first-run login guidance" "$DEVCONTAINER_POST_CREATE"

assert_pattern_in_file '"onCreateCommand"[[:space:]]*:[[:space:]]*"bash \.devcontainer/on-create\.sh"' \
	"devcontainer.json must invoke .devcontainer/on-create.sh" "$DEVCONTAINER_JSON"

assert_pattern_in_file '"postCreateCommand"[[:space:]]*:[[:space:]]*"bash \.devcontainer/post-create\.sh"' \
	"devcontainer.json must invoke .devcontainer/post-create.sh" "$DEVCONTAINER_JSON"

assert_devcontainer_node_feature "$DEVCONTAINER_JSON"
assert_devcontainer_lock_feature_ids_match "$DEVCONTAINER_JSON" "$DEVCONTAINER_LOCK"
assert_devcontainer_lock_metadata_matches_feature_tags "$DEVCONTAINER_LOCK"

contract_finish
