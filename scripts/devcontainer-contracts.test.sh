#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

readonly DEVCONTAINER_JSON=".devcontainer/devcontainer.json"
readonly DEVCONTAINER_LOCK=".devcontainer/devcontainer-lock.json"
readonly DEVCONTAINER_DOCKERFILE=".devcontainer/Dockerfile"
readonly DEVCONTAINER_GITHUB_MCP_INSTALLER=".devcontainer/install-github-mcp.sh"
readonly DEVCONTAINER_UV_INSTALLER=".devcontainer/install-uv.sh"
readonly DEVCONTAINER_ON_CREATE=".devcontainer/on-create.sh"
readonly DEVCONTAINER_POST_CREATE=".devcontainer/post-create.sh"
readonly DEVCONTAINER_POST_START=".devcontainer/post-start.sh"
readonly DEVCONTAINER_VSCODIUM_LAUNCHER="scripts/devcontainer-vscodium.sh"
readonly MCP_HYDRATOR="scripts/mcp-hydrate.sh"
readonly MCP_ENV_EXPORTER="scripts/mcp/env-export.sh"
readonly MCP_CONFIGURE="scripts/mcp/configure.mjs"
readonly MCP_SERVERS="scripts/mcp/servers.mjs"
readonly MCP_VERSIONS="scripts/mcp/versions.json"
readonly MCP_SECRETS_CHECK="scripts/check-mcp-secrets.sh"
readonly ENV_EXAMPLE=".env.example"

assert_ai_cli_restart_behavior() {
	local fixture_dir=""
	local fake_bin=""
	local config_dir=""
	local online_sentinel=""
	local broken_sentinel=""
	local repair_sentinel=""
	local marker_observed_sentinel=""
	local moving_tag_state_dir=""
	local install_log=""
	local install_requests=""
	local output=""
	local rc=0
	local binary=""
	local expected_spec=""

	if ! contract_assign_temp_dir \
		fixture_dir \
		"devcontainer AI CLI restart fixture must be creatable" \
		"$DEVCONTAINER_ON_CREATE" \
		"tempdir"; then
		return 0
	fi

	fake_bin="$fixture_dir/bin"
	config_dir="$fixture_dir/config"
	online_sentinel="$fixture_dir/online-attempted"
	broken_sentinel="$fixture_dir/nanocoder-broken"
	repair_sentinel="$fixture_dir/nanocoder-repaired"
	marker_observed_sentinel="$fixture_dir/marker-observed-during-verification"
	moving_tag_state_dir="$fixture_dir/moving-tag-state"
	install_log="$fixture_dir/install-requests"
	mkdir -p "$fake_bin" "$config_dir" "$fixture_dir/home" "$moving_tag_state_dir"

	cat >"$fake_bin/npm" <<'SH'
#!/usr/bin/env bash
set -u

case "${1:-}" in
config)
	exit 0
	;;
list)
	package_name="${3:-unknown}"
	version="1.0.0"
	if [[ "${FAKE_NPM_MODE:-unavailable}" == "moving-tag" ]]; then
		case "$package_name" in
		"@anthropic-ai/claude-code") package_key="claude" ;;
		"@openai/codex") package_key="codex" ;;
		"opencode-ai") package_key="opencode" ;;
		"@nanocollective/nanocoder") package_key="nanocoder" ;;
		*) exit 1 ;;
		esac
		state_file="${FAKE_NPM_STATE_DIR:?}/${package_key}"
		version="0.9.0"
		if [[ -f "$state_file" ]]; then
			version="$(<"$state_file")"
		fi
	elif [[ "$package_name" == "@nanocollective/nanocoder" && -e "${FAKE_NPM_REPAIR_SENTINEL:-}" ]]; then
		version="2.0.0"
	fi
	printf '{"dependencies":{"%s":{"version":"%s"}}}\n' "$package_name" "$version"
	exit 0
	;;
view)
	: >"${FAKE_NPM_ONLINE_SENTINEL:?}"
	if [[ "${FAKE_NPM_MODE:-unavailable}" == "moving-tag" ]]; then
		printf '1.0.0\n'
		exit 0
	fi
	if [[ "${FAKE_NPM_MODE:-unavailable}" == "repair" ]]; then
		if [[ "${2:-}" == "@nanocollective/nanocoder@latest" ]]; then
			printf '2.0.0\n'
		else
			printf '1.0.0\n'
		fi
		exit 0
	fi
	exit 1
	;;
install)
	: >"${FAKE_NPM_ONLINE_SENTINEL:?}"
	if [[ "${FAKE_NPM_MODE:-unavailable}" == "moving-tag" ]]; then
		package_spec="${!#}"
		printf '%s\n' "$package_spec" >>"${FAKE_NPM_INSTALL_LOG:?}"
		approvals=()
		for arg in "$@"; do
			[[ "$arg" != --allow-scripts* ]] || approvals+=("$arg")
		done
		case "$package_spec" in
		"@anthropic-ai/claude-code@"* | "opencode-ai@"*)
			[[ "${approvals[*]}" == "--allow-scripts=${package_spec%@*}" ]] || exit 1
			;;
		*)
			((${#approvals[@]} == 0)) || exit 1
			;;
		esac
		case "$package_spec" in
		"@anthropic-ai/claude-code@1.0.0") package_key="claude"; version="1.0.0" ;;
		"@openai/codex@1.0.0") package_key="codex"; version="1.0.0" ;;
		"opencode-ai@1.0.0") package_key="opencode"; version="1.0.0" ;;
		"@nanocollective/nanocoder@1.0.0") package_key="nanocoder"; version="1.0.0" ;;
		"@anthropic-ai/claude-code@latest") package_key="claude"; version="2.0.0" ;;
		"@openai/codex@latest") package_key="codex"; version="2.0.0" ;;
		"opencode-ai@latest") package_key="opencode"; version="2.0.0" ;;
		"@nanocollective/nanocoder@latest") package_key="nanocoder"; version="2.0.0" ;;
		*) exit 1 ;;
		esac
		printf '%s\n' "$version" >"${FAKE_NPM_STATE_DIR:?}/${package_key}"
		exit 0
	fi
	if [[ "${FAKE_NPM_MODE:-unavailable}" == "repair" ]]; then
		package_spec="${!#}"
		if [[ "$package_spec" == "@nanocollective/nanocoder@2.0.0" ]]; then
			: >"${FAKE_NPM_REPAIR_SENTINEL:?}"
			rm -f "${FAKE_NANOCODER_BROKEN_SENTINEL:?}"
		fi
		exit 0
	fi
	exit 1
	;;
*)
	exit 2
	;;
esac
SH

	cat >"$fake_bin/fake-ai-cli" <<'SH'
#!/usr/bin/env bash
set -u

binary_name="${0##*/}"
if [[ -n "${FAKE_AI_CREATE_MARKER:-}" && -e "$FAKE_AI_CREATE_MARKER" ]]; then
	: >"${FAKE_MARKER_OBSERVED_SENTINEL:?}"
fi
if [[ "$binary_name" == "nanocoder" && -n "${FAKE_NANOCODER_BROKEN_SENTINEL:-}" && -e "$FAKE_NANOCODER_BROKEN_SENTINEL" ]]; then
	exit 1
