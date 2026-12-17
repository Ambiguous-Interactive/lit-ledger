#!/usr/bin/env bash
set -euo pipefail

readonly version=2.3.0
case "$(dpkg --print-architecture)" in
	amd64)
		architecture=x86_64
		checksum=c420926e6a59bf29b18eb80c36f0f48fafb733c3c008bb1d487c294f4d3c6fd7
		;;
	arm64)
		architecture=arm64
		checksum=6f79d97406ab6ac5a19f418f25ad5eca2a739f8d651d3b59595cbb90c0b8b648
		;;
	*)
		echo 'GitHub MCP Server requires an amd64 or arm64 devcontainer.' >&2
		exit 1
		;;
esac

install_dir="${1:-/usr/local/bin}"
work_dir="$(mktemp -d)"
archive="$work_dir/github-mcp-server.tar.gz"
trap 'rm -f "$archive" "$work_dir/github-mcp-server"; rmdir "$work_dir"' EXIT

curl -fsSL --retry 3 --connect-timeout 10 --max-time 90 -o "$archive" \
	"https://github.com/github/github-mcp-server/releases/download/v${version}/github-mcp-server_Linux_${architecture}.tar.gz"
printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check
tar -xzf "$archive" -C "$work_dir" github-mcp-server
install -D -m 0755 "$work_dir/github-mcp-server" "$install_dir/github-mcp-server"
"$install_dir/github-mcp-server" --version
