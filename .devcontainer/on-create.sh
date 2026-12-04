#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — Dev Container: On-Create (heavy installs)
# Runs once when the container is first created.
# =============================================================================
set -uo pipefail

FAILED=()
AI_CLI_FAILURES=()
AI_CLI_ALLOW_OFFLINE_FALLBACK=0
AI_CLI_VERIFY_ONLY=0
AI_CLI_CONFIG_ROOT="${LIT_LEDGER_AI_CONFIG_DIR:-${HOME}/.config/lit-ledger}"
AI_CLI_CREATE_MARKER="${AI_CLI_CONFIG_ROOT}/.ai-clis-on-create-complete"
NPM_NETWORK_ARGS=(
	--fetch-retries=1
	--fetch-retry-mintimeout=1000
	--fetch-retry-maxtimeout=3000
	--fetch-timeout=10000
)

record_ai_cli_failure() {
	local failure="$1"

	FAILED+=("$failure")
	AI_CLI_FAILURES+=("$failure")
}

installed_npm_cli_version() {
	local package_name="$1"

	npm list --global "$package_name" --depth=0 --json 2>/dev/null |
		node -e 'const fs = require("node:fs"); const name = process.argv[1]; const parsed = JSON.parse(fs.readFileSync(0, "utf8")); process.stdout.write(parsed.dependencies?.[name]?.version || "");' "$package_name" 2>/dev/null || true
}

npm_cli_is_usable() {
	local binary_name="$1"
	local installed_version="$2"

	[[ -n "$installed_version" ]] && command -v "$binary_name" &>/dev/null && "$binary_name" --version &>/dev/null
}

use_installed_cli_or_fail() {
	local package_name="$1"
	local binary_name="$2"
	local label="$3"
	local reason="$4"
	local installed_version=""

	installed_version="$(installed_npm_cli_version "$package_name")"
	if ((AI_CLI_ALLOW_OFFLINE_FALLBACK)) && npm_cli_is_usable "$binary_name" "$installed_version"; then
		echo "   ${label} update unavailable (${reason}); using verified installed version ${installed_version}."
		return 0
	fi

	echo "   ${label} install FAILED (${reason})."
	record_ai_cli_failure "${label} (${reason})"
	return 1
}

install_npm_cli_latest() {
	local package_name="$1"
	local binary_name="$2"
	local label="$3"
	local version=""
	local latest_version=""
	local installed_version=""
	local install_args=(--global --no-audit --no-fund "${NPM_NETWORK_ARGS[@]}")

	echo ">> Installing ${label}..."

	if ! command -v npm &>/dev/null; then
		echo "   ${label} install FAILED (npm not found)."
		record_ai_cli_failure "${label} (npm not found)"
		return 1
	fi

	installed_version="$(installed_npm_cli_version "$package_name")"
	if ((AI_CLI_VERIFY_ONLY)); then
		if npm_cli_is_usable "$binary_name" "$installed_version"; then
			echo "   ${label} verified (${installed_version})."
			return 0
		fi
		echo "   ${label} verification FAILED (installed package or executable missing)."
		record_ai_cli_failure "${label} (installed package or executable missing)"
		return 1
	fi

	if ! latest_version="$(npm view "${package_name}@latest" version "${NPM_NETWORK_ARGS[@]}" 2>/dev/null)" || [[ -z "$latest_version" ]]; then
		use_installed_cli_or_fail "$package_name" "$binary_name" "$label" "npm registry lookup failed"
		return $?
	fi
	if [[ "$installed_version" == "$latest_version" ]] && npm_cli_is_usable "$binary_name" "$installed_version"; then
		echo "   ${label} already current (${latest_version})."
		return 0
	fi

	# These launchers need their own postinstall scripts under npm 12.
	case "$package_name" in
		@anthropic-ai/claude-code | opencode-ai)
			install_args+=("--allow-scripts=$package_name")
			;;
	esac

	if npm install "${install_args[@]}" "${package_name}@${latest_version}"; then
		installed_version="$(installed_npm_cli_version "$package_name")"
		if [[ "$installed_version" == "$latest_version" ]] && npm_cli_is_usable "$binary_name" "$installed_version"; then
			version="$($binary_name --version 2>/dev/null | head -n1 || true)"
			if [[ -n "$version" ]]; then
				echo "   ${label} done (${version})."
			else
				echo "   ${label} done."
			fi
		else
			echo "   ${label} install FAILED (latest package or executable missing after install)."
			record_ai_cli_failure "${label} (latest package or executable missing after install)"
			return 1
		fi
	else
		use_installed_cli_or_fail "$package_name" "$binary_name" "$label" "npm registry install failed"
		return $?
	fi

	return 0
}

