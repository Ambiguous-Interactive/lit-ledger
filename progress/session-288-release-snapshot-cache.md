# Session 288 · Release snapshot cache

[Issue #313](https://github.com/Ambiguous-Interactive/lit-ledger/issues/313)
tracks the time added by the required release snapshot and Windows ARM64
smoke test. The initial `main` snapshot took 8m55s. The native Windows
check finished 2m38s after the Windows backend shard, and the required
gate passed. [Starting main run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46788865200)

The baseline restored the standard Linux Go cache but skipped saving on
an exact key hit. The snapshot now uses a dedicated `GOCACHE` keyed by
runner OS and architecture, Go toolchain, module files, and the release
configuration. Setup Go still restores the normal cache for modules.
GoReleaser still runs on both cold and warm builds, and the archive
verification and native Windows smoke remain required.
[Setup Go cache restore source](https://github.com/actions/setup-go/blob/v7/src/cache-restore.ts)
· [GitHub cache action scope](https://github.com/actions/cache/tree/v6#cache-scopes)

Snapshot attempts upload separately named archives. The native smoke job
uses the artifact ID from its snapshot dependency, so rerunning the
snapshot on the same commit can preserve evidence from each attempt.

On one Linux ARM64 host and checkout, with Go 1.27.4, the same frontend
assets, the same module cache, and `GOMAXPROCS=4`, a fresh build cache took
70 seconds. Reusing it twice took 9 seconds each. Each run generated
the release archives and passed strict checksum verification. The
uncompressed Go build cache occupied 2.3 GB. Hosted timings, cache logs,
and required-gate results are recorded in the PR.
