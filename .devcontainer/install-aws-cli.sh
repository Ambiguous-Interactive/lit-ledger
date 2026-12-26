#!/usr/bin/env bash
set -euo pipefail

readonly version=2.44.8
case "$(dpkg --print-architecture)" in
	amd64)
		architecture=x86_64
		checksum=26bcf80dd4a42ea441b4d0e6a993bc517814e4aa2af56d9b943996148cbeae32
		;;
	arm64)
		architecture=aarch64
		checksum=6310548fa94e90bfa2a789495d841076a5997ae484ede67dca89c7e649a8e348
		;;
	*)
		echo 'AWS CLI v2 requires an amd64 or arm64 devcontainer.' >&2
		exit 1
		;;
esac

install_dir="${1:-/usr/local/aws-cli}"
bin_dir="${2:-/usr/local/bin}"
work_dir="$(mktemp -d)"
archive="$work_dir/awscli-exe-linux-$architecture-$version.zip"
trap 'rm -rf "$work_dir"' EXIT

curl -fsSL --retry 3 --connect-timeout 10 --max-time 300 -o "$archive" \
	"https://awscli.amazonaws.com/awscli-exe-linux-$architecture-$version.zip"
printf '%s  %s\n' "$checksum" "$archive" | sha256sum --check
unzip -o -q "$archive" -d "$work_dir"
if [ -x "$bin_dir/aws" ]; then
	"$work_dir/aws/install" --install-dir "$install_dir" --bin-dir "$bin_dir" --update
else
	"$work_dir/aws/install" --install-dir "$install_dir" --bin-dir "$bin_dir"
fi
"$bin_dir/aws" --version