fi
printf '%s 1.0.0\n' "$binary_name"
SH

	for binary in claude codex opencode nanocoder; do
		cp "$fake_bin/fake-ai-cli" "$fake_bin/$binary"
	done
	chmod 0755 "$fake_bin/npm" "$fake_bin/fake-ai-cli" "$fake_bin/claude" "$fake_bin/codex" "$fake_bin/opencode" "$fake_bin/nanocoder"

	: >"$config_dir/.ai-clis-on-create-complete"
	set +e
	output="$(
		HOME="$fixture_dir/home" \
			PATH="$fake_bin:$PATH" \
			NPM_CONFIG_PREFIX="$fixture_dir/home/npm-prefix" \
			NPM_CONFIG_CACHE="$fixture_dir/home/npm-cache" \
			LIT_LEDGER_AI_CONFIG_DIR="$config_dir" \
			FAKE_NPM_ONLINE_SENTINEL="$online_sentinel" \
			FAKE_NPM_REPAIR_SENTINEL="$repair_sentinel" \
			FAKE_NANOCODER_BROKEN_SENTINEL="$broken_sentinel" \
			FAKE_AI_CREATE_MARKER="$config_dir/.ai-clis-on-create-complete" \
			FAKE_MARKER_OBSERVED_SENTINEL="$marker_observed_sentinel" \
			bash "$DEVCONTAINER_POST_START" 2>&1
	)"
	rc=$?
	set -e
	if ((rc != 0)); then
		contract_record_failure \
			"first post-start after create must verify installed AI CLIs without a redundant registry request" \
			"$DEVCONTAINER_POST_START" \
			"exit" \
			"exit=${rc}: ${output}"
	elif [[ -e "$online_sentinel" ]]; then
		contract_record_failure \
			"first post-start after create must skip the redundant online AI CLI refresh" \
			"$DEVCONTAINER_POST_START" \
			"online-request" \
			"npm view/install was invoked"
	elif [[ -e "$config_dir/.ai-clis-on-create-complete" ]]; then
		contract_record_failure \
			"first post-start must consume the successful on-create marker" \
			"$DEVCONTAINER_POST_START" \
			"marker" \
			"marker remains"
	elif [[ -e "$marker_observed_sentinel" ]]; then
		contract_record_failure \
			"first post-start must consume the on-create marker before verifying AI CLIs" \
			"$DEVCONTAINER_POST_START" \
			"marker-order" \
			"an AI CLI observed the marker during verification"
	fi

	set +e
	output="$(
		HOME="$fixture_dir/home" \
			PATH="$fake_bin:$PATH" \
			NPM_CONFIG_PREFIX="$fixture_dir/home/npm-prefix" \
			NPM_CONFIG_CACHE="$fixture_dir/home/npm-cache" \
			LIT_LEDGER_AI_CONFIG_DIR="$config_dir" \
			FAKE_NPM_ONLINE_SENTINEL="$online_sentinel" \
			FAKE_NPM_REPAIR_SENTINEL="$repair_sentinel" \
			FAKE_NANOCODER_BROKEN_SENTINEL="$broken_sentinel" \
			FAKE_AI_CREATE_MARKER="$config_dir/.ai-clis-on-create-complete" \
			FAKE_MARKER_OBSERVED_SENTINEL="$marker_observed_sentinel" \
			bash "$DEVCONTAINER_POST_START" 2>&1
	)"
	rc=$?
	set -e
	if ((rc != 0)) || [[ "$output" != *"using verified installed version 1.0.0"* ]]; then
		contract_record_failure \
			"later post-start must keep verified installed AI CLIs when the npm registry is unavailable" \
			"$DEVCONTAINER_POST_START" \
			"offline-fallback" \
			"exit=${rc}: ${output}"
	fi

	rm -f "$online_sentinel" "$repair_sentinel" "$marker_observed_sentinel"
	: >"$config_dir/.ai-clis-on-create-complete"
	: >"$broken_sentinel"
	set +e
	output="$(
		HOME="$fixture_dir/home" \
			PATH="$fake_bin:$PATH" \
			NPM_CONFIG_PREFIX="$fixture_dir/home/npm-prefix" \
			NPM_CONFIG_CACHE="$fixture_dir/home/npm-cache" \
			LIT_LEDGER_AI_CONFIG_DIR="$config_dir" \
			FAKE_NPM_MODE=repair \
			FAKE_NPM_ONLINE_SENTINEL="$online_sentinel" \
			FAKE_NPM_REPAIR_SENTINEL="$repair_sentinel" \
			FAKE_NANOCODER_BROKEN_SENTINEL="$broken_sentinel" \
			FAKE_AI_CREATE_MARKER="$config_dir/.ai-clis-on-create-complete" \
			FAKE_MARKER_OBSERVED_SENTINEL="$marker_observed_sentinel" \
			bash "$DEVCONTAINER_POST_START" 2>&1
	)"
	rc=$?
	set -e
	if ((rc != 0)); then
		contract_record_failure \
			"failed first AI CLI verification must transition to a successful bounded online repair" \
			"$DEVCONTAINER_POST_START" \
			"repair-exit" \
			"exit=${rc}: ${output}"
	elif [[ -e "$config_dir/.ai-clis-on-create-complete" ]]; then
		contract_record_failure \
			"failed first AI CLI verification must still consume the on-create marker" \
			"$DEVCONTAINER_POST_START" \
			"marker" \
			"marker remains"
	elif [[ -e "$marker_observed_sentinel" ]]; then
		contract_record_failure \
			"failed first AI CLI verification must consume the marker before verification starts" \
			"$DEVCONTAINER_POST_START" \
			"marker-order" \
			"an AI CLI observed the marker during failed verification"
	elif [[ ! -e "$online_sentinel" || ! -e "$repair_sentinel" || -e "$broken_sentinel" ]]; then
		contract_record_failure \
			"failed first AI CLI verification must perform and verify an online repair" \
			"$DEVCONTAINER_POST_START" \
			"repair" \
			"online=$(test -e "$online_sentinel" && echo yes || echo no), repaired=$(test -e "$repair_sentinel" && echo yes || echo no), broken=$(test -e "$broken_sentinel" && echo yes || echo no): ${output}"
	elif [[ "$output" != *"Initial AI CLI verification failed; attempting a bounded online repair"* ]]; then
		contract_record_failure \
			"failed first AI CLI verification must make the repair transition observable" \
			"$DEVCONTAINER_POST_START" \
			"repair-log" \
			"$output"
	fi

	rm -f "$online_sentinel" "$repair_sentinel" "$marker_observed_sentinel"
	: >"$config_dir/.ai-clis-on-create-complete"
	: >"$broken_sentinel"
	set +e
	output="$(
		HOME="$fixture_dir/home" \
			PATH="$fake_bin:$PATH" \
			NPM_CONFIG_PREFIX="$fixture_dir/home/npm-prefix" \
			NPM_CONFIG_CACHE="$fixture_dir/home/npm-cache" \
			LIT_LEDGER_AI_CONFIG_DIR="$config_dir" \
			FAKE_NPM_ONLINE_SENTINEL="$online_sentinel" \
			FAKE_NPM_REPAIR_SENTINEL="$repair_sentinel" \
			FAKE_NANOCODER_BROKEN_SENTINEL="$broken_sentinel" \
			FAKE_AI_CREATE_MARKER="$config_dir/.ai-clis-on-create-complete" \
			FAKE_MARKER_OBSERVED_SENTINEL="$marker_observed_sentinel" \
			bash "$DEVCONTAINER_POST_START" 2>&1
	)"
	rc=$?
	set -e
	if ((rc == 0)); then
		contract_record_failure \
			"failed first AI CLI verification must remain fatal when online repair fails" \
			"$DEVCONTAINER_POST_START" \
			"missing-cli" \
			"unexpected success: ${output}"
	elif [[ -e "$config_dir/.ai-clis-on-create-complete" ]]; then
		contract_record_failure \
			"failed first AI CLI verification must consume the on-create marker even when repair fails" \
			"$DEVCONTAINER_POST_START" \
			"marker" \
			"marker remains after fatal repair failure: ${output}"
	elif [[ -e "$marker_observed_sentinel" ]]; then
		contract_record_failure \
			"fatal first AI CLI verification must consume the marker before verification starts" \
			"$DEVCONTAINER_POST_START" \
			"marker-order" \
			"an AI CLI observed the marker during fatal verification: ${output}"
	fi

	set +e
	output="$(
		HOME="$fixture_dir/home" \
			PATH="$fake_bin:$PATH" \
			NPM_CONFIG_PREFIX="$fixture_dir/home/npm-prefix" \
			NPM_CONFIG_CACHE="$fixture_dir/home/npm-cache" \
			LIT_LEDGER_AI_CONFIG_DIR="$config_dir" \
			FAKE_NPM_ONLINE_SENTINEL="$online_sentinel" \
			FAKE_NPM_REPAIR_SENTINEL="$repair_sentinel" \
			FAKE_NANOCODER_BROKEN_SENTINEL="$broken_sentinel" \
			FAKE_AI_CREATE_MARKER="$config_dir/.ai-clis-on-create-complete" \
			FAKE_MARKER_OBSERVED_SENTINEL="$marker_observed_sentinel" \
			bash "$DEVCONTAINER_ON_CREATE" --ai-clis-only 2>&1
	)"
	rc=$?
	set -e
	if ((rc == 0)); then
		contract_record_failure \
			"strict create/rebuild AI CLI installs must fail when latest-version lookup is unavailable" \
			"$DEVCONTAINER_ON_CREATE" \
			"strict-offline" \
			"unexpected success: ${output}"
	fi

	rm -f "$online_sentinel" "$broken_sentinel" "$repair_sentinel" "$install_log"
	set +e
	output="$(
		HOME="$fixture_dir/home" \
			PATH="$fake_bin:$PATH" \
			NPM_CONFIG_PREFIX="$fixture_dir/home/npm-prefix" \
			NPM_CONFIG_CACHE="$fixture_dir/home/npm-cache" \
			LIT_LEDGER_AI_CONFIG_DIR="$config_dir" \
			FAKE_NPM_MODE=moving-tag \
			FAKE_NPM_STATE_DIR="$moving_tag_state_dir" \
			FAKE_NPM_INSTALL_LOG="$install_log" \
			FAKE_NPM_ONLINE_SENTINEL="$online_sentinel" \
			FAKE_NPM_REPAIR_SENTINEL="$repair_sentinel" \
			FAKE_NANOCODER_BROKEN_SENTINEL="$broken_sentinel" \
			FAKE_AI_CREATE_MARKER="$config_dir/.ai-clis-on-create-complete" \
			FAKE_MARKER_OBSERVED_SENTINEL="$marker_observed_sentinel" \
			bash "$DEVCONTAINER_ON_CREATE" --ai-clis-only 2>&1
	)"
	rc=$?
	set -e
	if ((rc != 0)); then
		contract_record_failure \
			"AI CLI installs must use the version resolved before a moving latest-tag race" \
			"$DEVCONTAINER_ON_CREATE" \
			"moving-latest-exit" \
			"exit=${rc}: ${output}"
	else
		if [[ -f "$install_log" ]]; then
			install_requests="$(<"$install_log")"
		fi
		for expected_spec in \
			"@anthropic-ai/claude-code@1.0.0" \
			"@openai/codex@1.0.0" \
			"opencode-ai@1.0.0" \
			"@nanocollective/nanocoder@1.0.0"; do
			if [[ "$install_requests" != *"$expected_spec"* ]]; then
				contract_record_failure \
					"AI CLI installs must request the exact version returned by npm view" \
					"$DEVCONTAINER_ON_CREATE" \
					"missing-exact-install" \
					"missing=${expected_spec}: ${install_requests}"
			fi
		done
		if [[ "$install_requests" == *"@latest"* ]]; then
			contract_record_failure \
				"AI CLI installs must not re-resolve a moving latest tag" \
				"$DEVCONTAINER_ON_CREATE" \
				"moving-latest" \
				"$install_requests"
		fi
	fi

	rm -f \
		"$config_dir/.ai-clis-on-create-complete" \
		"$online_sentinel" \
		"$broken_sentinel" \
		"$repair_sentinel" \
		"$marker_observed_sentinel" \
		"$install_log" \
		"$moving_tag_state_dir/claude" \
		"$moving_tag_state_dir/codex" \
		"$moving_tag_state_dir/opencode" \
		"$moving_tag_state_dir/nanocoder" \
		"$fake_bin/npm" \
		"$fake_bin/fake-ai-cli" \
		"$fake_bin/claude" \
		"$fake_bin/codex" \
		"$fake_bin/opencode" \
		"$fake_bin/nanocoder"
	rmdir "$fake_bin" "$config_dir" "$moving_tag_state_dir" "$fixture_dir/home/.local/bin" "$fixture_dir/home/.local" "$fixture_dir/home/npm-prefix/bin" "$fixture_dir/home/npm-prefix" "$fixture_dir/home/npm-cache" "$fixture_dir/home" "$fixture_dir" 2>/dev/null || true
}

