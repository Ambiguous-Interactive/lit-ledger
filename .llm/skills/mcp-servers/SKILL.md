---
name: "mcp-servers"
description: "Managed MCP servers for this repo — what is hydrated where, the env vars they need, and the secret rules that keep .env.local values out of the tree"
metadata:
  trigger: "mcp, model context protocol, playwright, zai, vision, aws, uvx, .mcp.json, opencode.json, env_vars, mcp:configure, mcp servers"
  category: "feature"
---

# Skill: Managed MCP Servers

**Trigger**: wiring, debugging, or extending the agent MCP servers this
repository hydrates into Codex, Claude Code, and OpenCode.

---

## What exists

Container start (`post-start.sh` → `scripts/mcp-hydrate.sh`) regenerates three
managed configs from the catalog in `scripts/mcp/servers.mjs`:

| File | Harness | Credential form |
| --- | --- | --- |
| `.codex/config.toml` | Codex | `env_vars = ["NAME"]` passthrough |
| `.mcp.json` | Claude Code | `${VAR}` / `${VAR:-default}` expansion |
| `opencode.json` | OpenCode | `{env:VAR}` substitution |

Servers: `github` (native binary, contract-pinned), `git` (`uvx
mcp-server-git`), `playwright` (`@playwright/mcp`, headless chromium),
`zai_vision` (`@z_ai/mcp-server`), `aws_docs`, `aws_pricing`, `aws_iac`
(`uvx awslabs.*`). Version pins live in `scripts/mcp/versions.json` and must
stay in lockstep with the devcontainer installers (`github-mcp-server`,
`uv`).

## Commands

```bash
npm run mcp:configure   # regenerate managed configs + install the shell env hook
npm run mcp:list        # print servers the current selection would configure
npm run mcp:probe       # offline availability + credential-presence check
npm run check:mcp-config    # exit 1 when committed configs drifted
npm run check:mcp-secrets   # check parsed .env.local values (>=12 chars) against tracked text files
npm run check:mcp-versions  # registry freshness + installer lockstep (network)
npm run aws:setup       # one-time: create the SSO profile (device-code flow)
npm run aws:login       # AWS SSO device-code login + identity verification
npm run aws:identity    # verify the cached AWS identity without logging in
```

## Environment

Values live only in the gitignored `.env.local`; `.env.example` documents
every name. The managed `~/.bashrc` hook (installed by `mcp-hydrate.sh`)
exports the allowlisted names into interactive shells, so harness-launched
servers resolve their references. In a fresh shell nothing is exported until
the hook runs — source it manually if needed:

```bash
source scripts/mcp/env-export.sh && lit_ledger_mcp_load_env
```

- `GITHUB_PERSONAL_ACCESS_TOKEN` — github server (and gh/git fallback).
- `Z_AI_API_KEY` (+ `Z_AI_MODE`, this repo sets `ZAI`) — zai_vision.
- **AWS SSO** — `aws_docs` needs nothing; `aws_pricing`/`aws_iac` consume the
  temporary identity from `npm run aws:login` (forced device-code prompt;
  `~/.aws` is a persistent volume, so the token survives rebuilds). One-time
  `npm run aws:setup`, then set `AWS_PROFILE` (required — a profile linked to
  the sso session names the account/role the MCP servers resolve);
  `AWS_SSO_SESSION` is an optional login selector. Static keys are the
  discouraged fallback.
- Selectors (no secrets): `GITHUB_MCP_SERVERS`, `DEV_MCP_SERVERS`,
  `ZAI_MCP_SERVERS`, `AWS_MCP_SERVERS` — comma subsets, `all` (default), or
  `none`. The hydrator and `npm run mcp:configure` honor them (opting out
  edits the tracked configs — a deliberate, visible change); `check:mcp-config`
  always compares the committed files against the selector-free default, so
  the gate measures drift from the canonical catalog, not from local choices.

## Rules

1. Never add a secret value to a generated config, a test fixture, or this
   repo — credentials travel by env-var NAME in every dialect.
2. Never read `.env.local` with cat/grep/echo in a session; verify with
   `npm run check:mcp-secrets`, which checks parsed values of at least 12
   characters against tracked text files and prints names and paths only.
3. Adding a server: extend `scripts/mcp/servers.mjs` (id, dialect entries,
   envNames), pin its package in `scripts/mcp/versions.json`, run
   `npm run mcp:configure`, and add coverage to
   `scripts/mcp/configure.test.mjs` plus the
   `scripts/devcontainer-contracts.test.sh` assertions if it changes wiring.
4. Bumping a pin: update `scripts/mcp/versions.json` AND the matching
   installer (`install-github-mcp.sh` / `install-uv.sh`) in the same change —
   the lockstep is contract-enforced offline; `check:mcp-versions` adds the
   registry comparison.
5. A server that left the catalog disappears from the managed blocks on the
   next `mcp:configure`; no manual cleanup.

## Related Skills

- [github-access-order](../github-access-order/SKILL.md) — the gh token lives
  in the same `.env.local`; the MCP github server does not replace the tier
  order for PR/issue work.
- [dev-launcher-contracts](../dev-launcher-contracts/SKILL.md) — the
  reliability-sensitive path rules that apply to these scripts.
