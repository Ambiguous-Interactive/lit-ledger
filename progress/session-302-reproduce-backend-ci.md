# Session 302 · Reproduce backend CI locally

[PR #331](https://github.com/Ambiguous-Interactive/lit-ledger/pull/331) had
merged. The GitHub connector confirmed main at `3f998e080e00d` and a
[successful CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46945596978/job/143697470801).
The signed commit and tree hashes matched the connector's Git data, which
allowed the local work branch to start from the exact main revision after
the configured SSH remote failed host verification.

The open Dependabot updates for [#203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46842006156)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46841892909)
still had failed CI runs. The current workspace already builds with the
native TypeScript 7 compiler, while lint and source tooling use the
TypeScript 6 JavaScript API.

## Backend tests and coverage

The two jobs previously carried their Go invocation, package selection,
and diagnostics in separate inline Bash blocks. Both now call the same
repository script. Run it from the checkout root with Bash and the Go
toolchain from `go.mod`. Shard mode also requires `jq`.

```bash
bash scripts/run-backend-ci-tests.sh shard 1/2
bash scripts/run-backend-ci-tests.sh shard 2/2
bash scripts/run-backend-ci-tests.sh coverage /tmp/lit-ledger-coverage.out
bash scripts/check-coverage.sh /tmp/lit-ledger-coverage.out
```

Use shard `1/1` to run the Linux and macOS CI package selection. The
Windows matrix uses shards `1/2` and `2/2` and declares `shell: bash` to
run through Git for Windows Bash.
[GitHub Actions shell reference](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idstepsshell)

A fixture compared the old workflow blocks and the script with the same
package inventory and Go output. In both modes, the Go arguments, stdout,
stderr, and result matched for success and for a Go process exiting with
status 17. The script uses a temporary event file for shard output and
cleans it up on exit.
With a malformed event after valid test output, the original step returned
the renderer's exit status 4. The script reported the same parse error and
returned the Go process's status 17.

On Linux ARM64 with Go 1.27.4, coverage mode tested all 46 backend package
paths. The coverage gate passed with 76.7% statement coverage and 87.4%
function coverage. Shard `1/2` ran `internal/services` and emitted the
expected package-level success and timing record.

The 73 workflow guard tests passed. They check which Go command each mode
runs and reject skipped or ignored backend test and coverage steps. The
preflight fixtures also passed with changes confined to either backend
helper.

This work contributes to [#126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126).
It preserves the existing jobs and their coverage and race cadence.
[Issue #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)
tracks the five-minute CI gate budget.