ensure_writable_path() {
	local path="$1"
	local label="$2"

	if [[ -z "$path" ]]; then
		echo "   ${label} FAILED (empty path)."
		return 1
	fi

	if [[ ! -e "$path" ]]; then
		if ! mkdir -p -- "$path" 2>/dev/null; then
			echo "   ${label} FAILED (could not create $path without administrator privileges)."
			return 1
		fi
	fi
	if [[ ! -d "$path" || -L "$path" ]]; then
		echo "   ${label} FAILED (managed path must be a real directory: $path)."
		return 1
	fi

	if [[ ! -w "$path" ]]; then
		if ! command -v sudo &>/dev/null; then
			echo "   ${label} FAILED (sudo unavailable; path not writable: $path)."
			return 1
		fi

		if ! sudo find -P "$path" -xdev -maxdepth 0 -exec chown --no-dereference "$(id -u):$(id -g)" {} + ||
			! sudo find -P "$path" -xdev -maxdepth 0 -type d -exec chmod u+rwx {} +; then
			echo "   ${label} FAILED (ownership repair failed: $path)."
			return 1
		fi
	fi

	if [[ ! -w "$path" ]]; then
		echo "   ${label} FAILED (path remains non-writable: $path)."
		return 1
	fi

	return 0
}

canonical_strict_descendant() {
	local path="$1"
	local root="$2"
	local label="$3"
	local canonical_root=""
	local canonical_path=""

	if [[ -z "$path" || -z "$root" ]]; then
		echo "   ${label} FAILED (empty managed path or containment root)." >&2
		return 1
	fi
	if ! canonical_root="$(realpath -e -- "$root" 2>/dev/null)" || [[ ! -d "$canonical_root" ]]; then
		echo "   ${label} FAILED (containment root is unavailable: $root)." >&2
		return 1
	fi
	if ! canonical_path="$(realpath -m -- "$path" 2>/dev/null)" || [[ -z "$canonical_path" ]]; then
		echo "   ${label} FAILED (could not canonicalize managed path: $path)." >&2
		return 1
	fi

	case "$canonical_path" in
	"$canonical_root"/*) ;;
	*)
		echo "   ${label} FAILED (managed path must be a strict descendant of $canonical_root: $path)." >&2
		return 1
		;;
	esac

	printf '%s\n' "$canonical_path"
}

verify_canonical_directory() {
	local path="$1"
	local expected_path="$2"
	local label="$3"
	local canonical_path=""

	if ! canonical_path="$(realpath -e -- "$path" 2>/dev/null)" || [[ "$canonical_path" != "$expected_path" ]] || [[ ! -d "$canonical_path" ]] || [[ -L "$path" ]]; then
		echo "   ${label} FAILED (managed directory changed during validation: $path)." >&2
		return 1
	fi

	return 0
}

managed_tree_needs_repair() {
	local path="$1"
	local owner_uid=""
	local owner_gid=""
	local issue=""
	owner_uid="$(id -u)"
	owner_gid="$(id -g)"

	if ! issue="$(
		find -P "$path" -xdev \
			\( \
				! -user "$owner_uid" -o \
				! -group "$owner_gid" -o \
				\( -type d \( ! -writable -o ! -executable \) \) -o \
				\( ! -type d ! -type l ! -writable \) \
			\) \
			-print -quit 2>&1
	)"; then
		return 0
	fi

	[[ -n "$issue" ]]
}

ensure_writable_tree() {
	local path="$1"
	local label="$2"
	local expected_path="${3:-$1}"

	if ! ensure_writable_path "$path" "$label"; then
		return 1
	fi
	if ! verify_canonical_directory "$path" "$expected_path" "$label"; then
		return 1
	fi

	if ! managed_tree_needs_repair "$path"; then
		return 0
	fi

	if ! command -v sudo &>/dev/null; then
		echo "   ${label} FAILED (sudo unavailable; nested content is not owned and writable: $path)."
		return 1
	fi

	if ! sudo find -P "$path" -xdev -exec chown --no-dereference "$(id -u):$(id -g)" {} + ||
		! sudo find -P "$path" -xdev -type d -exec chmod u+rwx {} + ||
		! sudo find -P "$path" -xdev ! -type d ! -type l -exec chmod u+rw {} +; then
		echo "   ${label} FAILED (nested ownership repair failed: $path)."
		return 1
	fi

	if ! verify_canonical_directory "$path" "$expected_path" "$label" || managed_tree_needs_repair "$path"; then
		echo "   ${label} FAILED (nested content remains non-writable or non-owned: $path)."
		return 1
	fi

	return 0
}

ensure_contained_writable_path() {
	local requested_path="$1"
	local root="$2"
	local label="$3"
	local canonical_path=""

	if ! canonical_path="$(canonical_strict_descendant "$requested_path" "$root" "$label")"; then
		return 1
	fi
	if ! ensure_writable_path "$canonical_path" "$label"; then
		return 1
	fi
	verify_canonical_directory "$canonical_path" "$canonical_path" "$label"
}

ensure_contained_writable_tree() {
	local requested_path="$1"
	local root="$2"
	local label="$3"
	local canonical_path=""

	if ! canonical_path="$(canonical_strict_descendant "$requested_path" "$root" "$label")"; then
		return 1
	fi
	ensure_writable_tree "$canonical_path" "$label" "$canonical_path"
}

configure_user_npm_environment() {
	local npm_prefix_requested="${NPM_CONFIG_PREFIX:-${HOME}/.local}"
	local npm_cache_requested="${NPM_CONFIG_CACHE:-${HOME}/.npm}"
	local npm_prefix=""
	local npm_bin=""
	local npm_cache=""

	if ! npm_prefix="$(canonical_strict_descendant "$npm_prefix_requested" "$HOME" "npm user prefix")"; then
		return 1
	fi
	if ! npm_cache="$(canonical_strict_descendant "$npm_cache_requested" "$HOME" "npm cache")"; then
		return 1
	fi
	if ! npm_bin="$(canonical_strict_descendant "${npm_prefix}/bin" "$HOME" "npm user binary directory")"; then
		return 1
	fi

	if ! ensure_writable_tree "$npm_prefix" "npm user prefix" "$npm_prefix"; then
		return 1
	fi
	if ! ensure_writable_tree "$npm_bin" "npm user binary directory" "$npm_bin"; then
		return 1
	fi
	if ! ensure_writable_tree "$npm_cache" "npm cache" "$npm_cache"; then
		return 1
	fi

	export NPM_CONFIG_PREFIX="$npm_prefix"
	export NPM_CONFIG_CACHE="$npm_cache"
	export PATH="${npm_prefix}/bin:${PATH}"

	if ! npm config set prefix "$npm_prefix" --location=user; then
		echo "   npm user prefix FAILED (could not update user npm configuration)." >&2
		return 1
	fi
}

install_ai_clis_latest() {
	# @latest is intentional: each tool ships frequent compatibility and model updates.
	install_npm_cli_latest "@anthropic-ai/claude-code" "claude" "Claude Code CLI"
	install_npm_cli_latest "@openai/codex" "codex" "Codex CLI"
	install_npm_cli_latest "opencode-ai" "opencode" "OpenCode CLI"
	install_npm_cli_latest "@nanocollective/nanocoder" "nanocoder" "Nanocoder CLI"
}

if [[ "${1:-}" == "--ai-clis-only" ]]; then
	shift
	while (($# > 0)); do
		case "$1" in
		--allow-offline-fallback)
			AI_CLI_ALLOW_OFFLINE_FALLBACK=1
			;;
		--verify-only)
			AI_CLI_VERIFY_ONLY=1
			;;
		*)
			echo "ERROR: unknown AI CLI refresh option: $1" >&2
			exit 2
			;;
		esac
		shift
	done
	echo ">> Refreshing AI coding CLIs..."
	if ! configure_user_npm_environment; then
		echo "ERROR: npm user environment could not be configured." >&2
		exit 1
	fi
	install_ai_clis_latest
	if ((${#AI_CLI_FAILURES[@]} > 0)); then
		echo "ERROR: required AI coding CLI refresh failed: ${AI_CLI_FAILURES[*]}" >&2
		exit 1
	fi
	echo ">> AI coding CLIs are current."
	exit 0
fi

discover_node_modules_mount_targets() {
	local devcontainer_json="$1"
	local workspace_root="$2"

	if [[ ! -f "$devcontainer_json" ]]; then
		return 0
	fi

	node --input-type=module - "$devcontainer_json" "$workspace_root" <<'NODE'
import fs from "node:fs";
import { pathToFileURL } from "node:url";

const devcontainerJson = process.argv[2];
const workspaceRoot = process.argv[3];
const source = fs.readFileSync(devcontainerJson, "utf8");
const jsoncHelperUrl = new URL("scripts/lib/jsonc.mjs", pathToFileURL(`${workspaceRoot}/`));
const { parseJsonc } = await import(jsoncHelperUrl.href);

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

let parsed;
try {
	parsed = parseJsonc(source);
} catch {
	process.exit(1);
}

if (!parsed || typeof parsed !== "object" || Array.isArray(parsed) || !Array.isArray(parsed.mounts)) {
	process.exit(0);
}

for (const mount of parsed.mounts) {
	const parsedMount = parseMount(mount);
	if (!parsedMount) {
		continue;
	}
	const target = parsedMount.get("target");
	if (
		parsedMount.get("type") !== "volume" ||
		typeof target !== "string" ||
		!target.startsWith("${containerWorkspaceFolder}/") ||
		!target.endsWith("/node_modules")
	) {
		continue;
	}
	const resolved = target.replace("${containerWorkspaceFolder}", workspaceRoot);
	console.log(resolved);
}
NODE
}

ensure_writable_devcontainer_paths() {
	local workspace_root="$1"
	local canonical_workspace_root=""
	local canonical_home=""
	local preflight_failures=0
	local -a failed_paths=()
	local -A repaired_paths=()
	local package_json=""
	local package_dir=""
	local package_label=""
	local node_modules_dir=""
	local node_modules_label=""
	local mount_target=""
	local mount_target_label=""
	local package_json_list=""
	local node_modules_dir_list=""
	local mount_targets_list=""
	local find_errors=""
	local failed_path=""

	if ! canonical_workspace_root="$(realpath -e -- "$workspace_root" 2>/dev/null)" || [[ ! -d "$canonical_workspace_root" ]]; then
		echo "   Writable volume preflight FAILED (workspace root could not be canonicalized: $workspace_root)."
		return 1
	fi
	workspace_root="$canonical_workspace_root"
	if ! canonical_home="$(realpath -e -- "$HOME" 2>/dev/null)" || [[ ! -d "$canonical_home" ]]; then
		echo "   Writable volume preflight FAILED (home directory could not be canonicalized: $HOME)."
		return 1
	fi

	if ! package_json_list="$(mktemp)"; then
		echo "   Writable volume preflight FAILED (could not create temporary file)."
		return 1
	fi
	if ! node_modules_dir_list="$(mktemp)"; then
		echo "   Writable volume preflight FAILED (could not create temporary file)."
		rm -f "$package_json_list"
		return 1
	fi
	if ! mount_targets_list="$(mktemp)"; then
		echo "   Writable volume preflight FAILED (could not create temporary file)."
		rm -f "$package_json_list" "$node_modules_dir_list"
		return 1
	fi
	if ! find_errors="$(mktemp)"; then
		echo "   Writable volume preflight FAILED (could not create temporary file)."
		rm -f "$package_json_list" "$node_modules_dir_list" "$mount_targets_list"
		return 1
	fi

	if ! ensure_contained_writable_path "${HOME}/.cache" "$canonical_home" "home cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("home cache (${HOME}/.cache)")
	fi
	if ! ensure_contained_writable_path "${HOME}/.cache/Microsoft" "$canonical_home" "vscode cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("vscode cache (${HOME}/.cache/Microsoft)")
	fi
	if ! ensure_contained_writable_tree "${HOME}/.npm" "$canonical_home" "npm cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("npm cache (${HOME}/.npm)")
	fi
	# Named-volume mounts need the RECURSIVE helper. Their contents are
	# populated by the image build under the image's UID, and
	# `updateRemoteUserUID` can then renumber the vscode user to match the host
	# — leaving nested files owned by a UID that no longer exists. Repairing
	# only the mount point would leave `go build` and `go test` failing with
	# permission errors on the cache contents after a rebuild.
	if ! ensure_contained_writable_tree "${HOME}/go/pkg/mod" "$canonical_home" "go module cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("go module cache (${HOME}/go/pkg/mod)")
	fi
	if ! ensure_contained_writable_tree "${HOME}/.cache/go-build" "$canonical_home" "go build cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("go build cache (${HOME}/.cache/go-build)")
	fi

	if ! find "$workspace_root" -path '*/node_modules' -prune -o -path '*/.git' -prune -o -name package.json -print0 >"$package_json_list" 2>"$find_errors"; then
		echo "   Writable volume preflight FAILED (workspace package discovery failed)."
		if [[ -s "$find_errors" ]]; then
			sed 's/^/     /' "$find_errors"
		fi
		rm -f "$package_json_list" "$node_modules_dir_list" "$mount_targets_list" "$find_errors"
		return 1
	fi

	if [[ -s "$find_errors" ]]; then
		echo "   Writable volume preflight FAILED (workspace package discovery emitted errors)."
		sed 's/^/     /' "$find_errors"
		rm -f "$package_json_list" "$node_modules_dir_list" "$mount_targets_list" "$find_errors"
		return 1
	fi

	while IFS= read -r -d '' package_json; do
		package_dir="$(dirname "$package_json")"
		if [[ "$package_dir" == "$workspace_root" ]]; then
			package_label="repo root"
		else
			package_label="$(realpath --relative-to="$workspace_root" "$package_dir" 2>/dev/null || printf '%s' "$package_dir")"
		fi

		if [[ -n "${repaired_paths["${package_dir}/node_modules"]:-}" ]]; then
			continue
		fi
		repaired_paths["${package_dir}/node_modules"]=1

		if ! ensure_contained_writable_tree "${package_dir}/node_modules" "$workspace_root" "node_modules volume (${package_label})"; then
			preflight_failures=$((preflight_failures + 1))
			failed_paths+=("node_modules volume (${package_label}) at ${package_dir}/node_modules")
		fi
	done <"$package_json_list"

	: >"$find_errors"
	if ! discover_node_modules_mount_targets "${workspace_root}/.devcontainer/devcontainer.json" "$workspace_root" >"$mount_targets_list" 2>"$find_errors"; then
		echo "   Writable volume preflight FAILED (devcontainer mount discovery failed)."
		if [[ -s "$find_errors" ]]; then
			sed 's/^/     /' "$find_errors"
		fi
		rm -f "$package_json_list" "$node_modules_dir_list" "$mount_targets_list" "$find_errors"
		return 1
	fi

	if [[ -s "$find_errors" ]]; then
		echo "   Writable volume preflight FAILED (devcontainer mount discovery emitted errors)."
		sed 's/^/     /' "$find_errors"
		rm -f "$package_json_list" "$node_modules_dir_list" "$mount_targets_list" "$find_errors"
		return 1
	fi

	while IFS= read -r mount_target; do
		if [[ -z "$mount_target" ]]; then
			continue
		fi
		if [[ -n "${repaired_paths["$mount_target"]:-}" ]]; then
			continue
		fi
		repaired_paths["$mount_target"]=1

		mount_target_label="$(realpath --relative-to="$workspace_root" "$mount_target" 2>/dev/null || printf '%s' "$mount_target")"
		if ! ensure_contained_writable_tree "$mount_target" "$workspace_root" "node_modules mount (${mount_target_label})"; then
			preflight_failures=$((preflight_failures + 1))
			failed_paths+=("node_modules mount (${mount_target_label}) at ${mount_target}")
		fi
	done <"$mount_targets_list"

	: >"$find_errors"
	if ! find "$workspace_root" -path '*/.git' -prune -o -type d -name node_modules -print0 >"$node_modules_dir_list" 2>"$find_errors"; then
		echo "   Writable volume preflight FAILED (node_modules discovery failed)."
		if [[ -s "$find_errors" ]]; then
			sed 's/^/     /' "$find_errors"
		fi
		rm -f "$package_json_list" "$node_modules_dir_list" "$mount_targets_list" "$find_errors"
		return 1
	fi

	if [[ -s "$find_errors" ]]; then
		echo "   Writable volume preflight FAILED (node_modules discovery emitted errors)."
		sed 's/^/     /' "$find_errors"
		rm -f "$package_json_list" "$node_modules_dir_list" "$mount_targets_list" "$find_errors"
		return 1
	fi

	while IFS= read -r -d '' node_modules_dir; do
		if [[ -n "${repaired_paths["$node_modules_dir"]:-}" ]]; then
			continue
		fi
		repaired_paths["$node_modules_dir"]=1

		node_modules_label="$(realpath --relative-to="$workspace_root" "$node_modules_dir" 2>/dev/null || printf '%s' "$node_modules_dir")"
		if ! ensure_contained_writable_tree "$node_modules_dir" "$workspace_root" "node_modules mount (${node_modules_label})"; then
			preflight_failures=$((preflight_failures + 1))
			failed_paths+=("node_modules mount (${node_modules_label}) at ${node_modules_dir}")
		fi
	done <"$node_modules_dir_list"

	rm -f "$package_json_list" "$node_modules_dir_list" "$mount_targets_list" "$find_errors"

	if ((preflight_failures > 0)); then
		echo "   Writable volume preflight FAILED (${preflight_failures} path(s))."
		for failed_path in "${failed_paths[@]}"; do
			echo "     - ${failed_path}"
		done
		return 1
	fi

	return 0
}

