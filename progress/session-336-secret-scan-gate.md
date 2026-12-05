# Session 336 · Secret-scan gate on pushes and the public export (O2)

Focus item O2 ([#362](https://github.com/Ambiguous-Interactive/lit-ledger/issues/362)).
A new `Secret Scan` CI job, required through `CI Success`, runs gitleaks
8.30.1 with `.gitleaks.toml` over a `git archive HEAD` export and over the
commits the event adds. Run it locally with `make scan-secrets` or
`npm run scan:secrets`.

## Baseline and result

Before this change no scanner had run on the repo. The 2026-12-04 audit
was a `git grep` pattern sweep. The tests were written first, and
`node --test scripts/scan-secrets.test.mjs` failed with
`ERR_MODULE_NOT_FOUND` at `db75c2f`.

| Scan at `db75c2f`                                        | Findings | Credentials |
| -------------------------------------------------------- | -------: | ----------: |
| Default rules, HEAD export (2052 files, 19.6 MB scanned) |       12 |           0 |
| Default rules, all refs (537 commits, 29.4 MB scanned)   |       16 |           0 |
| `.gitleaks.toml`, HEAD export                            |        0 |           0 |

Every finding was `generic-api-key`, in 6 files. Three were fixture values:
the public example Web Push auth secret, a fake LibraryThing key and the
SNS masking token. Three were false positives: a localStorage key name,
the `X-Signature-256` header name and a UUID. The history findings were
the same classes in 6 commits. Each exception in `.gitleaks.toml` names one
rule, one path and one exact value under `condition = "AND"`, with a
reason. `node scripts/scan-secrets.mjs --tree=HEAD` takes 1.8 s.

The gate: a planted fake AWS key turns the scan red (`scan-secrets.test.mjs`
builds the key at runtime, so the repo never holds the literal). Breaking
one safeguard at a time turns the suite red, except where noted:

| Mutation                                    | Result                                  |
| ------------------------------------------- | --------------------------------------- |
| Drop `--ignore-gitleaks-allow`              | Red: inline allow comment hides the key |
| `--max-decode-depth=0`                      | Red: the base64-encoded key is missed   |
| Stop refusing `.gitleaksignore`             | Red                                     |
| Skip the `git rev-list` range check         | Red: unknown base passes with 0 commits |
| Skip the minimum commit count for CI events | Red                                     |
| Accept any gitleaks exit code               | Red: a broken config reads as clean     |
| Print the secret in the report              | Red                                     |
| One allowlist uses `condition = "OR"`       | Red                                     |
| Widen an allowlist path to `store\.jsx?`    | Red: paths must be literal              |
| Widen a value to `leaked-secret-\d+`, `.*`  | Red: values must be literal             |
| Add `[[rules]]` or `disabledRules`          | Red: only the known line forms pass     |
| `--diff-merges=remerge` for `first-parent`  | Red: an octopus merge's key is missed   |
| Drop `--text`                               | Red: binary diffs are missed            |
| Log gitleaks' match text                    | Green: `--redact` already masks it      |

## Findings that shaped the gate

- **gitleaks-action needs a license key for org repos,** obtained through a
  web form ([README](https://github.com/gitleaks/gitleaks-action#environment-variables)).
  That is a manual step, so the gate runs the CLI from `tool-dispatch`.
- **gitleaks names assets `x64`/`x32`, not `amd64`/`386`.** The registry
  gains an optional `asset_arch` map, read by both dispatchers and checked
  by `cmd/check-tool-registry`.
- **`registry_map_field` read maps from the next tool.** The bash reader
  never left a tool's block, so a map that actionlint lacks (`asset_arch`)
  came from gitleaks below it. On amd64, actionlint would have asked for an
  `x64` asset, which does not exist, and workflow lint would have broken.
  yamllint already read actionlint's checksums, though nothing used them.
  The reader now stops at the block's end, and a contract test pins it.
- **The README's decode default is stale.** It says `--max-decode-depth`
  defaults to 0, but `gitleaks dir --help` in 8.30.1 says 5. The gate pins
  5 so an upstream change cannot weaken it, and adds
  `--max-archive-depth=2` for zip and tar fixtures. Neither changed the
  findings on the real tree.
- **A `.gitleaksignore` inside the scanned tree applies even with `-i`
  pointing elsewhere.** A planted fingerprint suppressed a finding. The
  scan refuses any tree that holds one.
- **An unknown base commit is a silent pass.** `gitleaks git` with
  `--log-opts=<missing sha>..HEAD` scanned 0 commits and exited 0. A
  shallow checkout would produce exactly that. The script resolves the
  range with `git rev-list --count` first, and requires at least one commit
  for CI events. The job checks out with `fetch-depth: 0` (the repo is
  48 MB).
- **gitleaks exits 1 for both leaks and errors.** The gate sets
  `--exit-code=77` and cross-checks the JSON report, so a broken config
  cannot read as clean.
- **Findings use paths relative to the working directory.** The scan runs
  from inside the export, so the anchored allowlist paths match.

## Guard

`scripts/check-ci-workflow-guards.mjs` applies one set of rules to both
blocking gates, the license gate and the secret scan:

- The gate steps run exact commands. They carry no `if` or
  `continue-on-error`, and set no `shell`, `env` or `working-directory`.
- Each job's full step list is pinned in order, and the checkout takes no
  `ref` or `repository`. The secret scan's checkout also takes
  `fetch-depth: 0` and `persist-credentials: false`.
- The checkout and setup actions take a release tag such as `v7.2.0`.
  GitHub resolves a commit SHA from any fork through the upstream name,
  so a SHA or branch ref could run a fork's code.
- Each step before a gate step uses an expected action with exactly its
  inputs, or runs an exact command. Neither it nor the checkout sets `env`,
  `shell`, `working-directory`, `if` or `continue-on-error`. Otherwise a
  setup step could write `NODE_OPTIONS` to `$GITHUB_ENV`, or setup-node's
  `mirror` could fetch another node.
- The job and the workflow set no default shell, and no `NODE_OPTIONS`,
  `NODE_PATH`, `BASH_ENV`, `ENV`, `LD_*`, `DYLD_*`, `PATH` or `HOME` env.
  Bash sources `BASH_ENV` before every `run` step, so a file with `exit 0`
  would skip the gate. Each gate also forbids its own settings: npm and Go
  for the license gate, `GITLEAKS_*` and `GIT_*` for the secret scan.
- `CI Success` must need the job.

## Adversarial review

A fresh-context reviewer probed the change. Its repros were rerun against
the fixes:

| Finding                                                                                                                                     | Disposition                                                                      |
| ------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| Commit scan missed a key added by a merge commit, under `-diff`, or in a NUL-byte file                                                      | Fixed: `--text`, merge diffs; each case is now red                               |
| Config test accepted a catch-all value regex and a `[[rules.allowlists]]` path entry                                                        | Fixed: every line must take a known form, with literal values                    |
| Guard passed `NODE_OPTIONS=--import=…process.exit(0)`, an inserted step, `ref: main`                                                        | Fixed for both gates; the guard CLI rejects all three                            |
| Tree scan skips binary-looking files, `.epub`, symlinks and default-allowlist paths                                                         | Follow-up #396, linked from O6 (#373), which verifies export                     |
| History hits in `d30c5ec`: `cmd/server/main.go:239` (`X-Signature-256`), and two `build.vcs.revision` hashes in a committed `server` binary | Not credentials; no CI range reaches `d30c5ec`, and the public repo starts fresh |

The same `NODE_OPTIONS` bypass applied to the License Check job, so the
guard rules are shared.

A full-history scan (`--commits=HEAD`, 225 commits, 6 s) finds three
hits, all in `d30c5ec`, the initial commit. One is the `main.go` line
above. `--text` adds two `sourcegraph-access-token` matches in a 14.8 MB
`server` binary committed there and removed in #20. Both are
`build.vcs.revision=<sha>`: bare hex with no `sgp_` prefix, and the repo
has no Sourcegraph dependency. The check printed only the redacted
context.

## Bot review

CodeRabbit was rate-limited ("Review limit reached") until `244e286`,
which it reviewed: six inline findings and two review-body comments. Cursor Bugbot is not
enabled for the team. The OpenAI review (partial; comments only) raised
fourteen findings across the heads:

| Finding                                                                        | Disposition                                                                                         |
| ------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------- |
| gitleaks rejects a bare `--redact`                                             | Not reproduced: the flag defaults to 100; `--redact=100` is now explicit                            |
| `Warm gitleaks` could append `NODE_OPTIONS` to `$GITHUB_ENV`                   | Fixed: steps before the gate are pinned for both gates                                              |
| `resolveGitleaks` spawns `bash`, which a Windows host may not have             | Fixed: Windows runs `tool-dispatch.ps1` with pwsh, as `install-hooks.mjs` does                      |
| A look-alike local action (`./.github/actions/setup-npm-evil`) passed          | Fixed: local action paths must match exactly                                                        |
| Job or workflow `BASH_ENV` could source a script that exits 0                  | Fixed: `BASH_ENV` and `ENV` join the forbidden runtime env for both gates                           |
| `LD_AUDIT` was missing from the runtime env rule                               | Fixed: every `LD_*` and `DYLD_*` variable is refused                                                |
| `actions/setup-node@<any ref>` passed, including a fork-network SHA            | Fixed: gate jobs take release-tag refs only                                                         |
| A push that creates the branch scanned only its tip commit                     | Fixed: a zero `before` scans all of `after`'s history                                               |
| The scan runs the scanner from the commit it scans                             | Declined: every in-repo gate trusts the commit under test, and review covers changes to the gate    |
| Files on gitleaks' default allowlist, such as `go.mod`, are skipped            | Known gap, tracked in #396 for O6 (raised twice)                                                    |
| Adding `if: false` to the scan step passes the guard                           | Not reproduced: gate steps already reject `if` and `continue-on-error`                              |
| A credential in a filename reaches the log                                     | Declined: the path is in the scanned commit and its diff                                            |
| _CodeRabbit:_ a key added by an octopus merge, then deleted, is missed         | Fixed: `--diff-merges=first-parent`; reproduced, now a test case                                    |
| _CodeRabbit:_ checkout keeps git credentials for the code it runs              | Fixed: `persist-credentials: false`, pinned by the guard                                            |
| _CodeRabbit:_ pre-gate steps and checkout may set `if` or `continue-on-error`  | Fixed for both gates                                                                                |
| _CodeRabbit:_ setup-node inputs (`mirror`, `node-version`) are unchecked       | Fixed: each action's `with` map is pinned                                                           |
| _CodeRabbit:_ `--dir` accepts a tree with unreadable files                     | Moved to #396, with the other skipped files                                                         |
| _CodeRabbit:_ gitleaks stderr reaches the log                                  | Declined: it echoes tracked config, already in the diff, and explains failures                      |
| `if: false` on the scan step, raised again on `c53e95a`                        | Not reproduced: the guard CLI rejects `if` and `continue-on-error` on the real workflow's scan step |
| A force push can leave `before` unreachable                                    | Fails closed; main's ruleset blocks force pushes (`non_fast_forward`)                               |
| _CodeRabbit (review body):_ a post-push job cannot block a force push          | Agreed; the scan fails closed rather than passing                                                   |
| _CodeRabbit (review body):_ does the `main.go` history hit also match at HEAD? | No: the HEAD export has 0 findings, and a full-history scan finds it only at `d30c5ec`              |

## CI evidence

The first throwaway commit planted a fake AWS key in
`internal/api/sns_test.go`. Run
[47451495258](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47451495258)
went red, but in `Test secret scan gate`. Two tests read the real fixture
files and broke on the extra key, so the scan step never ran. Those tests
now look only at the rules they check, and the job runs the scan first.

The second throwaway commit planted the same key on the fixed gate. In run
[47452675909](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47452675909),
`Scan for secrets` failed, and the log shows locations only:

```text
scan-secrets: Tree `HEAD` export (2056 files): 1 finding(s)
  internal/api/sns_test.go:84 aws-access-token
scan-secrets: Commits `db75c2f..55df8d9` (2 commits): 1 finding(s)
  internal/api/sns_test.go:84 aws-access-token (55df8d9)
```

That file is allowlisted for one fixture value, so the run also shows that
the exception does not cover a new key. Both throwaway commits were
force-pushed off the branch.

## Verification

```bash
node --test scripts/scan-secrets.test.mjs          # 21 pass
node --test scripts/check-ci-workflow-guards.test.mjs
GOTOOLCHAIN=go1.27.4 go test ./cmd/check-tool-registry/
bash scripts/tool-dispatch-contracts.test.sh
make scan-secrets lint-tool-registry lint-workflows
GOTOOLCHAIN=go1.27.4 npm run preflight:all-early
```

The devcontainer's Go is 1.26.11 with `GOTOOLCHAIN=local`, while `go.mod`
pins go1.27.4. Go commands and `go run` contracts need
`GOTOOLCHAIN=go1.27.4`, and `scripts/check-go-format.sh` needs that
toolchain's `gofmt` on PATH. Otherwise 1.26's gofmt flags
`internal/db/notification_delivery_audience.go`.