assert_nested_managed_tree_repair_behavior() {
	local fixture_dir=""
	local helper_script=""
	local output=""
	local rc=0
	local managed_tree=""
	local owner_uid=""
	local owner_gid=""
	local outside_target=""
	local outside_owner=""
	local outside_mode=""
	local tree_index=0
	local -a managed_trees=()
	owner_uid="$(id -u)"
	owner_gid="$(id -g)"

	if [[ "$(uname -s)" != "Linux" || "$owner_uid" == "0" ]] || ! command -v sudo &>/dev/null || ! sudo -n true 2>/dev/null; then
		printf 'SKIP: nested managed-tree ownership behavior requires a non-root Linux user with passwordless sudo\n'
		return 0
	fi

	if ! contract_assign_temp_dir \
		fixture_dir \
		"devcontainer managed trees must repair nested non-owned content" \
		"$DEVCONTAINER_ON_CREATE" \
		"tempdir"; then
		return 0
	fi

	helper_script="$fixture_dir/writable-helpers.sh"
	managed_trees=(
		"$fixture_dir/npm-prefix"
		"$fixture_dir/npm-cache"
		"$fixture_dir/workspace/node_modules"
	)

	awk '
		/^ensure_writable_path\(\)/ { emit = 1 }
		/^configure_user_npm_environment\(\)/ { exit }
		emit { print }
	' "$DEVCONTAINER_ON_CREATE" >"$helper_script"

	# The fixture is extracted from the production script above.
	# shellcheck disable=SC1090
	source "$helper_script"

	for managed_tree in "${managed_trees[@]}"; do
		tree_index=$((tree_index + 1))
		mkdir -p "$managed_tree"
		if [[ ! -w "$managed_tree" ]]; then
			contract_record_failure \
				"managed-tree regression fixture must begin with a writable top directory" \
				"$managed_tree" \
				"fixture-root" \
				"top directory is not writable"
			continue
		fi
		sudo mkdir -p "$managed_tree/root-owned/nested"
		sudo touch "$managed_tree/root-owned/nested/package-entry"
		sudo chmod 0500 "$managed_tree/root-owned/nested"
		sudo chmod 0400 "$managed_tree/root-owned/nested/package-entry"
		outside_target="$fixture_dir/outside-target-${tree_index}"
		sudo touch "$outside_target"
		sudo chown root:root "$outside_target"
		sudo chmod 0400 "$outside_target"
		sudo ln -s "$outside_target" "$managed_tree/root-owned/outside-link"
		outside_owner="$(stat -c '%u:%g' "$outside_target")"
		outside_mode="$(stat -c '%a' "$outside_target")"
		if [[ -O "$managed_tree/root-owned/nested/package-entry" ]]; then
			contract_record_failure \
				"managed-tree regression fixture must contain a non-owned nested entry" \
				"$managed_tree" \
				"fixture-descendant" \
				"nested entry unexpectedly belongs to the invoking user"
		fi
		set +e
		output="$(ensure_writable_tree "$managed_tree" "managed tree regression fixture" 2>&1)"
		rc=$?
		set -e
		if ((rc != 0)); then
			contract_record_failure \
				"managed trees must repair nested non-owned content even when their top directory is writable" \
				"$managed_tree" \
				"nested-repair-exit" \
				"exit=${rc}: ${output}"
		elif managed_tree_needs_repair "$managed_tree"; then
			contract_record_failure \
				"managed-tree repair must leave every non-symlink descendant owned and writable" \
				"$managed_tree" \
				"nested-repair-result" \
				"tree still requires repair"
		elif ! touch "$managed_tree/root-owned/nested/user-write-probe"; then
			contract_record_failure \
				"managed-tree repair must permit normal non-admin writes below repaired descendants" \
				"$managed_tree" \
				"nested-write" \
				"write probe failed"
		elif [[ "$(stat -c '%u:%g' "$outside_target")" != "$outside_owner" || "$(stat -c '%a' "$outside_target")" != "$outside_mode" ]]; then
			contract_record_failure \
				"managed-tree repair must not follow symlinks into outside targets" \
				"$outside_target" \
				"symlink-target-mutated" \
				"outside symlink target ownership or mode changed"
		fi
	done

	sudo find -P "$fixture_dir" -xdev -exec chown --no-dereference "${owner_uid}:${owner_gid}" {} + 2>/dev/null || true
	sudo find -P "$fixture_dir" -xdev -type d -exec chmod u+rwx {} + 2>/dev/null || true
	sudo find -P "$fixture_dir" -xdev ! -type d ! -type l -exec chmod u+rw {} + 2>/dev/null || true
	tree_index=0
	for managed_tree in "${managed_trees[@]}"; do
		tree_index=$((tree_index + 1))
		rm -f "$managed_tree/root-owned/nested/user-write-probe" "$managed_tree/root-owned/nested/package-entry" "$managed_tree/root-owned/outside-link"
		rmdir "$managed_tree/root-owned/nested" "$managed_tree/root-owned" "$managed_tree" 2>/dev/null || true
		rm -f "$fixture_dir/outside-target-${tree_index}"
	done
	rmdir "$fixture_dir/workspace" 2>/dev/null || true
	rm -f "$helper_script"
	rmdir "$fixture_dir" 2>/dev/null || true
}

