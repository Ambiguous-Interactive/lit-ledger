# Session 284 · GitHub checks from the devcontainer

[CI Success on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46725514795)
passed at `84321bac81d5695a81638359a9bba29399dfca95`. The reading history
work already merged in [PR #238](https://github.com/Ambiguous-Interactive/lit-ledger/pull/238).
There were no open draft PRs. The GitHub connector confirmed the remote
state. HTTPS with the existing workspace GitHub credential let Git fetch
main after the SSH remote failed host-key verification.

The unfinished devcontainer setup failed its contract because the Codex
configuration launched a workspace shell wrapper. The revised configuration
starts the native server directly using Codex's documented stdio transport and
environment forwarding. The original work remains in the local stash.
[Codex MCP configuration](https://learn.chatgpt.com/docs/extend/mcp?surface=cli)
and the [GitHub MCP v2.1.0 authentication guide](https://github.com/github/github-mcp-server/blob/v2.1.0/docs/oauth-login.md)
describe the environment variable and the upstream interactive login fallback.

In the devcontainer, install with `bash .devcontainer/install-github-mcp.sh <directory>`
and check registration with `codex mcp get github`. The arm64 install passed
the pinned checksum and reported v2.1.0. The amd64 release archive passed its
pinned checksum and contained the expected executable. The installed arm64
binary initialized over stdio, exposed both pull request and Actions tools,
and returned an open pull request from the private Lit Ledger repository using
an environment-supplied credential. The shell contract also verifies that a
Codex-only config edit triggers the devcontainer checks. The config-only
dispatch scenario failed before the matcher included the config path.

The grouped dependency PRs [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) still
fail `CI Success`. Current root and web lint manifests still use TypeScript
6.0.3 and the web build has the TypeScript 7.0.2 native alias.
[Issue #305](https://github.com/Ambiguous-Interactive/lit-ledger/issues/305)
tracks the targeted Windows development-tooling dependency update.