# ---------------------------------------------------------------------------
# Writable cache and node_modules mount ownership
# ---------------------------------------------------------------------------
echo ">> Ensuring writable workspace caches and node_modules volumes..."
workspace_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if ! ensure_writable_devcontainer_paths "$workspace_root"; then
	exit 1
fi
if ! configure_user_npm_environment; then
	echo "ERROR: npm user environment could not be configured." >&2
	exit 1
fi
echo "   Writable volume preflight done."

# ---------------------------------------------------------------------------
# System packages (consolidated single apt-get update)
# ---------------------------------------------------------------------------
echo ">> Installing system packages..."
PACKAGES=()
command -v sqlite3 &>/dev/null || PACKAGES+=(sqlite3 libsqlite3-dev)
command -v shellcheck &>/dev/null || PACKAGES+=(shellcheck)
python3 -m pip --version &>/dev/null || PACKAGES+=(python3-pip python3-venv)

if [[ ${#PACKAGES[@]} -gt 0 ]]; then
	if sudo apt-get update -q && DEBIAN_FRONTEND=noninteractive sudo apt-get install -y -q --no-install-recommends "${PACKAGES[@]}"; then
		echo "   System packages done."
	else
		echo "   System packages FAILED (non-fatal)."
		FAILED+=("system packages: ${PACKAGES[*]}")
	fi
else
	echo "   System packages done (nothing to install)."
fi

if ! python3 -m pip --version &>/dev/null; then
	echo "ERROR: python3-pip is required for the pinned Python dev tools but is unavailable after system package installation." >&2
	exit 1
fi

# ---------------------------------------------------------------------------
# Go tools
# ---------------------------------------------------------------------------
echo ">> Installing Go tools..."
# @latest is intentional: gopls releases track Go minor releases; a pinned version causes
# VS Code Go extension compatibility warnings when the toolchain is newer than gopls.
go install golang.org/x/tools/gopls@latest ||
	FAILED+=("gopls")
go install github.com/go-delve/delve/cmd/dlv@v1.27.2 ||
	FAILED+=("dlv")
go install honnef.co/go/tools/cmd/staticcheck@v0.8.2 ||
	FAILED+=("staticcheck")
go install golang.org/x/tools/cmd/goimports@v0.53.0 ||
	FAILED+=("goimports")
go install mvdan.cc/sh/v3/cmd/shfmt@v3.15.0 ||
	FAILED+=("shfmt")
echo "   Go tools done."

# golangci-lint — installed via go install for cryptographic integrity verification
echo ">> Installing golangci-lint..."
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 ||
	FAILED+=("golangci-lint")
echo "   golangci-lint done."

# ---------------------------------------------------------------------------
# Python dev tools (pinned)
# ---------------------------------------------------------------------------
echo ">> Installing Python dev tools..."
# Use `python3 -m pip` rather than bare `pip`: the `pip` executable may not
# be on PATH in all container environments. Bookworm marks its interpreter
# externally managed, so this isolated development image explicitly permits
# the pinned developer-tool installs.
PIP_INSTALL=(python3 -m pip)
if command -v sudo &>/dev/null; then
	PIP_INSTALL=(sudo python3 -m pip)
fi
PYTHON_TOOLS_FAILED=0
"${PIP_INSTALL[@]}" install --no-cache-dir \
	--break-system-packages \
	ruff==0.17.6 mypy==2.4.1 pytest==9.2.0 yamllint==1.38.0 ||
	{
		FAILED+=("python dev tools")
		PYTHON_TOOLS_FAILED=1
	}
echo "   Python dev tools done."
if ((PYTHON_TOOLS_FAILED)); then
	echo "ERROR: required Python dev tools could not be installed." >&2
	exit 1
fi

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
echo ">> Installing actionlint..."
if command -v actionlint &>/dev/null; then
	echo "   actionlint already present."
else
	if go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12; then
		gopath="$(go env GOPATH)"
		if [[ -z "$gopath" ]]; then
			gopath="${HOME}/go"
		fi
		actionlint_bin="$gopath/bin/actionlint"
		if [[ ! -x "$actionlint_bin" ]]; then
			echo "   actionlint install FAILED (compiled binary missing at $actionlint_bin)."
			FAILED+=("actionlint (go install succeeded but binary was not found in GOPATH/bin)")
		elif sudo install -m 0755 "$actionlint_bin" /usr/local/bin/actionlint; then
			echo "   actionlint done."
		else
			echo "   actionlint install FAILED (could not install binary to /usr/local/bin)."
			FAILED+=("actionlint (required for workflow-file commits; pre-commit/push preflights enforce this)")
		fi
	else
		echo "   actionlint install FAILED (non-fatal for setup, required for workflow commits)."
		FAILED+=("actionlint (required for workflow-file commits; pre-commit/push preflights enforce this)")
	fi
fi

# ---------------------------------------------------------------------------
# AI coding CLIs
# ---------------------------------------------------------------------------
install_ai_clis_latest

# ---------------------------------------------------------------------------
# Report failures
# ---------------------------------------------------------------------------
if [[ ${#FAILED[@]} -gt 0 ]]; then
	echo ""
	echo "WARNING: The following setup steps failed:"
	for f in "${FAILED[@]}"; do
		echo "  - $f"
	done
	echo "You may need to install optional tools manually."
fi

if ((${#AI_CLI_FAILURES[@]} > 0)); then
	echo "ERROR: required AI coding CLIs were not installed: ${AI_CLI_FAILURES[*]}" >&2
	exit 1
fi

if mkdir -p "$AI_CLI_CONFIG_ROOT" 2>/dev/null && : >"$AI_CLI_CREATE_MARKER"; then
	chmod 600 "$AI_CLI_CREATE_MARKER" 2>/dev/null || true
else
	echo "WARNING: could not record the completed AI CLI install; the first post-start will perform a bounded online refresh." >&2
fi

echo ""
echo ">> on-create.sh complete."
