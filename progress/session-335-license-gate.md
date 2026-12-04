# Session 335 · License gate for shipped artifacts (O1)

Focus item O1 ([#361](https://github.com/Ambiguous-Interactive/lit-ledger/issues/361)).
A new `License Check` CI job, required through `CI Success`, fails when a
shipped artifact depends on a package whose license
`scripts/license-policy.json` does not allow. Run it locally with
`make check-licenses` or `npm run check:licenses`.

## Baseline and result

Before this change no gate existed at `6a843c4`. The tests were written
first, and `node --test scripts/check-licenses.test.mjs` failed with
`ERR_MODULE_NOT_FOUND`. After the change the suite passes, and its GPL-3.0
fixture makes the CLI exit 1. The real tree is green:

| Artifact                               | Third-party packages | Outside the allowlist | Excepted | Unexplained |
| -------------------------------------- | -------------------: | --------------------: | -------: | ----------: |
| Go: `./cmd/server`, `./cmd/supervisor` |                   66 |                     0 |        0 |           0 |
| npm: `web`                             |                   77 |                     0 |        0 |           0 |
| npm: `@lit-ledger/api-client`          |                    0 |                     0 |        0 |           0 |
| npm: `@lit-ledger/domain`              |                    0 |                     0 |        0 |           0 |
| npm: `@lit-ledger/mobile`              |                  521 |                     1 |        1 |           0 |

The full report is attached:
[session-335-license-report.md](./session-335-license-report.md). It was
generated with the pinned npm on PATH:

```bash
node scripts/check-licenses.mjs --report=progress/session-335-license-report.md
```

Perturbing the real inventory makes the gate exit 1 every time:

| Change                                       | Result                                     |
| -------------------------------------------- | ------------------------------------------ |
| Drop the caniuse-lite exception              | 1 violation: `caniuse-lite` (CC-BY-4.0)    |
| Drop MPL-2.0 from the allowlist              | 12 violations: the `lightningcss` packages |
| Add an exception that matches nothing        | 1 stale exception                          |
| Inject a GPL-3.0 module into the Go artifact | 1 violation: the injected module           |

## Findings that shaped the gate

- **go-licenses has no release binaries.** The latest release is v2.0.1
  (2025-09-08), and its GitHub releases carry no assets. The
  `tool-dispatch` registry handles only GitHub binaries and Python modules.
  So the gate installs go-licenses with `go install` at commit `3e084b0`,
  as CI already does for govulncheck. The binary is cached under
  `.cache/tools/go-licenses/<commit>/`.
- **The Go graph changes with GOOS.** Darwin and Windows add `go-isatty`
  and `go-strftime`, and Windows also adds `go-winio`. The gate reports all
  six goreleaser targets. Two tests keep the target and package lists in
  step with `.goreleaser.yml`, the Dockerfiles and
  `scripts/build-ci-artifact.sh`.
- **go-licenses finds the standard library through GOROOT.** Run outside
  `go run`, it printed "does not have module info" for every stdlib import
  and exited 1. The devcontainer also sets `GOTOOLCHAIN=local` with Go
  1.26.11, which cannot build this module. The script now pins GOTOOLCHAIN
  to the `toolchain` line in go.mod, as `scripts/run-govulncheck.sh` does.
  It passes that toolchain's GOROOT and puts its `bin` first on PATH.
- **`npm sbom --omit dev` under-reports in a monorepo.** For `web` it left
  out `react` and `react-dom`, which are direct dependencies. Its
  `:not(.dev)` selector drops a package that has an incoming dev edge
  anywhere in the tree (npm 12.2.3, `lib/commands/sbom.js`). `npm ls
--omit=dev` filters by edge type instead. Its closures matched a resolver
  written independently against `package-lock.json` for every workspace
  (79, 2, 1 and 524 nodes, including first-party links).
- **The pinned npm matters.** npm 10.9.8 rejects the lockfile
  (`ELSPROBLEMS: invalid: minimatch@11.0.10` under `@expo/fingerprint`).
  npm 12.2.3, the version in `packageManager`, accepts it. The gate fails
  closed and names the pinned version.

## Policy decisions

- The allowlist is the one in #361. MPL-2.0 is allowed only for unmodified
  files, and the repo carries no patches.
- One exception: `caniuse-lite` (CC-BY-4.0), which is browser data that
  browserslist reads at build time
  (`expo -> @expo/metro-config -> browserslist`).
- Calibre (GPL-3.0) and the Alpine base image are aggregation, recorded in
  the policy rather than as exceptions. The server reaches Calibre through
  the `calibredb` command and HTTP, which the
  [GPL FAQ](https://www.gnu.org/licenses/gpl-faq.html#MereAggregation)
  treats as separate programs.
- First-party code is skipped: the Go main module's root library, and npm
  workspace links. go-licenses `--ignore` was not used. It matches by
  string prefix (`strings.HasPrefix` in `licenses/library.go`), so it would
  also hide a sibling module such as `lit-ledger-extras`, or code inside
  the module that carries its own license file. The relicense (O3) and
  module rename (O4) need no policy change.
- An exception needs a reason of at least 20 characters. An exception that
  matches nothing fails the gate. The validator rejects copyleft ids in
  the allowlist, except MPL-2.0 with its written condition.

## Review

An independent review, including an adversarial pass, found seven gaps.
Each fix has a regression test, and its repro was rerun against the
change:

| Finding                                                                                                                 | Fix                                                                                                                                                                                                         |
| ----------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A `file:` dependency without a version was dropped with its subtree                                                     | A node with a version, path or resolved URL counts as installed, and the walk always recurses                                                                                                               |
| `npm_config_depth=0` cut mobile from 521 to 9 packages and stayed green; `npm_config_link=true` emptied every workspace | Pass `--depth=Infinity --link=false --global=false`, which outrank npmrc and env. Collection also fails if a package's required dependencies never appear. Hostile settings now give an identical inventory |
| tailwindcss CSS ships in `web/dist`, but tailwindcss was a devDependency                                                | Moved to `dependencies`. The lockfile change is one `dev` flag. `web` is 77 packages                                                                                                                        |
| The workflow guard allowed `shell`, `env` or `working-directory` on the gate step                                       | Rejected, along with job-level `npm_config_*`, `GO*` and `CGO_*` env                                                                                                                                        |
| go-licenses `--ignore` matches by prefix                                                                                | Not used. Only the library named exactly like the main module is first-party                                                                                                                                |
| The copyleft check missed EPL, CDDL, GFDL, MS-RL, CECILL, CPL, ODbL and others                                          | Longer list. MPL-2.0 is the only conditional entry, and it needs a written condition                                                                                                                        |
| A package with no license could never be excepted                                                                       | It reports `NOASSERTION`, which an exception can name. Exceptions now cover one artifact, not a whole ecosystem                                                                                             |

Two more hardening changes came out of the review. npm first-party
detection now also requires the workspace's own path, so a bundled package
named `@lit-ledger/domain` is checked. And every Go target must report at
least one library.

An adversarial recheck reran every original repro, and all seven fixes held. The
recheck found one more bypass: a job- or workflow-level `defaults.run.shell` such as
`true {0}` would make every run step exit 0. The guard now rejects
`defaults.run.shell` and `working-directory` at both levels, and also
`npm_config_*`, `GO*` and `CGO_*` workflow env. The recheck also added ten
reciprocal licenses to the copyleft list (NPOSL, NPL, SPL, SimPL,
CERN-OHL-S/W, OSET-PL, eCos, LiLiQ-R, UCL, OCLC). Go's "Unknown" now maps
to `NOASSERTION`, and `NOASSERTION` can't be allowlisted.

The PR review bot raised two more findings. An npm alias such as
`"caniuse-lite": "npm:other@1"` was keyed by its alias, so it could reuse
the caniuse-lite exception. The gate now uses the name of the package
installed (npm 12 prints it as `name`), and the report shows the alias. A
job-level `if` on `license-check` was already rejected for every job that
`CI Success` needs; a regression test now pins it.

Out of scope: the mobile app's native iOS and Android dependencies
(CocoaPods, Gradle) are not covered, and npm license fields are
self-declared. Follow-up:
[#393](https://github.com/Ambiguous-Interactive/lit-ledger/issues/393).

## Gates run

- `node --test scripts/check-licenses.test.mjs`
- `node --test scripts/check-ci-workflow-guards.test.mjs` and
  `node scripts/check-ci-workflow-guards.mjs`
- `GOTOOLCHAIN=go1.27.4 npm run preflight:all-early`. With the devcontainer
  default `GOTOOLCHAIN=local`, the workflow contracts fail before any
  check runs, because `go run ./cmd/generate-postgres-contract-step` needs
  Go 1.27. CI installs Go 1.27.4.
- `make lint-workflows test-mirror-contracts lint-skill-sizes
lint-plan-leanness` and the ESM entrypoint contracts
