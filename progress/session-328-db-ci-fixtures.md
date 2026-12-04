# Session 328 · Reuse SQLite migrations in database tests

The GitHub connector showed zero open pull requests. Main at
`61376d87e26c090173c0da6e706d000402653081` passed its required CI gate. The
last prerequisite was the second Windows backend shard. Its test step
took 247 seconds. [Main gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47298211292/job/144925453183) · [Windows shard](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47298211292/job/144922901832)

The database repository tests now migrate one temporary database per test
process and start each case with a private copy. Migration tests that run
the migration stream themselves still start with a fresh database. SQLite
checkpoints when the last connection closes. Fixture creation also checks
for a nonempty WAL before reading the database file.
[SQLite write-ahead logging](https://www.sqlite.org/wal.html#the_wal_file)

## Local before and after

On Linux ARM64 with Go 1.27.4, FTS5 and cgo disabled, build each revision
with `CGO_ENABLED=0 go test -c -tags fts5 -o /tmp/db.test ./internal/db`.
From `internal/db`, run `/tmp/db.test -test.v -test.shuffle=31415
-test.timeout=2m` through `go tool test2json`. Compare sorted named pass
and skip events. Two runs of each revision, in baseline, candidate,
candidate, baseline order, took 31.39s, 13.74s, 8.51s and 32.82s. All
1,343 existing named outcomes matched. The candidate also passed the
new check for migration count and isolation between fixture copies.
Hosted Windows shard timing is tracked in
[#179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179) and contributes to [#123](https://github.com/Ambiguous-Interactive/lit-ledger/issues/123).

## Dependencies

A clean `npm update --strict-peer-deps` with Node 26.14.0 and npm 12.2.3
found six changed package versions. The smaller committed lockfile keeps
the previous install layout and resolves the same 1,004 name/version pairs
as the full refresh. A lockfile-only refresh still fails at Tailwind's
bundled tarball with `EALLOWREMOTE`. [npm lockfile-only tracking #334](https://github.com/Ambiguous-Interactive/lit-ledger/issues/334)
`npm ci --strict-peer-deps`, the peer guard, audit, web lint, mobile type
checking, 39 mobile tests, 1,650 web tests and the web build passed. Expo
validated the installed versions and exported iOS and Android Hermes
bundles. Native app startup remains unverified in this environment. Expo 58.1.1 still
specifies React and React DOM 19.3.0 and screens ~4.30.1. The TypeScript 6
JavaScript API remains necessary while the lint parser's peer range ends
before 6.1. The build and type-check commands already use TypeScript 7.
[Expo React #318](https://github.com/Ambiguous-Interactive/lit-ledger/issues/318) · [TypeScript #124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124)

The Go proxy reported `modernc.org/libc` 1.83.0 as the only update in
the FTS5 build and test graphs for Linux, macOS and Windows on both AMD64
and ARM64. The candidate passed the database, Calibre and storage packages
on Linux ARM64. SQLite 1.64.0 is still the latest driver and documents an
exact dependency on libc 1.80.1. The current project uses 1.82.14, and the
extra libc upgrade was dropped pending validation of the pairing.
[SQLite driver documentation](https://pkg.go.dev/modernc.org/sqlite@v1.64.0#hdr-Fragile_modernc_org_libc_dependency) · [Compatibility follow-up #354](https://github.com/Ambiguous-Interactive/lit-ledger/issues/354)

The public GitHub Action pins and major tags resolve to their current releases.
The devcontainer base tag and both feature digests also match upstream.

Docker Hub lists both Calibre 9.20.0 and Grafana OTel LGTM 0.42.0 for
Linux AMD64 and ARM64. The generated Calibre references, registry reachability,
and the Docker and supervisor Go contracts passed. Starting the Compose
stack depends on the hosted Docker runner.
[Calibre image](https://hub.docker.com/r/linuxserver/calibre/tags?name=9.20.0) · [Grafana OTel LGTM image](https://hub.docker.com/r/grafana/otel-lgtm/tags?name=0.42.0)
