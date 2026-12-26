# =============================================================================
# Lit Ledger — Dev Container Dockerfile
# =============================================================================
# WHY THIS FILE EXISTS (do not remove without understanding the issue):
#
# The base image mcr.microsoft.com/devcontainers/go:2.3.7-1.27-bookworm ships with
# the Oryx SDK manager, which registers a Yarn apt repository at:
#   /etc/apt/sources.list.d/yarn.list
#
# The Yarn repository's GPG signing key (fingerprint 62D54FD4003F6525) is no
# longer trusted by apt in Debian Bookworm. When Dev Container Features run
# `apt-get update` during installation they hit:
#
#   GPG error: https://dl.yarnpkg.com/debian stable InRelease:
#   The following signatures couldn't be verified because the public key is
#   not available: NO_PUBKEY 62D54FD4003F6525
#   E: The repository 'https://dl.yarnpkg.com/debian stable InRelease' is not
#      signed.
#
# apt-get exits with code 100, aborting the entire container build.
#
# FIX: Remove the Yarn apt source list before the features layer runs, then
# clean the apt lists cache so every subsequent `apt-get update` starts from
# a known-good state.
#
# Node.js is installed from the verified official nodejs.org tarball, with
# pinned npm and Corepack versions installed afterward. These tools do not
# depend on the Yarn apt source.
# =============================================================================

# Keep the Go version segment in major.minor form (for example 1.26):
# mcr devcontainer Go tags like 2.3.7-1.27-bookworm exist, while patch variants
# like 2-1.26.2-bookworm may not.
FROM mcr.microsoft.com/devcontainers/go:2.3.7-1.27-bookworm

# Node.js runtime at a fixed system path (replaces the nvm-based devcontainer
# feature). nvm is documented-incompatible with BOTH the NPM_CONFIG_PREFIX
# environment variable and the `prefix` setting in ~/.npmrc that on-create.sh
# configures for the user-owned npm prefix (see nvm README "Compatibility
# Issues"), and it only exposes node to shells that source it — non-login
# interactive shells and non-interactive processes (VS Code tasks, spawned
# agents) would find no node at all. A pinned /usr/local install keeps
# node/npm/npx/corepack resolvable in every execution context, independent of
# shell initialization or environment variables.
# Bump NODE_VERSION to move Node lines; the SHA256 verification is mandatory.
ARG NODE_VERSION=26.14.0
# Keep in sync with the root package.json packageManager field.
ARG NPM_VERSION=12.2.3
# Node 25 and newer ship npm and npx without Corepack.
ARG COREPACK_VERSION=0.36.0
RUN set -eu; \
	node_arch="$(dpkg --print-architecture)"; \
	case "$node_arch" in \
		amd64) node_dist_arch="x64" ;; \
		arm64) node_dist_arch="arm64" ;; \
		*) echo "unsupported architecture: $node_arch" >&2; exit 1 ;; \
	esac; \
	node_dir="/usr/local/lib/nodejs/node-v${NODE_VERSION}-linux-${node_dist_arch}"; \
	work_dir="$(mktemp -d)"; \
	tarball_name="node-v${NODE_VERSION}-linux-${node_dist_arch}.tar.gz"; \
	curl -fsSL --retry 3 -o "${work_dir}/${tarball_name}" \
		"https://nodejs.org/dist/v${NODE_VERSION}/${tarball_name}"; \
	curl -fsSL --retry 3 -o "${work_dir}/SHASUMS256.txt" \
		"https://nodejs.org/dist/v${NODE_VERSION}/SHASUMS256.txt"; \
	# sha256sum -c resolves the listed filename relative to the cwd, so the
	# verification runs inside the download directory with the canonical name.
	(cd "$work_dir" && grep " ${tarball_name}$" SHASUMS256.txt | sha256sum -c -); \
	mkdir -p /usr/local/lib/nodejs; \
	tar -xzf "${work_dir}/${tarball_name}" -C /usr/local/lib/nodejs; \
	ln -sfn "$node_dir/bin/node" /usr/local/bin/node; \
	ln -sfn "$node_dir/bin/npm" /usr/local/bin/npm; \
	ln -sfn "$node_dir/bin/npx" /usr/local/bin/npx; \
	PATH="$node_dir/bin:$PATH" npm install --global --prefix "$node_dir" --no-audit --no-fund "npm@${NPM_VERSION}" "corepack@${COREPACK_VERSION}"; \
	test "$(npm --version)" = "$NPM_VERSION"; \
	ln -sfn "$node_dir/bin/corepack" /usr/local/bin/corepack; \
	rm -f "${work_dir}/${tarball_name}" "${work_dir}/SHASUMS256.txt"; \
	rmdir "$work_dir"; \
	node --version && npm --version && corepack --version

COPY install-github-mcp.sh /tmp/install-github-mcp.sh
RUN bash /tmp/install-github-mcp.sh && rm -f /tmp/install-github-mcp.sh

# uv/uvx run the Python-based MCP servers (mcp-server-git, awslabs.*); the
# pinned checksummed installer mirrors install-github-mcp.sh.
COPY install-uv.sh /tmp/install-uv.sh
RUN bash /tmp/install-uv.sh && rm -f /tmp/install-uv.sh

# The AWS CLI v2 provides `aws sso login` (the device-code login prompt for the
# temporary SSO credentials the aws_iac/aws_pricing MCP servers consume); the
# pinned checksummed installer mirrors install-github-mcp.sh.
COPY install-aws-cli.sh /tmp/install-aws-cli.sh
RUN bash /tmp/install-aws-cli.sh && rm -f /tmp/install-aws-cli.sh

# Keep user-installed npm CLIs and their configuration outside root-owned
# system prefixes. Lifecycle scripts reinforce these permissions after named
# volumes are mounted, but the base directories must also be correct before
# VS Code attaches for the first time. /home/vscode/.aws backs the persistent
# AWS SSO volume: `aws configure sso` profile definitions and the SSO token
# cache live here and must survive container rebuilds (0700 — credentials).
RUN install -d -m 0755 -o vscode -g vscode \
    /home/vscode/.local \
    /home/vscode/.local/bin \
    /home/vscode/.npm \
    && install -d -m 0700 -o vscode -g vscode \
    /home/vscode/.config/lit-ledger \
    /home/vscode/.aws

# Remove the broken Yarn apt repository that ships inside the base image via
# the Oryx SDK manager.  The missing GPG key causes every downstream
# `apt-get update` to fail with exit code 100.
# Also clear the stale apt cache so subsequent `apt-get update` calls fetch
# fresh, clean indices without any residual Yarn repository state.
RUN rm -f /etc/apt/sources.list.d/yarn.list \
    && rm -rf /var/lib/apt/lists/*