assert_managed_npm_path_safety_behavior() {
	local fixture_dir=""
	local helper_script=""
	local fake_bin=""
	local fake_sudo_log=""
	local fake_npm_log=""
	local case_home=""
	local outside_dir=""
	local outside_sentinel=""
	local workspace_dir=""
	local output_file=""
	local output=""
	local rc=0

	if [[ "$(uname -s)" != "Linux" ]]; then
		printf 'SKIP: managed npm path safety behavior requires Linux realpath semantics\n'
		return 0
	fi

	if ! contract_assign_temp_dir \
		fixture_dir \
		"devcontainer npm ownership repair paths must fail closed" \
		"$DEVCONTAINER_ON_CREATE" \
		"tempdir"; then
		return 0
	fi

	helper_script="$fixture_dir/writable-helpers.sh"
	fake_bin="$fixture_dir/bin"
	fake_sudo_log="$fixture_dir/sudo.log"
	fake_npm_log="$fixture_dir/npm.log"
	case_home="$fixture_dir/home"
	outside_dir="$fixture_dir/outside"
	outside_sentinel="$outside_dir/untouched"
	workspace_dir="$fixture_dir/workspace"
	output_file="$fixture_dir/case-output"
	mkdir -p "$fake_bin" "$case_home" "$outside_dir" "$workspace_dir"
	printf 'unchanged\n' >"$outside_sentinel"
	chmod 0444 "$outside_sentinel"

	awk '
		/^ensure_writable_path\(\)/ { emit = 1 }
		/^install_ai_clis_latest\(\)/ { exit }
		emit { print }
	' "$DEVCONTAINER_ON_CREATE" >"$helper_script"

	cat >"$fake_bin/sudo" <<'SH'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${FAKE_SUDO_LOG:?}"
exit 97
SH
	cat >"$fake_bin/npm" <<'SH'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${FAKE_NPM_LOG:?}"
exit 0
SH
	chmod +x "$fake_bin/sudo" "$fake_bin/npm"

	# The fixture is extracted from the production script above.
	# shellcheck disable=SC1090
	source "$helper_script"

	run_rejected_case() {
		local case_label="$1"
		local prefix="$2"
		local cache="$3"

		: >"$fake_sudo_log"
		: >"$fake_npm_log"
		set +e
		# The fixture environment must not leak between cases.
		# shellcheck disable=SC2030,SC2031
		(
			export HOME="$case_home"
			export PATH="$fake_bin:${PATH}"
			export FAKE_SUDO_LOG="$fake_sudo_log"
			export FAKE_NPM_LOG="$fake_npm_log"
			export NPM_CONFIG_PREFIX="$prefix"
			export NPM_CONFIG_CACHE="$cache"
			configure_user_npm_environment
		) >"$output_file" 2>&1
		rc=$?
		set -e
		output="$(<"$output_file")"

		if ((rc == 0)); then
			contract_record_failure \
				"unsafe npm managed paths must fail closed (${case_label})" \
				"$DEVCONTAINER_ON_CREATE" \
				"unsafe-path-accepted" \
				"configure_user_npm_environment unexpectedly succeeded"
		elif [[ -s "$fake_sudo_log" ]]; then
			contract_record_failure \
				"unsafe npm managed paths must be rejected before sudo repair (${case_label})" \
				"$DEVCONTAINER_ON_CREATE" \
				"sudo-invoked" \
				"$(<"$fake_sudo_log")"
		elif [[ -s "$fake_npm_log" ]]; then
			contract_record_failure \
				"unsafe npm managed paths must be rejected before npm configuration (${case_label})" \
				"$DEVCONTAINER_ON_CREATE" \
				"npm-invoked" \
				"$(<"$fake_npm_log")"
		fi
	}

	run_rejected_case "prefix is filesystem root" "/" "$case_home/.npm"
	run_rejected_case "cache is HOME" "$case_home/.local" "$case_home"

	: >"$fake_sudo_log"
	set +e
	# The fixture environment must not leak between cases.
	# shellcheck disable=SC2030,SC2031
	(
		export PATH="$fake_bin:${PATH}"
		export FAKE_SUDO_LOG="$fake_sudo_log"
		ensure_contained_writable_tree "$outside_dir/node_modules" "$workspace_dir" "outside workspace node_modules"
	) >"$output_file" 2>&1
	rc=$?
	set -e
	output="$(<"$output_file")"
	if ((rc == 0)); then
		contract_record_failure \
			"node_modules repair targets must remain contained in the canonical workspace" \
			"$outside_dir/node_modules" \
			"outside-workspace-accepted" \
			"ensure_contained_writable_tree unexpectedly succeeded"
	elif [[ -s "$fake_sudo_log" ]]; then
		contract_record_failure \
			"outside-workspace node_modules targets must be rejected before sudo repair" \
			"$outside_dir/node_modules" \
			"sudo-invoked" \
			"$(<"$fake_sudo_log")"
	elif [[ -e "$outside_dir/node_modules" ]]; then
		contract_record_failure \
			"rejected outside-workspace node_modules targets must not be created" \
			"$outside_dir/node_modules" \
			"outside-target-created" \
			"directory unexpectedly exists"
	fi

	if ln -s "$outside_dir" "$case_home/prefix-escape" 2>/dev/null; then
		run_rejected_case "prefix symlink escapes HOME" "$case_home/prefix-escape" "$case_home/.npm"
		if [[ "$(<"$outside_sentinel")" != "unchanged" || "$(stat -c '%a' "$outside_sentinel")" != "444" ]]; then
			contract_record_failure \
				"rejected npm symlink escapes must leave outside targets untouched" \
				"$outside_sentinel" \
				"outside-target-mutated" \
				"outside sentinel content or mode changed"
		fi
	else
		contract_record_failure \
			"npm path safety contract must exercise a symlink escape" \
			"$case_home/prefix-escape" \
			"fixture-symlink" \
			"could not create symlink fixture"
	fi

	if ln -s "$outside_dir" "$workspace_dir/node-modules-escape" 2>/dev/null; then
		: >"$fake_sudo_log"
		set +e
		# The fixture environment must not leak between cases.
		# shellcheck disable=SC2030,SC2031
		(
			export PATH="$fake_bin:${PATH}"
			export FAKE_SUDO_LOG="$fake_sudo_log"
			ensure_contained_writable_tree "$workspace_dir/node-modules-escape/node_modules" "$workspace_dir" "workspace symlink escape"
		) >"$output_file" 2>&1
		rc=$?
		set -e
		output="$(<"$output_file")"
		if ((rc == 0)); then
			contract_record_failure \
				"workspace node_modules symlink escapes must fail closed" \
				"$workspace_dir/node-modules-escape" \
				"workspace-symlink-accepted" \
				"ensure_contained_writable_tree unexpectedly succeeded"
		elif [[ -s "$fake_sudo_log" ]]; then
			contract_record_failure \
				"workspace node_modules symlink escapes must be rejected before sudo repair" \
				"$workspace_dir/node-modules-escape" \
				"sudo-invoked" \
				"$(<"$fake_sudo_log")"
		fi
	else
		contract_record_failure \
			"workspace path safety contract must exercise a symlink escape" \
			"$workspace_dir/node-modules-escape" \
			"fixture-symlink" \
			"could not create symlink fixture"
	fi

	chmod 0644 "$outside_sentinel"
	rm -f "$case_home/prefix-escape" "$workspace_dir/node-modules-escape" "$outside_sentinel" "$fake_sudo_log" "$fake_npm_log" "$fake_bin/sudo" "$fake_bin/npm" "$helper_script" "$output_file"
	rmdir "$fake_bin" "$case_home" "$outside_dir" "$workspace_dir" "$fixture_dir" 2>/dev/null || true
}

