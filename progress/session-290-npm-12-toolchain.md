# Session 290 · npm 12 toolchain

The checkout matched GitHub's `main` at `61c01bfb6831` and passed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46804341256/job/143202363199).
This session picked up the npm 12 qualification in
[#317](https://github.com/Ambiguous-Interactive/lit-ledger/issues/317).

The npm registry reports 12.2.3 as the latest stable release. Its Node.js
engine range includes Node 26. The version declared in the workspace
manifest now drives npm installs in CI and the release image build. The
devcontainer's build argument matches that version and is checked against
the manifest.

## Development container

On Linux ARM64 and Node 26.14.0, run the launcher bootstrap with npm
12.2.3 and a fresh user npm prefix, cache, and configuration.

```bash
bash .devcontainer/on-create.sh --ai-clis-only
```

On main, npm blocked the Claude Code and OpenCode postinstall scripts.
The launcher checks failed for those two packages and the command returned
exit code `1`. With approval scoped to the two affected npm install commands,
the same scenario returned exit code `0`. Claude Code 2.1.334, Codex 0.173.0,
OpenCode 1.19.6, and Nanocoder 1.32.0 all reported their versions. The scoped
approvals preserve npm 12's default behavior for other package installs.
[npm install script configuration](https://docs.npmjs.com/cli/v12/commands/npm-install#allow-scripts)

Bash 4.3 raises an unbound-variable error for an empty argument array
under nounset mode. The install argument array now contains the common
npm flags before either scoped approval is considered.

## Hosted qualification

Both Windows x64 web test shards initially failed with npm's
`EUNKNOWNCONFIG` error for `--shard`. The default PowerShell invocation
consumed the npm argument separator. The sharded step now uses Bash, and
the workflow guard checks its shell. Both Windows shards passed with npm
12.2.3. Vitest reported 803 and 833 tests respectively.
[Initial Windows test](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46806807979/job/143206770571) ·
[Shard 1](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46807513132/job/143209275590) ·
[Shard 2](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46807513132/job/143209275559)

The [native qualification run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46806752515)
passed on all five jobs. Both Windows architectures reported
`Workspace recovery passed (full repository: True)` after the initial
install, deliberately broken junction, reinstall, and Vite probe. On
macOS the clean install preserved the lockfile and the shared and web
builds and mobile type check passed. The Linux x64 Alpine release image
built successfully. The Linux x64 devcontainer image and CLI bootstrap
also passed with the [final Bash fix](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46807420256).
