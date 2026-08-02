#!/usr/bin/env bash
# =============================================================================
# Lit Ledger — Dev Container: On-Create (heavy installs)
# Runs once when the container is first created.
# =============================================================================
set -uo pipefail

FAILED=()

install_npm_cli_latest() {
	local package_name="$1"
	local binary_name="$2"
	local label="$3"
	local version=""

	echo ">> Installing ${label}..."

	if ! command -v npm &>/dev/null; then
		echo "   ${label} install FAILED (npm not found)."
		FAILED+=("${label} (npm not found)")
		return 0
	fi

	if npm install -g "${package_name}@latest"; then
		if command -v "$binary_name" &>/dev/null; then
			version="$($binary_name --version 2>/dev/null | head -n1 || true)"
			if [[ -n "$version" ]]; then
				echo "   ${label} done (${version})."
			else
				echo "   ${label} done."
			fi
		else
			echo "   ${label} install FAILED (${binary_name} binary not on PATH after install)."
			FAILED+=("${label} (${binary_name} missing after install)")
		fi
	else
		echo "   ${label} install FAILED (non-fatal)."
		FAILED+=("${label}")
	fi
}

ensure_writable_path() {
	local path="$1"
	local label="$2"

	if [[ -z "$path" ]]; then
		echo "   ${label} FAILED (empty path)."
		return 1
	fi

	if [[ ! -e "$path" ]]; then
		if ! mkdir -p "$path" 2>/dev/null; then
			if ! command -v sudo &>/dev/null || ! sudo mkdir -p "$path"; then
				echo "   ${label} FAILED (could not create $path)."
				return 1
			fi
		fi
	fi

	if [[ ! -w "$path" ]]; then
		if ! command -v sudo &>/dev/null; then
			echo "   ${label} FAILED (sudo unavailable; path not writable: $path)."
			return 1
		fi

		if ! sudo chown -R --no-dereference "$(id -u):$(id -g)" "$path" || ! sudo chmod -R u+rwX "$path"; then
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
	if (typeof target !== "string" || !target.endsWith("/node_modules")) {
		continue;
	}
	const resolved = target.replace("${containerWorkspaceFolder}", workspaceRoot);
	console.log(resolved);
}
NODE
}

ensure_writable_devcontainer_paths() {
	local workspace_root="$1"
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

	if ! ensure_writable_path "/home/vscode/.cache" "home cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("home cache (/home/vscode/.cache)")
	fi
	if ! ensure_writable_path "/home/vscode/.cache/Microsoft" "vscode cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("vscode cache (/home/vscode/.cache/Microsoft)")
	fi
	if ! ensure_writable_path "/home/vscode/.npm" "npm cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("npm cache (/home/vscode/.npm)")
	fi
	if ! ensure_writable_path "/home/vscode/go/pkg/mod" "go module cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("go module cache (/home/vscode/go/pkg/mod)")
	fi
	if ! ensure_writable_path "/home/vscode/.cache/go-build" "go build cache"; then
		preflight_failures=$((preflight_failures + 1))
		failed_paths+=("go build cache (/home/vscode/.cache/go-build)")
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

		if ! ensure_writable_path "${package_dir}/node_modules" "node_modules volume (${package_label})"; then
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
		if ! ensure_writable_path "$mount_target" "node_modules mount (${mount_target_label})"; then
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
		if ! ensure_writable_path "$node_modules_dir" "node_modules mount (${node_modules_label})"; then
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
go install github.com/go-delve/delve/cmd/dlv@v1.26.1 ||
	FAILED+=("dlv")
go install honnef.co/go/tools/cmd/staticcheck@v0.7.0 ||
	FAILED+=("staticcheck")
go install golang.org/x/tools/cmd/goimports@v0.44.0 ||
	FAILED+=("goimports")
go install mvdan.cc/sh/v3/cmd/shfmt@v3.13.0 ||
	FAILED+=("shfmt")
echo "   Go tools done."

# golangci-lint — installed via go install for cryptographic integrity verification
echo ">> Installing golangci-lint..."
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.11.4 ||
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
	ruff==0.15.9 mypy==1.20.0 pytest==9.0.2 yamllint==1.37.1 ||
	{ FAILED+=("python dev tools"); PYTHON_TOOLS_FAILED=1; }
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
# @latest is intentional: Claude Code ships frequent capability updates; a newer version
# is always a safe upgrade and ensures access to the latest model interactions.
install_npm_cli_latest "@anthropic-ai/claude-code" "claude" "Claude Code CLI"

# @latest is intentional per Codex CLI guidance for frequent releases.
install_npm_cli_latest "@openai/codex" "codex" "Codex CLI"

# ---------------------------------------------------------------------------
# Report failures (non-fatal)
# ---------------------------------------------------------------------------
if [[ ${#FAILED[@]} -gt 0 ]]; then
	echo ""
	echo "WARNING: The following installs failed (non-fatal):"
	for f in "${FAILED[@]}"; do
		echo "  - $f"
	done
	echo "You may need to install them manually."
fi

echo ""
echo ">> on-create.sh complete."
