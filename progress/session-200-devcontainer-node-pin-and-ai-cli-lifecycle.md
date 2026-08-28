# Session 200 — Devcontainer Node pin and AI CLI lifecycle

## Scope

Carried-forward work: make the VS Code dev container reliably provide
`node`/`npm` in every execution context, keep npm user-writable without
`sudo`, and give the AI coding CLIs a defined install/refresh lifecycle across
create, rebuild, and every later container start.

## Problem, measured

After a fresh rebuild, devcontainer shells lost Node entirely:

```text
/usr/bin/env: 'node': No such file or directory
```

Every npm-installed AI CLI (`codex`, `claude`, `opencode`, `nanocoder`) failed
with that error. Root cause chain:

1. `devcontainer.json` installed Node through `ghcr.io/devcontainers/features/node`,
   which is nvm-based.
2. The same file exported `NPM_CONFIG_PREFIX` so global npm installs would land
   in a user-owned prefix.
3. nvm documents both `NPM_CONFIG_PREFIX` and an `~/.npmrc` `prefix` as
   incompatible; it aborts initialization when either is present.
4. nvm only exposes `node` to shells that source its init script, so
   non-login interactive shells and non-interactive processes (VS Code tasks,
   spawned agents) had no `node` on `PATH` even when initialization succeeded.

Secondary defect: bind-mounted workspaces tripped Git's dubious-ownership
protection, and the previous workaround silently disabled that protection.

## Approach (red → green)

Each defect was first pinned as a failing assertion in
`scripts/devcontainer-contracts.test.sh` (which grew fake-`npm`/fake-CLI
fixtures so install, refresh, offline-fallback, and repair paths are executed,
not just grepped), then fixed.

## Changes

**Node runtime — pinned, verified, path-stable**

- `.devcontainer/Dockerfile` installs Node from the official nodejs.org tarball
  at a fixed `/usr/local/lib/nodejs` path with mandatory SHA256 verification
  against `SHASUMS256.txt`, symlinking `node`/`npm`/`npx`/`corepack` into
  `/usr/local/bin`. `ARG NODE_VERSION` is the single bump point.
- Removed the nvm-based node feature from `devcontainer.json` and
  `devcontainer-lock.json`.
- Removed the `NPM_CONFIG_PREFIX` export. The user-owned prefix
  (`/home/vscode/.local`) is configured in `~/.npmrc` by `on-create.sh`;
  `NPM_CONFIG_CACHE` and the `PATH` prefix stay in `remoteEnv`.
- Dockerfile pre-creates `~/.local`, `~/.local/bin`, `~/.npm`, and
  `~/.config/lit-ledger` owned by `vscode`, so permissions are right before
  VS Code first attaches.

**Path hardening in `on-create.sh`**

- `ensure_writable_path` no longer creates missing paths via `sudo`, and
  rejects symlinks and non-directories outright.
- New `canonical_strict_descendant` / `verify_canonical_directory` /
  `ensure_contained_writable_tree` confine every managed path to a canonical
  strict descendant of `$HOME` or the workspace root, re-verifying after
  repair so a swapped symlink cannot redirect a `chown`.
- Ownership repair is `find -P -xdev` based (no `-R` symlink following) and
  re-checks that the tree is clean afterwards instead of trusting the repair.
- `node_modules` volume discovery now requires `type=volume` and a target
  under `${containerWorkspaceFolder}/`, so an unrelated mount cannot enrol a
  path into the writable-repair set.

**AI CLI lifecycle**

- `install_npm_cli_latest` resolves `@latest` to a concrete version first,
  skips the install when the pinned version is already installed _and_ the
  binary runs, and verifies the resolved version landed afterwards.
- `on-create.sh --ai-clis-only` accepts `--verify-only` and
  `--allow-offline-fallback`.
- New `.devcontainer/post-start.sh` (wired as `postStartCommand`, with
  `waitFor: postCreateCommand`) verifies the create-time install on the first
  start, then does a bounded online refresh on later starts. When the registry
  is unreachable it keeps a _verified_ installed version; a missing or broken
  CLI stays fatal.
- Added OpenCode and Nanocoder alongside the existing Claude Code and Codex
  installs; `post-create.sh` reports all four in its banner.

**Git ownership**

- `post-create.sh` adds only the resolved workspace path to
  `safe.directory` instead of disabling dubious-ownership protection, and no
  longer swallows the `pull.rebase` failure.

## Verification

- `make test-devcontainer-contracts` → PASS (contract self-tests + contracts).
- `npm run preflight:all-early` → PASS.
- `make lint-dev-scripts` / shell-lint preflight → PASS for the touched
  `.devcontainer/*.sh` files.

## Follow-ups

- `NODE_VERSION` is pinned at 22.23.2; it needs a manual bump when the Node 22
  line moves. Worth considering for Dependabot coverage.
