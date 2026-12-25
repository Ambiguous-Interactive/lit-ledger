#!/usr/bin/env bash
set -euo pipefail

readonly version=0.14.0
case "$(dpkg --print-architecture)" in
	amd64)
		architecture=x86_64
		checksum=5ef099434875a9c9178db4c6d058b829f9b0619aaf9258ee38dec848acc216b9
		;;
	arm64)
		architecture=aarch64
		checksum=8c02faed8eca1fba99194a9ee56c4795ff78d894bb28559cc2898257d7a88fef
		;;
	*)
		echo 'uv requires an amd64 or arm64 devcontainer.' >&2
		exit 1
		;;
esac

install_dir="${1:-/usr/local/bin}"
work_dir="$(mktemp -d)"
archive="$work_dir/uv-$architecture-unknown-linux-gnu.tar.gz"
trap 'rm -rf "$work_dir"' EXIT

curl -fsSL --retry 3 --connect-timeout 10 --max-time 120 -o "$archive" \
	"https://github.com/astral-sh/uv/releases/download/${version}/uv-${architecture}-unknown-linux-gnu.tar.gz"
printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check
tar -xzf "$archive" -C "$work_dir"
install -D -m 0755 "$work_dir/uv-$architecture-unknown-linux-gnu/uv" "$install_dir/uv"
install -D -m 0755 "$work_dir/uv-$architecture-unknown-linux-gnu/uvx" "$install_dir/uvx"
"$install_dir/uv" --version
"$install_dir/uvx" --version