assert_devcontainer_runtime_configuration() {
	local file="$1"
	local description="devcontainer must preserve the non-root runtime environment"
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

const failures = [];
if (parsed?.remoteUser !== "vscode") {
  failures.push("remoteUser must equal vscode");
}
if (parsed?.updateRemoteUserUID !== true) {
  failures.push("updateRemoteUserUID must equal true");
}
if (parsed?.onCreateCommand !== "bash .devcontainer/on-create.sh") {
  failures.push("onCreateCommand has drifted");
}
if (parsed?.postCreateCommand !== "bash .devcontainer/post-create.sh") {
  failures.push("postCreateCommand has drifted");
}
if (parsed?.postStartCommand !== "bash .devcontainer/post-start.sh") {
  failures.push("postStartCommand has drifted");
}

const remoteEnv = parsed?.remoteEnv;
if (!remoteEnv || typeof remoteEnv !== "object" || Array.isArray(remoteEnv)) {
  failures.push("remoteEnv must be an object");
} else {
  const pathEntries = typeof remoteEnv.PATH === "string" ? remoteEnv.PATH.split(":") : [];
  if (!pathEntries.includes("/home/vscode/.local/bin")) {
    failures.push("remoteEnv.PATH must include /home/vscode/.local/bin");
  }
  if ("NPM_CONFIG_PREFIX" in remoteEnv) {
    failures.push(
      "remoteEnv.NPM_CONFIG_PREFIX must not be exported: it breaks node version managers and overrides the ~/.npmrc user prefix that on-create configures"
    );
  }
  if (remoteEnv.NPM_CONFIG_CACHE !== "/home/vscode/.npm") {
    failures.push("remoteEnv.NPM_CONFIG_CACHE has drifted");
  }
}

if (parsed?.waitFor !== "postCreateCommand") {
  failures.push("waitFor must equal postCreateCommand");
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
		contract_record_failure "$description" "$file" "runtime-config" "$status"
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
  "ensure_writable_tree()",
  "discover_node_modules_mount_targets()",
  "${HOME}/.cache/Microsoft",
  "${HOME}/.npm",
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

assert_volume_mounts_use_recursive_repair() {
	local on_create_file="$1"
	local devcontainer_file="$2"
	local description="every type=volume mount must be ownership-repaired recursively, not just at its mount point"
	local status rc=0

	if _contract_file_missing "$on_create_file" || _contract_file_missing "$devcontainer_file"; then
		return 0
	fi
	for candidate in "$on_create_file" "$devcontainer_file"; do
		if [[ ! -f "$candidate" ]]; then
			contract_record_failure "$description" "$candidate" "status" "missing"
			_contract_record_missing_auto "$candidate"
			return 0
		fi
	done

	set +e
	status="$(
		node --input-type=module - "$on_create_file" "$devcontainer_file" <<'NODE'
import fs from "node:fs";
import { parseJsonc } from "./scripts/lib/jsonc.mjs";

// A named volume is populated by the image build under the image's UID, and
// `updateRemoteUserUID` can renumber the container user afterwards. Repairing
// only the mount point then leaves every nested file owned by a UID that no
// longer exists — which is how the Go module and build caches started failing
// `go build` after a rebuild. The shallow helper is therefore never correct for
// a volume target.
const onCreateFile = process.argv[2];
const devcontainerFile = process.argv[3];
const onCreate = fs.readFileSync(onCreateFile, "utf8");

let parsed;
try {
  parsed = parseJsonc(fs.readFileSync(devcontainerFile, "utf8"));
} catch (error) {
  console.log(`invalid-jsonc: ${error.message}`);
  process.exit(0);
}

const mounts = Array.isArray(parsed?.mounts) ? parsed.mounts : [];
if (mounts.length === 0) {
  console.log("no-mounts");
  process.exit(0);
}

// Shell writes ${HOME}; devcontainer.json writes the literal home path.
const normalize = (value) =>
  value
    .replace("${containerWorkspaceFolder}", "$workspace_root")
    .replace(/^\/home\/vscode\b/, "${HOME}");

const volumeTargets = new Set();
for (const mount of mounts) {
  if (typeof mount !== "string") continue;
  const fields = new Map(
    mount
      .split(",")
      .map((part) => part.split("="))
      .filter((pair) => pair.length === 2)
      .map(([key, value]) => [key.trim(), value.trim()]),
  );
  if (fields.get("type") !== "volume") continue;
  const target = fields.get("target");
  if (target) volumeTargets.add(normalize(target));
}

// Only literal-path call sites are inspected; node_modules volumes are
// repaired through dynamically discovered paths, which this cannot see and
// must not flag.
const shallowLiterals = [...onCreate.matchAll(/ensure_contained_writable_path\s+"([^"]+)"/g)].map(
  (match) => match[1],
);

const violations = shallowLiterals.filter((literal) => volumeTargets.has(literal));
if (violations.length > 0) {
  console.log(`shallow-repair-on-volume: ${violations.join(",")}`);
  process.exit(0);
}

console.log("ok");
NODE
	)"
	rc=$?
	set -e

	if ((rc != 0)); then
		contract_record_failure "$description" "$on_create_file" "node-error" "exit=${rc}"
		return 0
	fi

	if [[ "$status" != "ok" ]]; then
		contract_record_failure "$description" "$on_create_file" "volume-repair-depth" "$status"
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

	file="$tmp_dir/valid-runtime-config.jsonc"
	cat >"$file" <<'EOF'
{
  // JSONC parsing is part of this semantic contract.
  "remoteUser": "vscode",
  "updateRemoteUserUID": true,
  "onCreateCommand": "bash .devcontainer/on-create.sh",
  "postCreateCommand": "bash .devcontainer/post-create.sh",
  "postStartCommand": "bash .devcontainer/post-start.sh",
  "remoteEnv": {
    "PATH": "/home/vscode/.local/bin:${containerEnv:PATH}",
    "NPM_CONFIG_CACHE": "/home/vscode/.npm",
  },
  "waitFor": "postCreateCommand",
}
EOF
	contract_init "devcontainer runtime configuration self-test valid"
	assert_devcontainer_runtime_configuration "$file"
	failures="${#CONTRACT_FAILURES[@]}"
	if [[ "$failures" -ne 0 ]]; then
		printf 'FAIL: expected valid runtime configuration to pass, got %s failures\n' "$failures" >&2
		return 1
	fi

	local mutation
	for mutation in \
		remote-user \
		update-remote-user-uid \
		on-create-command \
		post-create-command \
		post-start-command \
		path \
		npm-prefix-export \
		npm-cache \
		wait-for; do
		file="$tmp_dir/invalid-runtime-config-$mutation.json"
		node --input-type=module - "$tmp_dir/valid-runtime-config.jsonc" "$file" "$mutation" <<'NODE'
import fs from "node:fs";
import { parseJsonc } from "./scripts/lib/jsonc.mjs";

const [sourceFile, destinationFile, mutation] = process.argv.slice(2);
const parsed = parseJsonc(fs.readFileSync(sourceFile, "utf8"));

switch (mutation) {
  case "remote-user":
    parsed.remoteUser = "root";
    break;
  case "update-remote-user-uid":
    parsed.updateRemoteUserUID = false;
    break;
  case "on-create-command":
    parsed.onCreateCommand = "bash .devcontainer/wrong-on-create.sh";
    break;
  case "post-create-command":
    parsed.postCreateCommand = "bash .devcontainer/wrong-post-create.sh";
    break;
  case "post-start-command":
    parsed.postStartCommand = "bash .devcontainer/wrong-post-start.sh";
    break;
  case "path":
    parsed.remoteEnv.PATH = "${containerEnv:PATH}";
    break;
  case "npm-prefix-export":
    parsed.remoteEnv.NPM_CONFIG_PREFIX = "/home/vscode/.local";
    break;
  case "npm-cache":
    delete parsed.remoteEnv.NPM_CONFIG_CACHE;
    break;
  case "wait-for":
    parsed.waitFor = "postStartCommand";
    break;
  default:
    throw new Error(`unknown runtime configuration mutation: ${mutation}`);
}

fs.writeFileSync(destinationFile, `${JSON.stringify(parsed, null, 2)}\n`);
NODE
		contract_init "devcontainer runtime configuration self-test invalid $mutation"
		assert_devcontainer_runtime_configuration "$file"
		failures="${#CONTRACT_FAILURES[@]}"
		if [[ "$failures" -eq 0 ]]; then
			printf 'FAIL: expected isolated runtime configuration mutation %s to fail\n' "$mutation" >&2
			return 1
		fi
	done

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

ensure_writable_tree() {
  return 0
}

ensure_contained_writable_path() {
  return 0
}

ensure_contained_writable_tree() {
  return 0
}

  discover_node_modules_mount_targets() {
    return 0
  }

workspace_root="/workspaces/lit-ledger"
echo ">> Ensuring writable workspace caches and node_modules volumes..."
ensure_contained_writable_path "${HOME}/.cache/Microsoft" "$HOME" "vscode cache"
ensure_contained_writable_tree "${HOME}/.npm" "$HOME" "npm cache"
package_label="repo root"
ensure_writable_tree "${workspace_root}/node_modules" "node_modules volume (${package_label})"
  mount_target_label="repo-root/node_modules"
  ensure_writable_tree "${workspace_root}/node_modules" "node_modules mount (${mount_target_label})"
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
contract_assert_file_exists "$DEVCONTAINER_GITHUB_MCP_INSTALLER" "devcontainer GitHub MCP installer must exist"
contract_assert_file_exists "$DEVCONTAINER_ON_CREATE" "devcontainer on-create.sh must exist"
contract_assert_file_exists "$DEVCONTAINER_POST_CREATE" "devcontainer post-create.sh must exist"
contract_assert_file_exists "$DEVCONTAINER_POST_START" "devcontainer post-start.sh must exist"
contract_assert_file_exists "$DEVCONTAINER_VSCODIUM_LAUNCHER" "VSCodium devcontainer launcher must exist"

assert_pattern_in_file '^FROM mcr\.microsoft\.com/devcontainers/go:[0-9]+(\.[0-9]+){0,2}-1\.[0-9]+-bookworm$' \
	"devcontainer Dockerfile must use a published go tag shape (image-major[-minor[-patch]]-go-major.minor-bookworm)" "$DEVCONTAINER_DOCKERFILE"

assert_absent_pattern_in_file '^FROM mcr\.microsoft\.com/devcontainers/go:[0-9]+(\.[0-9]+){0,2}-1\.[0-9]+\.[0-9]+-bookworm$' \
	"devcontainer Dockerfile must not use a patch-level Go tag segment (for example 1.26.2)" "$DEVCONTAINER_DOCKERFILE"

assert_pattern_in_file '^ARG NODE_VERSION=[0-9]+\.[0-9]+\.[0-9]+$' \
	"devcontainer Dockerfile must pin an exact Node.js version" "$DEVCONTAINER_DOCKERFILE"

project_npm="$(node -p 'require("./package.json").packageManager ?? ""')"
devcontainer_npm="$(sed -n 's/^ARG NPM_VERSION=//p' "$DEVCONTAINER_DOCKERFILE")"
if [[ ! "$project_npm" =~ ^npm@[0-9]+\.[0-9]+\.[0-9]+$ || "$project_npm" != "npm@$devcontainer_npm" ]]; then
	contract_record_failure \
		"devcontainer Dockerfile must use the exact npm version declared by package.json" \
		"$DEVCONTAINER_DOCKERFILE" \
		"npm-version-mismatch" \
		"packageManager=$project_npm, NPM_VERSION=$devcontainer_npm"
fi

assert_fixed_string_in_file 'nodejs.org/dist' \
	"devcontainer Dockerfile must install Node.js from the official nodejs.org distribution" "$DEVCONTAINER_DOCKERFILE"

assert_fixed_string_in_file 'SHASUMS256.txt' \
	"devcontainer Dockerfile must verify the Node.js tarball against SHASUMS256.txt" "$DEVCONTAINER_DOCKERFILE"

assert_fixed_string_in_file 'sha256sum -c' \
	"devcontainer Dockerfile must enforce the Node.js SHA256 checksum" "$DEVCONTAINER_DOCKERFILE"

assert_fixed_string_in_file "ln -sfn \"\$node_dir/bin/node\" /usr/local/bin/node" \
	"devcontainer Dockerfile must expose node at a fixed /usr/local/bin path for every shell context" "$DEVCONTAINER_DOCKERFILE"

assert_fixed_string_in_file 'install_npm_cli_latest "@anthropic-ai/claude-code" "claude" "Claude Code CLI"' \
	"on-create must install Claude Code CLI via shared npm helper" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file 'install_npm_cli_latest "@openai/codex" "codex" "Codex CLI"' \
	"on-create must install Codex CLI from npm" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file 'install_npm_cli_latest "opencode-ai" "opencode" "OpenCode CLI"' \
	"on-create must install OpenCode CLI from npm" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file 'install_npm_cli_latest "@nanocollective/nanocoder" "nanocoder" "Nanocoder CLI"' \
	"on-create must install Nanocoder CLI from npm" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file "npm config set prefix \"\$npm_prefix\" --location=user" \
	"on-create must persist a user-owned npm global prefix" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file "canonical_strict_descendant \"\$npm_prefix_requested\" \"\$HOME\" \"npm user prefix\"" \
	"on-create must canonicalize and contain the configured npm prefix below HOME" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file "canonical_strict_descendant \"\$npm_cache_requested\" \"\$HOME\" \"npm cache\"" \
	"on-create must canonicalize and contain the configured npm cache below HOME" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file "ensure_writable_tree \"\$npm_prefix\" \"npm user prefix\" \"\$npm_prefix\"" \
	"on-create must repair nested ownership in the managed npm prefix" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file "ensure_writable_tree \"\$npm_cache\" \"npm cache\" \"\$npm_cache\"" \
	"on-create must repair nested ownership in the managed npm cache" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file "ensure_contained_writable_tree \"\${package_dir}/node_modules\" \"\$workspace_root\"" \
	"on-create must repair nested ownership in workspace node_modules trees" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file "find -P \"\$path\" -xdev" \
	"managed-tree repair discovery must not follow symlinks or cross nested filesystems" "$DEVCONTAINER_ON_CREATE"

assert_absent_pattern_in_file 'sudo[[:space:]]+(chown|chmod)[[:space:]]+-R|sudo[[:space:]]+(chown|chmod)[[:space:]].*--recursive' \
	"managed-tree ownership repair must not use unrestricted recursive chown or chmod" "$DEVCONTAINER_ON_CREATE"

assert_absent_pattern_in_file '"NPM_CONFIG_PREFIX"' \
	"devcontainer must not export NPM_CONFIG_PREFIX (breaks node version managers and overrides the ~/.npmrc user prefix)" "$DEVCONTAINER_JSON"

assert_fixed_string_in_file '"postStartCommand": "bash .devcontainer/post-start.sh"' \
	"devcontainer must refresh AI CLIs on every start" "$DEVCONTAINER_JSON"

assert_absent_pattern_in_file 'sudo[[:space:]]+npm([[:space:]]|$)' \
	"devcontainer npm commands must not require administrator privileges" "$DEVCONTAINER_ON_CREATE" "$DEVCONTAINER_POST_START"

assert_fixed_string_in_file 'on-create.sh" --ai-clis-only' \
	"post-start must reuse the focused AI CLI installer" "$DEVCONTAINER_POST_START"

assert_fixed_string_in_file '--allow-offline-fallback' \
	"post-start must allow verified installed AI CLIs when the npm registry is temporarily unavailable" "$DEVCONTAINER_POST_START"

assert_fixed_string_in_file '--fetch-timeout=10000' \
	"AI CLI registry access must use a bounded npm fetch timeout" "$DEVCONTAINER_ON_CREATE"

assert_fixed_string_in_file '--fetch-retries=1' \
	"AI CLI registry access must use bounded npm retries" "$DEVCONTAINER_ON_CREATE"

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
assert_nested_managed_tree_repair_behavior
assert_managed_npm_path_safety_behavior

assert_fixed_string_in_file 'Sign in with ChatGPT' \
	"post-create must include Codex first-run login guidance" "$DEVCONTAINER_POST_CREATE"

assert_fixed_string_in_file "workspace_root=\"\$(cd \"\$(dirname \"\${BASH_SOURCE[0]}\")/..\" && pwd)\"" \
	"post-create must resolve the exact bind-mounted workspace" "$DEVCONTAINER_POST_CREATE"

assert_fixed_string_in_file "git config --global --add safe.directory \"\$workspace_root\"" \
	"post-create must trust the exact bind-mounted workspace for Git" "$DEVCONTAINER_POST_CREATE"

assert_absent_pattern_in_file 'safe\.directory.*\*' \
	"post-create must never trust every directory globally" "$DEVCONTAINER_POST_CREATE"

assert_pattern_in_file '"onCreateCommand"[[:space:]]*:[[:space:]]*"bash \.devcontainer/on-create\.sh"' \
	"devcontainer.json must invoke .devcontainer/on-create.sh" "$DEVCONTAINER_JSON"

assert_pattern_in_file '"postCreateCommand"[[:space:]]*:[[:space:]]*"bash \.devcontainer/post-create\.sh"' \
	"devcontainer.json must invoke .devcontainer/post-create.sh" "$DEVCONTAINER_JSON"

assert_pattern_in_file '"postStartCommand"[[:space:]]*:[[:space:]]*"bash \.devcontainer/post-start\.sh"' \
	"devcontainer.json must invoke .devcontainer/post-start.sh" "$DEVCONTAINER_JSON"

assert_absent_pattern_in_file 'devcontainers/features/node' \
	"devcontainer must not install the nvm-based node feature (incompatible with the user-owned npm prefix)" "$DEVCONTAINER_JSON"
assert_devcontainer_runtime_configuration "$DEVCONTAINER_JSON"
assert_devcontainer_node_modules_volume_mount "$DEVCONTAINER_JSON" "package.json"
assert_volume_mounts_use_recursive_repair "$DEVCONTAINER_ON_CREATE" "$DEVCONTAINER_JSON"
assert_devcontainer_lock_feature_ids_match "$DEVCONTAINER_JSON" "$DEVCONTAINER_LOCK"
assert_devcontainer_lock_metadata_matches_feature_tags "$DEVCONTAINER_LOCK"

assert_pattern_in_file '^COPY install-github-mcp\.sh /tmp/install-github-mcp\.sh$' \
	"devcontainer must copy the native GitHub MCP installer into the build" "$DEVCONTAINER_DOCKERFILE"
assert_pattern_in_file '^RUN bash /tmp/install-github-mcp\.sh( |$)' \
	"devcontainer must install the native GitHub MCP server at build time" "$DEVCONTAINER_DOCKERFILE"
assert_pattern_in_file '^COPY install-uv\.sh /tmp/install-uv\.sh$' \
	"devcontainer must copy the pinned uv installer into the build" "$DEVCONTAINER_DOCKERFILE"
assert_pattern_in_file '^RUN bash /tmp/install-uv\.sh( |$)' \
	"devcontainer must install uv/uvx for the Python-based MCP servers at build time" "$DEVCONTAINER_DOCKERFILE"
assert_pattern_in_file '^COPY install-aws-cli\.sh /tmp/install-aws-cli\.sh$' \
	"devcontainer must copy the pinned AWS CLI installer into the build" "$DEVCONTAINER_DOCKERFILE"
assert_pattern_in_file '^RUN bash /tmp/install-aws-cli\.sh( |$)' \
	"devcontainer must install the AWS CLI (aws sso login) at build time" "$DEVCONTAINER_DOCKERFILE"
assert_pattern_in_file '/home/vscode/\.aws' \
	"the image must pre-create the AWS SSO state directory the persistent volume mounts over" "$DEVCONTAINER_DOCKERFILE"
assert_pattern_in_file 'lit-ledger-aws-config,target=/home/vscode/\.aws,type=volume' \
	"devcontainer must mount ~/.aws on a persistent volume so SSO tokens survive rebuilds" "$DEVCONTAINER_JSON"
assert_pattern_in_file '^readonly version=' \
	"the uv installer must pin a concrete version" "$DEVCONTAINER_UV_INSTALLER"
assert_pattern_in_file 'checksum=' \
	"the uv installer must verify a SHA256 checksum" "$DEVCONTAINER_UV_INSTALLER"
assert_pattern_in_file '^# >>> lit-ledger mcp github >>>$' \
	"Codex GitHub MCP must live in a managed marker block" ".codex/config.toml"
assert_pattern_in_file '^\[mcp_servers\.github\]$' \
	"Codex must register GitHub MCP in the project config" ".codex/config.toml"
assert_pattern_in_file '^command = "github-mcp-server"$' \
	"Codex must launch the native GitHub MCP executable" ".codex/config.toml"
assert_pattern_in_file '^args = \["stdio", "--toolsets", "default,actions"\]$' \
	"Codex must start GitHub MCP over stdio with GitHub Actions tools available" ".codex/config.toml"
assert_pattern_in_file '^env_vars = \["GITHUB_PERSONAL_ACCESS_TOKEN"\]$' \
	"Codex must pass the GitHub MCP token by environment variable name" ".codex/config.toml"
assert_absent_pattern_in_file 'Z_AI_API_KEY *= "[^"{]' \
	"generated Codex configs must carry the Z.AI key by env name only" ".codex/config.toml"

contract_assert_file_exists "$MCP_HYDRATOR" "the MCP hydrator must exist"
contract_assert_file_exists "$MCP_ENV_EXPORTER" "the MCP shell env exporter must exist"
contract_assert_file_exists "$MCP_CONFIGURE" "the MCP config generator must exist"
contract_assert_file_exists "$MCP_SERVERS" "the MCP server catalog must exist"
contract_assert_file_exists "$MCP_VERSIONS" "the MCP version pin manifest must exist"
contract_assert_file_exists "$MCP_SECRETS_CHECK" "the MCP secret-leak verifier must exist"
contract_assert_file_exists "$ENV_EXAMPLE" "the tracked env template must exist"
contract_assert_file_exists ".mcp.json" "Claude Code must get a managed project MCP config"
contract_assert_file_exists "opencode.json" "OpenCode must get a managed project MCP config"

assert_pattern_in_file '\$\{Z_AI_API_KEY\}' \
	"Claude Code must resolve the Z.AI key from the environment" ".mcp.json"
assert_pattern_in_file '\{env:Z_AI_API_KEY\}' \
	"OpenCode must resolve the Z.AI key from the environment" "opencode.json"
assert_absent_pattern_in_file '"Z_AI_API_KEY": "[^$]' \
	"the committed Claude MCP config must not embed a literal Z.AI key" ".mcp.json"
assert_absent_pattern_in_file '"Z_AI_API_KEY": "[^"{]' \
	"the committed OpenCode MCP config must not embed a literal Z.AI key" "opencode.json"
assert_pattern_in_file 'scripts/mcp-hydrate\.sh' \
	"post-start must regenerate the managed MCP configs" "$DEVCONTAINER_POST_START"
assert_pattern_in_file 'LIT_LEDGER_MCP_SKIP_CONFIGURE' \
	"the MCP hydrator must honor the skip gate" "$MCP_HYDRATOR"
assert_pattern_in_file 'GITHUB_PERSONAL_ACCESS_TOKEN=\*' \
	"the env exporter must allowlist the GitHub credential variable name" "$MCP_ENV_EXPORTER"
assert_pattern_in_file 'Z_AI_API_KEY=\*' \
	"the env exporter must allowlist the Z.AI credential variable name" "$MCP_ENV_EXPORTER"
assert_pattern_in_file 'set \+x' \
	"the secret-leak verifier must disable xtrace so values cannot leak through shell logs" "$MCP_SECRETS_CHECK"

contract_assert_file_exists "scripts/aws-login.sh" "the AWS SSO login wrapper must exist"
assert_pattern_in_file 'sso login --use-device-code' \
	"the AWS login wrapper must force the device-code flow (loopback callbacks cannot complete in a container)" "scripts/aws-login.sh"
assert_pattern_in_file 'configure sso --use-device-code' \
	"the AWS setup path must also force the device-code flow (PKCE default needs a local browser)" "scripts/aws-login.sh"
assert_pattern_in_file '"aws:setup": "bash scripts/aws-login\.sh setup"' \
	"package.json must expose npm run aws:setup (one-time profile creation)" "package.json"
assert_pattern_in_file 'env-export\.sh' \
	"the AWS login wrapper must load the allowlisted .env.local names" "scripts/aws-login.sh"
assert_pattern_in_file '"aws:login": "bash scripts/aws-login\.sh login"' \
	"package.json must expose npm run aws:login" "package.json"
assert_pattern_in_file '"aws:identity": "bash scripts/aws-login\.sh --check"' \
	"package.json must expose npm run aws:identity" "package.json"

# Offline lockstep: versions.json must pin exactly what the devcontainer
# installers hard-pin (the registry comparison lives in check-mcp-versions).
lockstep_node="
	const fs = require('node:fs');
	const versions = JSON.parse(fs.readFileSync('scripts/mcp/versions.json', 'utf8'));
	const pin = (file) => /^readonly version=(.+)$/mu.exec(fs.readFileSync(file, 'utf8'))[1].replace(/[\x22\x27]/g, '');
	const drift = [];
	if (pin('.devcontainer/install-github-mcp.sh') !== versions['github-mcp-server']) drift.push('github-mcp-server');
	if (pin('.devcontainer/install-uv.sh') !== versions['uv']) drift.push('uv');
	if (pin('.devcontainer/install-aws-cli.sh') !== versions['aws-cli']) drift.push('aws-cli');
	if (drift.length > 0) { console.error(drift.join(', ')); process.exit(1); }
"
if (cd "$SCRIPT_DIR/.." && node -e "$lockstep_node" >/dev/null 2>&1); then
	:
else
	contract_record_failure "versions.json pins must match the devcontainer installer pins (github-mcp-server, uv, aws-cli)" "scripts/mcp/versions.json" "lockstep" "run npm run check:mcp-versions"
fi

if node "$MCP_CONFIGURE" check >/dev/null 2>&1; then
	:
else
	contract_record_failure "committed MCP client configs drifted from the generator — run npm run mcp:configure" ".mcp.json" "drift" "node scripts/mcp/configure.mjs check"
fi

assert_ai_cli_restart_behavior

contract_finish
