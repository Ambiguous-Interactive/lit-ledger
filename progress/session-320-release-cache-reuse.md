# Session 320 · Reuse release build objects after dependency updates

The checkout started at `f31b7c773c4f761dc6e5b9d52e227855a187d402`.
GitHub confirmed main was current, all 35 CI jobs passed, and no dependency
PRs were open. [Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47260983898/job/144803469411)

## Release snapshot

The build cache still prefers the exact module and release configuration key.
On a miss it can restore prior build objects from the same runner OS,
architecture, and Go version. Go checks the inputs to each cached action
before using its result. The dedicated cache contains build objects, and CI
still builds and verifies each archive from the current checkout.
[Go build cache](https://pkg.go.dev/cmd/go#hdr-Build_and_test_caching) ·
[Actions cache matching](https://docs.github.com/en/actions/reference/workflows-and-actions/dependency-caching#cache-key-matching)

Use Go 1.27.4 and GoReleaser 2.20.3 in a disposable checkout with the same
`web/dist` for each run. Set `GOCACHE` to an empty directory and prime it
with `67df29f`. On `f31b7c7`, run once with a fresh cache and once with the
prior revision's cache. The tested dependency change adds `golang.org/x/image`
for the OPDS WebP decoder.

```sh
GOMAXPROCS=4 goreleaser release --snapshot --clean --skip=before,sbom,publish --parallelism=4
bash scripts/verify-windows-release-archives.sh dist
```

The six-platform snapshot on Linux ARM64 took 47.298 seconds with an empty
cache and 10.646 seconds with prior objects available. Both runs passed the
Windows archive verifier. Each of the six executable SHA-256 hashes matched.
The workflow regression failed before the restore prefix was added and passed
afterward.

The timing measures local compilation and packaging. With the same local
zstd settings, the resulting cache archives were 497 MiB for the fresh build
and 535 MiB for the build that retained older objects. The earlier hosted
cache benchmark restored approximately 488 MiB. The WebP PR's exact-key miss
took 523 seconds in its archive build step. A hosted dependency update with
a new input hash is needed to measure the fallback transfer cost and net
change in hosted runtime. [Hosted cache benchmark #315](https://github.com/Ambiguous-Interactive/lit-ledger/pull/315) ·
[WebP PR snapshot](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47259394559/job/144795181928) ·
[CI latency #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

The npm registry and Expo SDK matrix still report npm 12.2.3, Expo 58.1.1,
and the SDK 58 requirements for React 19.3.0 and the TypeScript 6.0 API.
The Go proxy reported no newer versions for the external modules used by
the FTS5 build and test graphs across the six release platforms.
[Expo SDK validation](https://docs.expo.dev/more/expo-cli/#version-validation)
