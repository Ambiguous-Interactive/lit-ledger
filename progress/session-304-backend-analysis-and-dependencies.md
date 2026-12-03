# Session 304 · Reproduce backend analysis and refresh dependencies

The GitHub connector confirmed that the checkout matched main at
`a851f804fd9d`. Its [CI Success check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47005316212/job/143911549978)
and ruleset drift run both succeeded. The configured SSH transport failed
host verification, and the GitHub CLI had no authenticated session.

## Backend analysis from a checkout

Before the change, an exact reproduction of the analyzer jobs required
copying their shell steps out of the workflow. The repository command now
uses the CI package inventory for each analyzer. Run it from the checkout
root with the Go toolchain from `go.mod` and the analyzer on your PATH.

```bash
make lint-backend
bash scripts/run-backend-ci-check.sh staticcheck .cache/staticcheck/staticcheck-report.txt
```

A fixture ran the original workflow commands and their replacements
against the same index and analyzer shims. All three commands selected the
same 46 canonical package paths and passed the same analyzer flags. Each
preserved analyzer exit 17. Staticcheck produced byte-identical report
and summary content. The focused test first failed because the checkout
command was missing. It passed after extraction and covers a missing
report directory, quiet analyzer exits, reportless execution, complete
diagnostics with an 80-line summary, and an analyzer failure combined
with a report write failure. Real backend lint
passed with all 46 package paths. The backend coverage gate reported
76.7% statement coverage and 87.4% function coverage.
The full `go test -race -timeout=50m -count=1 -tags fts5 ./...` suite passed.

All three GitHub jobs call the repository command. Staticcheck still
uploads its report, and the workflow guard checks that each analyzer step
can fail its job. The Makefile contract checks the shared entry points
and rejects recipes that ignore errors. This contributes to
[#126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126).

## Dependency updates

The Go proxy reported updates for three requirements in `go.mod`.
Updated `github.com/google/pprof` and both `google.golang.org/genproto/googleapis`
modules, then ran `go mod tidy`. The remaining upgrade candidates in
`go list -m -u all` have no packages in the Linux FTS5 build and test graph.

The web source-contract tests use Rolldown 1.4.0. Vite 8.4.1 still declares
`~1.3.4`. The first dual-version lockfile passed the tests and build, then failed
the peer check because npm resolved the older musl binding from the root on
ARM64 glibc. The regenerated lockfile hoists 1.4.0 and nests Vite's 1.3.4
and its bindings. Clean Linux ARM64 installs passed the peer checks with both
glibc and musl dependency selection.
The final clean install also passed web lint, all 1,639 web tests and
37 mobile tests, the production web build and asset verification, and the
mobile type check. Expo exported Android and iOS Hermes bundles.
Chromium passed 47 regular tests and all three weekly persistence journeys
against an isolated FTS5 SQLite server. npm audit reported zero
vulnerabilities and govulncheck reported zero called vulnerabilities.

[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46842006156)
failed on mobile unused exports and frontend checks, and
[#236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46841892909)
reported a missing TypeScript 7.0.2 lockfile entry during `npm ci`.
The native workspace compiler is already on 7.0.2. Keep the TypeScript
6.0.3 API where the current tooling depends on it. The latest
typescript-eslint parser still declares TypeScript `>=4.8.4 <6.1.0`.
[TypeScript #124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124) ·
[TypeScript 7 release notes](https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/)

The latest Expo SDK, 58.1.1, still pairs React and React DOM 19.3.0.
The clean install passed Expo's compatibility check.
[Expo #318](https://github.com/Ambiguous-Interactive/lit-ledger/issues/318) ·
[Expo version validation](https://docs.expo.dev/more/expo-cli/#version-validation)

An unrestricted npm lockfile refresh encountered the same existing peer
resolution error on main and on the candidate. The latest
`eslint-plugin-jsx-a11y` declares peer support through ESLint 9, while
the web workspace uses ESLint 10. The checked-in install resolves both.
[#334](https://github.com/Ambiguous-Interactive/lit-ledger/issues/334) tracks
restoring the whole-workspace update.
Using `npm outdated --all` to identify eligible package names and passing
them explicitly to `npm update --package-lock-only` refreshed 67 transitive
package names without changing the workspace manifests. Most changes are
Babel patches. The locked versions of React, Expo, ESLint, TypeScript,
Vite, and Vite's Rolldown dependency were preserved.

Public Action refs and the checked Go tool pins already resolve to their
latest stable releases. The Calibre, Ollama, Grafana and official Alpine
image tags matched upstream digests. The locked Dev Container features
matched their current upstream digests.
