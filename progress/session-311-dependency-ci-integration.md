# Session 311 · Verify the dependency and CI follow-ups together

[PR #335](https://github.com/Ambiguous-Interactive/lit-ledger/pull/335)
merged at `dced308cecc15909596183871076ea4fd324de46`. The
[required CI Success job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47012821660/job/143939541406)
reported success.

The integration worktree combines four local candidates from the same
main revision.

| Candidate                                                | Local commit |
| -------------------------------------------------------- | ------------ |
| Verify complete Expo SDK dependency results              | `d1c199c`    |
| Use native TypeScript for mobile export analysis         | `fa57ea4`    |
| Consolidate web lint peers on ESLint 10                  | `5e4156b`    |
| Check installed npm dependencies across workspaces in CI | `5ebaa59`    |

The Expo check adds the root semver dependency next to the TypeScript 6
declaration removed by the mobile export audit. The combined manifest
retains semver and the native compiler alias. The lockfile retains the
mobile and web TypeScript 6 entries and the scoped JSX-a11y override.
The root workspace guard and the Expo SDK check are present in their
respective jobs. A clean `npm ci` passed and reported zero vulnerabilities.

The installed tree uses one ESLint 10.16.0, semver 7.8.6, and native
TypeScript 7.0.2 alongside the supported workspace TypeScript 6.0.3.
The repository-root dependency guard, web lint, online Expo validation,
native mobile type check, 49 export-checker tests, 37 mobile tests, and
1,639 web tests passed. All 93 workflow and entrypoint contract tests
passed. Expo exported Android and iOS Hermes bundles, and the production
web build passed asset verification. A clean Linux ARM64 install with musl
dependency selection also passed the root and web peer guards.

## Outstanding work

The working session has published one PR. The integration worktree and its
constituent candidates remain local. Hosted CI is still required. The
family-library pilot evidence (`56e6365`) and bulk cover review
(`a6e0b2f`) remain independent local commits.

The latest published npm 12.2.3 still fails the unrestricted lockfile-only
update on Tailwind's bundled registry tarball. A plain update recreates the
invalid minimatch edge beneath Expo fingerprint. The root workspace guard
reports that edge. [Workspace refresh #334](https://github.com/Ambiguous-Interactive/lit-ledger/issues/334)

The current Dependabot heads remain red. In #203 the mobile React versions
fail Expo's SDK check, and TypeScript 7 fails the web peer check. In #236
the lockfile is missing TypeScript 7.0.2.
[#203 CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47021617332) ·
[#236 CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47020348848)

On the combined install, `npm outdated --workspaces --include-workspace-root`
reported four direct dependency gaps. The mobile React and React DOM
versions were 19.3.0 with 19.3.1 published. The mobile and web TypeScript
JavaScript APIs were 6.0.3 with 7.0.2 published. Expo's SDK matrix and the
TypeScript ESLint peer range still require these compatibility pins.

## Final verification

`make agent-workflow-checks` exited successfully on `dd891de`, including
backend lint and tests, workflow guard contracts, and shell lint contracts.
The integration worktree was clean after the run.

For the [pre-push performance issue #123](https://github.com/Ambiguous-Interactive/lit-ledger/issues/123),
the real `.githooks/pre-push` hook ran with changed-ref input and warm
caches on Linux ARM64. Each row gives the median and maximum of five
measurements with the commit compared against its parent.

| Commit                               | Median  | Maximum |
| ------------------------------------ | ------- | ------- |
| `dced308` backend and dependency CI  | 0.024 s | 0.035 s |
| `2949254` responsive loans           | 0.142 s | 0.158 s |
| `dd891de` dependency and CI followup | 0.018 s | 0.030 s |

Cross-platform performance and cold-cache timings remain unmeasured.
